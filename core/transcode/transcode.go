// Package transcode runs ffmpeg for playback: whole-file fMP4 remux (video
// copy, audio AAC when the source audio is not browser friendly) and on-demand
// HLS segments (hardware VideoToolbox H.264 with a libx264 fallback).
package transcode

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Manager owns the ffmpeg path, single-flight jobs (so one target segment is
// generated once at a time) and a process gate. Jobs are tied to their
// callers: when every waiting request cancels, the job's context is cancelled
// and the ffmpeg process is killed (Peach does the same on client disconnect);
// finished jobs are removed from the map so long playback doesn't leak entries.
type Manager struct {
	FFmpegPath string

	mu   sync.Mutex
	jobs map[string]*jobState
	gate chan struct{}
}

type jobState struct {
	done     chan struct{}
	cancel   context.CancelFunc
	users    int
	finished bool
	err      error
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

func (m *Manager) runJob(jobCtx context.Context, key string, j *jobState, fn func(context.Context) error) {
	var err error
	select {
	case m.gate <- struct{}{}:
		err = fn(jobCtx)
		<-m.gate
	case <-jobCtx.Done():
		err = jobCtx.Err()
	}
	m.mu.Lock()
	j.err = err
	j.finished = true
	if m.jobs[key] == j {
		delete(m.jobs, key)
	}
	close(j.done)
	m.mu.Unlock()
	j.cancel()
}

// Run executes fn for key once at a time and waits for it. Concurrent callers
// for the same key join the running job. If ctx is cancelled while waiting (or
// while this is the only caller), the job is cancelled and Run returns
// ctx.Err(); ffmpeg child processes use the job context and are killed too.
func (m *Manager) Run(ctx context.Context, key string, fn func(context.Context) error) error {
	m.mu.Lock()
	j := m.jobs[key]
	if j == nil {
		jobCtx, cancel := context.WithCancel(context.Background())
		j = &jobState{done: make(chan struct{}), cancel: cancel}
		m.jobs[key] = j
		go m.runJob(jobCtx, key, j, fn)
	}
	j.users++
	m.mu.Unlock()

	select {
	case <-j.done:
		return j.err
	case <-ctx.Done():
		m.mu.Lock()
		j.users--
		if j.users == 0 && !j.finished {
			j.cancel()
		}
		m.mu.Unlock()
		return ctx.Err()
	}
}

// Exec runs ffmpeg with args; stderr is captured (bounded) into the error.
// CancelAll cancels every running single-flight job so its ffmpeg child process
// is killed. Used on server shutdown: detached job contexts would otherwise
// keep ffmpeg alive after the server process exits.
func (m *Manager) CancelAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if !j.finished {
			j.cancel()
		}
	}
}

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

// Capture runs ffmpeg and returns its stdout (used for ffmpeg -> WebVTT on
// stdout), capturing bounded stderr in errors. Cancellation kills the child.
func (m *Manager) Capture(ctx context.Context, args []string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, m.FFmpegPath, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &limitedWriter{buf: &stdout, max: 8 << 20}
	cmd.Stderr = &limitedWriter{buf: &stderr, max: 4096}
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("ffmpeg: %w: %s", err, msg)
		}
		return nil, fmt.Errorf("ffmpeg: %w", err)
	}
	return stdout.Bytes(), nil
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

// SegmentAttempt describes one ffmpeg video pipeline attempt. The server tries
// these in order and falls back to the next when ffmpeg exits non-zero.
type SegmentAttempt struct {
	Name    string
	Encoder string // h264_videotoolbox, h264_nvenc, h264_qsv, h264_amf, libx264
	HWAccel string // optional input hardware decoder: videotoolbox, cuda
	HWOut   bool   // keep decoded frames on the GPU (CUDA output format)
}

// HostSegmentAttempts returns the fallback chain for the OS this binary was
// built for. Platform selection lives in attempts_<os>.go build-tag files.
func HostSegmentAttempts(videoCodec string, needScale bool) []SegmentAttempt {
	return SegmentAttempts(hostGOOS, videoCodec, needScale)
}

