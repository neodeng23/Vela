package transcode

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRemuxArgs(t *testing.T) {
	args := strings.Join(RemuxArgs("http://in/file", "/cache/out.mp4", "hevc", "dts"), " ")
	for _, want := range []string{"-i http://in/file", "-c:v copy", "-tag:v hvc1", "-c:a aac", "-b:a 160k", "-movflags +faststart -f mp4", "/cache/out.mp4"} {
		if !strings.Contains(args, want) {
			t.Fatalf("remux args missing %q: %s", want, args)
		}
	}
	aac := strings.Join(RemuxArgs("in", "out", "h264", "aac"), " ")
	if !strings.Contains(aac, "-c:a copy") || strings.Contains(aac, "-tag:v") {
		t.Fatalf("aac remux args = %s", aac)
	}
}

func TestSegmentArgs(t *testing.T) {
	hw := strings.Join(SegmentArgs("in.mkv", "seg.ts", 12, 6, 1920, 1280, 4_000_000, 0, "h264_videotoolbox", true), " ")
	for _, want := range []string{"-hwaccel videotoolbox -ss 12.000 -i in.mkv", "-t 6.000", "-c:v h264_videotoolbox -allow_sw 0 -pix_fmt yuv420p", "-vf scale=1280:-2", "-b:v 4000000", "-c:a aac", "-b:a 160k -ac 2 -ar 48000 -output_ts_offset 12.000 -muxdelay 0 -muxpreload 0 -f mpegts seg.ts"} {
		if !strings.Contains(hw, want) {
			t.Fatalf("hw args missing %q: %s", want, hw)
		}
	}
	sw := strings.Join(SegmentArgs("in.mkv", "seg.ts", 0, 6, 1920, 0, 0, 0, "libx264", false), " ")
	if !strings.Contains(sw, "-c:v libx264") || !strings.Contains(sw, "-pix_fmt yuv420p -profile:v high") ||
		strings.Contains(sw, "-ss") || strings.Contains(sw, "scale=") || strings.Contains(sw, "-b:v") || strings.Contains(sw, "-hwaccel") {
		t.Fatalf("sw args = %s", sw)
	}
}

func TestManagerSingleFlightAndReset(t *testing.T) {
	m := NewManager("ffmpeg")
	var calls int32
	fn := func() error {
		atomic.AddInt32(&calls, 1)
		time.Sleep(20 * time.Millisecond)
		return nil
	}
	done, err := m.Start("k", fn)
	if err != nil || done {
		t.Fatalf("first start = %v %v", done, err)
	}
	if err := m.Run("k", fn); err != nil {
		t.Fatalf("run join = %v", err)
	}
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Fatalf("fn called %d times", n)
	}
	done, err = m.Start("k", fn)
	if !done || err != nil {
		t.Fatalf("second start = %v %v", done, err)
	}
	// failing job: error kept until Reset, then retried
	fail := func() error { return errors.New("boom") }
	if err := m.Run("bad", fail); err == nil {
		t.Fatal("expected error")
	}
	if done, err := m.Start("bad", fail); !done || err == nil {
		t.Fatalf("failed job state = %v %v", done, err)
	}
	m.Reset("bad")
	if err := m.Run("bad", func() error { return nil }); err != nil {
		t.Fatalf("after reset = %v", err)
	}
}

func TestExecCapturesStderr(t *testing.T) {
	m := &Manager{FFmpegPath: "/bin/sh", gate: make(chan struct{}, 1)}
	// use sh as a fake ffmpeg: -c prints stderr and fails
	err := m.Exec(context.Background(), []string{"-c", "echo boom >&2; exit 3"})
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("exec err = %v", err)
	}
}

func TestSegmentArgsAudioTrack(t *testing.T) {
	args := strings.Join(SegmentArgs("in.mkv", "seg.ts", 0, 6, 1920, 0, 0, 2, "libx264", false), " ")
	if !strings.Contains(args, "-map 0:a:2?") {
		t.Fatalf("audio map missing: %s", args)
	}
}
