// Package transcode runs ffmpeg for playback: whole-file fMP4 remux (video
// copy, audio AAC when the source audio is not browser friendly) and on-demand
// HLS segments (hardware VideoToolbox H.264 with a libx264 fallback).
package transcode

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Manager owns the ffmpeg path, single-flight jobs (so a work is only
// remuxed/transcoded once at a time) and a process gate.
type Manager struct {
	FFmpegPath string

	mu   sync.Mutex
	jobs map[string]*jobState
	gate chan struct{}
}

type jobState struct {
	done chan struct{}
	err  error
}

// NewManager builds a Manager; ffmpeg falls back to PATH lookup / "ffmpeg".
func NewManager(ffmpeg string) *Manager {
	if ffmpeg == "" {
		if p, err := exec.LookPath("ffmpeg"); err == nil {
			ffmpeg = p
		} else {
			ffmpeg = "ffmpeg"
		}
	}
	return &Manager{FFmpegPath: ffmpeg, jobs: map[string]*jobState{}, gate: make(chan struct{}, 2)}
}

func (m *Manager) start(key string, fn func() error) *jobState {
	m.mu.Lock()
	if j, ok := m.jobs[key]; ok {
		m.mu.Unlock()
		return j
	}
	j := &jobState{done: make(chan struct{})}
	m.jobs[key] = j
	m.mu.Unlock()
	go func() {
		m.gate <- struct{}{}
		j.err = fn()
		<-m.gate
		close(j.done)
	}()
	return j
}

// Start begins the job for key (or joins the running/finished one) and
// returns whether it already finished.
func (m *Manager) Start(key string, fn func() error) (done bool, err error) {
	j := m.start(key, fn)
	select {
	case <-j.done:
		return true, j.err
	default:
		return false, nil
	}
}

// Run blocks until the job for key finishes.
func (m *Manager) Run(key string, fn func() error) error {
	j := m.start(key, fn)
	<-j.done
	return j.err
}

// Reset forgets a job so a following Start/Run retries it.
func (m *Manager) Reset(key string) {
	m.mu.Lock()
	delete(m.jobs, key)
	m.mu.Unlock()
}

// Exec runs ffmpeg with args; stderr is captured (bounded) into the error.
func (m *Manager) Exec(ctx context.Context, args []string) error {
	cmd := exec.CommandContext(ctx, m.FFmpegPath, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &limitedWriter{buf: &stderr, max: 4096}
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return fmt.Errorf("ffmpeg: %w: %s", err, msg)
		}
		return fmt.Errorf("ffmpeg: %w", err)
	}
	return nil
}

type limitedWriter struct {
	buf *bytes.Buffer
	max int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if room := w.max - w.buf.Len(); room > 0 {
		if len(p) > room {
			w.buf.Write(p[:room])
		} else {
			w.buf.Write(p)
		}
	}
	return len(p), nil
}

// RemuxArgs is the whole-file fMP4 remux: video stream copy (hvc1 tag for
// HEVC so Safari accepts it), audio copied when AAC/none, otherwise AAC 160k.
func RemuxArgs(input, output, videoCodec, audioCodec string) []string {
	args := []string{
		"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-i", input,
		"-map", "0:v:0", "-map", "0:a:0?", "-sn", "-dn",
		"-c:v", "copy",
	}
	if strings.EqualFold(videoCodec, "hevc") {
		args = append(args, "-tag:v", "hvc1")
	}
	switch strings.ToLower(strings.TrimSpace(audioCodec)) {
	case "", "aac":
		args = append(args, "-c:a", "copy")
	default:
		args = append(args, "-c:a", "aac", "-b:a", "160k")
	}
	return append(args, "-movflags", "+faststart", "-f", "mp4", output)
}

// SegmentArgs is one HLS segment encoded to MPEG-TS. encoder is
// "h264_videotoolbox" (with -allow_sw 0: never silently fall back to software)
// or "libx264". hwDecode adds VideoToolbox hardware decode before -i (macOS
// only; callers fall back to software decode when it fails). Output is always
// 8-bit yuv420p H.264 High + stereo 48k AAC, which every Android/Safari
// MSE/H.264 decoder can play; 10-bit sources would otherwise stay High 10
// when libx264 falls back, and 7.1 DTS would become 8-channel AAC.
func SegmentArgs(input, output string, start, dur float64, srcWidth, maxWidth int, maxBitrate int64, audioOrdinal int, encoder string, hwDecode bool) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}
	if hwDecode {
		args = append(args, "-hwaccel", "videotoolbox")
	}
	if start > 0 {
		args = append(args, "-ss", strconv.FormatFloat(start, 'f', 3, 64))
	}
	args = append(args, "-i", input, "-t", strconv.FormatFloat(dur, 'f', 3, 64),
		"-map", "0:v:0", "-map", fmt.Sprintf("0:a:%d?", audioOrdinal), "-sn", "-dn")
	switch encoder {
	case "h264_videotoolbox":
		args = append(args, "-c:v", "h264_videotoolbox", "-allow_sw", "0", "-pix_fmt", "yuv420p")
	default:
		args = append(args, "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-pix_fmt", "yuv420p", "-profile:v", "high")
	}
	if maxWidth > 0 && srcWidth > maxWidth {
		args = append(args, "-vf", fmt.Sprintf("scale=%d:-2", maxWidth))
	}
	if maxBitrate > 0 {
		args = append(args, "-b:v", strconv.FormatInt(maxBitrate, 10))
	}
	// Keep every segment on the absolute movie timeline (segment N starts at
	// N*6s). Without -output_ts_offset each TS restarts at ~0s, so hls.js
	// appends segment 0 and then stalls forever at the 6s boundary waiting
	// for a contiguous timestamp (the Xiaomi tablet symptom: plays 6s, freezes).
	args = append(args, "-c:a", "aac", "-b:a", "160k", "-ac", "2", "-ar", "48000",
		"-output_ts_offset", strconv.FormatFloat(start, 'f', 3, 64),
		"-muxdelay", "0", "-muxpreload", "0", "-f", "mpegts", output)
	return args
}

// Timeout helpers keep call sites readable.
const (
	RemuxTimeout   = 30 * time.Minute
	SegmentTimeout = 2 * time.Minute
)