// SegmentAttempts returns the encoder fallback chain for a given OS. Hardware
// decode is only used for codecs known to decode cleanly on that API (like
// Peach's CUDA/VideoToolbox lists); everything eventually falls back to libx264.
// Windows uses NVENC/QSV/AMF like Peach; a Windows host with an NVIDIA GPU
// would otherwise decode 4K HEVC on the CPU and transcode to 4K H.264 with
// libx264, which cannot keep up with realtime playback.
func SegmentAttempts(goos, videoCodec string, needScale bool) []SegmentAttempt {
	codec := strings.ToLower(strings.TrimSpace(videoCodec))
	if goos == "darwin" {
		vtDecode := codec == "h264" || codec == "hevc" || codec == "av1" || codec == "prores"
		attempts := []SegmentAttempt{{Name: "videotoolbox-encode", Encoder: "h264_videotoolbox"}}
		if vtDecode {
			attempts = append([]SegmentAttempt{{Name: "videotoolbox", Encoder: "h264_videotoolbox", HWAccel: "videotoolbox"}}, attempts...)
		}
		return append(attempts, SegmentAttempt{Name: "libx264", Encoder: "libx264"})
	}
	if goos == "windows" {
		var attempts []SegmentAttempt
		cudaDecode := codec == "h264" || codec == "hevc" || codec == "vp9" || codec == "av1"
		if cudaDecode && !needScale {
			attempts = append(attempts, SegmentAttempt{Name: "cuda-nvenc", Encoder: "h264_nvenc", HWAccel: "cuda", HWOut: true})
		}
		attempts = append(attempts,
			SegmentAttempt{Name: "nvenc", Encoder: "h264_nvenc"},
			SegmentAttempt{Name: "qsv", Encoder: "h264_qsv"},
			SegmentAttempt{Name: "amf", Encoder: "h264_amf"},
			SegmentAttempt{Name: "libx264", Encoder: "libx264"},
		)
		return attempts
	}
	return []SegmentAttempt{{Name: "libx264", Encoder: "libx264"}}
}

// HLSSegmentArgs builds the ffmpeg command for a contiguous run of HLS
// segments: re-encode from startSec for count*segSeconds of content using the
// given attempt, writing seg_%05d.ts (starting at startIdx) into dir.
//
// One ffmpeg process produces a whole run instead of one process per segment:
// every fresh ffmpeg pays a full HTTP Range seek through the relay (measured
// 2.7s of a 3.5s 6s-segment on a 115 HEVC source) — a sequential run reads the
// source once (36s of 1080p HEVC transcoded in ~6s). Output is always 8-bit
// H.264 + stereo 48k AAC, which Android/Safari MSE decoders can play; 10-bit
// HEVC would otherwise become High 10 and 7.1 DTS would become 8-channel AAC.
//
// subStream > 0 burns that embedded subtitle stream (bitmap PGS/DVD, which
// cannot be converted to WebVTT) into the picture: ffmpeg decodes the subtitle
// stream into overlay frames (sub2video) and composites them over the video.
func HLSSegmentArgs(input, dir string, segSeconds, startSec float64, startIdx, count, srcWidth, maxWidth int, maxBitrate int64, audioOrdinal int, attempt SegmentAttempt, subStream int) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}
	if attempt.HWAccel != "" {
		args = append(args, "-hwaccel", attempt.HWAccel)
		if attempt.HWOut {
			args = append(args, "-hwaccel_output_format", "cuda")
		}
	}
	if startSec > 0 {
		args = append(args, "-ss", strconv.FormatFloat(startSec, 'f', 3, 64))
	}
	// -t before -i (input duration limit): with the output option ffmpeg kept
	// reading far ahead through the 115 relay and one 6s segment took ~17s
	// wall clock; as an input option the same segment encodes in ~2.3s.
	args = append(args, "-t", strconv.FormatFloat(segSeconds*float64(count), 'f', 3, 64), "-i", input)

	needScale := maxWidth > 0 && srcWidth > maxWidth
	scaleFilter := ""
	if needScale {
		scaleFilter = fmt.Sprintf("scale=%d:-2", maxWidth)
	}
	videoMap := "0:v:0"
	var filterArgs []string
	if subStream > 0 {
		// Bitmap subtitle burn-in. The sub2video canvas has the source video
		// size, so when a maxWidth cap applies both the picture AND the
		// subtitle canvas are scaled before the overlay — compositing at the
		// output resolution instead of 4K is ~3.6x faster on a 4K source
		// (31s -> 8.6s per 6s segment). Without a cap the overlay stays on
		// the original canvas, then converts to 8-bit for the encoder.
		var graph string
		if scaleFilter != "" {
			graph = fmt.Sprintf("[0:v]%s[vmain];[0:%d]%s[vsubsrc];[vmain][vsubsrc]overlay[vsub];[vsub]format=yuv420p[vout]",
				scaleFilter, subStream, scaleFilter)
		} else {
			graph = fmt.Sprintf("[0:v][0:%d]overlay[vsub];[vsub]format=yuv420p[vout]", subStream)
		}
		filterArgs = []string{"-filter_complex", graph}
		videoMap = "[vout]"
	} else {
		vf := scaleFilter
		switch attempt.Encoder {
		case "h264_nvenc":
			if attempt.HWOut {
				vf = "scale_cuda=format=nv12"
			}
		case "h264_qsv", "h264_amf":
			if vf != "" {
				vf += ",format=nv12"
			} else {
				vf = "format=nv12"
			}
		}
		if vf != "" {
			filterArgs = []string{"-vf", vf}
		}
	}
	args = append(args, "-map", videoMap, "-map", fmt.Sprintf("0:a:%d?", audioOrdinal), "-sn", "-dn")
	args = append(args, filterArgs...)

	switch attempt.Encoder {
	case "h264_videotoolbox":
		args = append(args, "-c:v", "h264_videotoolbox", "-allow_sw", "0", "-pix_fmt", "yuv420p")
		if maxBitrate > 0 {
			args = append(args, "-b:v", strconv.FormatInt(maxBitrate, 10))
		}
	case "h264_nvenc":
		if attempt.HWOut {
			// Frames stay in CUDA memory: convert 10-bit to 8-bit NV12 in the GPU.
			args = append(args, "-c:v", "h264_nvenc",
				"-preset", "p1", "-tune", "hq", "-rc", "vbr", "-cq", "21", "-b:v", "0", "-profile:v", "high")
		} else {
			args = append(args, "-c:v", "h264_nvenc", "-preset", "p1", "-tune", "hq",
				"-rc", "vbr", "-cq", "21", "-b:v", "0", "-profile:v", "high", "-pix_fmt", "yuv420p")
		}
		if maxBitrate > 0 {
			args = append(args, "-maxrate", strconv.FormatInt(maxBitrate, 10),
				"-bufsize", strconv.FormatInt(maxBitrate*2, 10))
		}
	case "h264_qsv":
		args = append(args, "-c:v", "h264_qsv", "-preset", "veryfast", "-global_quality", "23", "-profile:v", "high", "-pix_fmt", "nv12")
		if maxBitrate > 0 {
			args = append(args, "-b:v", strconv.FormatInt(maxBitrate, 10))
		}
	case "h264_amf":
		args = append(args, "-c:v", "h264_amf", "-quality", "speed", "-rc", "cqp", "-qp_i", "21", "-qp_p", "21", "-profile:v", "high", "-pix_fmt", "nv12")
		if maxBitrate > 0 {
			args = append(args, "-b:v", strconv.FormatInt(maxBitrate, 10))
		}
	default:
		args = append(args, "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-pix_fmt", "yuv420p", "-profile:v", "high")
		if maxBitrate > 0 {
			args = append(args, "-b:v", strconv.FormatInt(maxBitrate, 10))
		}
	}
	// Keep every segment on the absolute movie timeline (segment N starts at
	// N*segSeconds). Without -output_ts_offset each TS restarts at ~0s, so
	// hls.js appends segment 0 and then stalls forever at the 6s boundary
	// waiting for a contiguous timestamp (the Xiaomi tablet symptom: plays 6s,
	// freezes).
	args = append(args, "-c:a", "aac", "-b:a", "160k", "-ac", "2", "-ar", "48000",
		"-output_ts_offset", strconv.FormatFloat(startSec, 'f', 3, 64),
		"-muxdelay", "0", "-muxpreload", "0",
		"-f", "hls",
		"-hls_time", strconv.FormatFloat(segSeconds, 'f', 3, 64),
		"-hls_list_size", "0",
		// temp_file: write each segment to .tmp and rename when complete —
		// the HTTP handler serves whatever file it finds, so a half-written
		// segment from a cancelled session must never be visible.
		"-hls_flags", "temp_file",
		"-start_number", strconv.Itoa(startIdx),
		"-hls_segment_filename", filepath.Join(dir, "seg_%05d.ts"),
		// The server builds its own VOD playlist; this one is only a scratch
		// output ffmpeg insists on and is deleted when the session ends.
		filepath.Join(dir, "session.m3u8"))
	return args
}

// Timeout helpers keep call sites readable.
const (
	RemuxTimeout   = 30 * time.Minute
	SegmentTimeout = 2 * time.Minute
)
