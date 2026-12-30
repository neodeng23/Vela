package transcode

import (
	"context"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestManagerCancelAll(t *testing.T) {
	m := NewManager("")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_ = ctx
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- m.Run(context.Background(), "job1", func(jobCtx context.Context) error {
			close(started)
			<-jobCtx.Done()
			return jobCtx.Err()
		})
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("job did not start")
	}
	m.CancelAll()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("job must return an error after CancelAll")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("job did not finish after CancelAll")
	}
	// Calling CancelAll on an idle manager must be a safe no-op.
	m.CancelAll()
}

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
	vt := SegmentAttempts("darwin", "hevc", true)
	if len(vt) != 3 || vt[0].HWAccel != "videotoolbox" || vt[1].Name != "videotoolbox-encode" || vt[2].Encoder != "libx264" {
		t.Fatalf("darwin attempts = %+v", vt)
	}
	dir := filepath.Join("cache", "hls", "d")
	hw := strings.Join(HLSSegmentArgs("in.mkv", dir, 6, 12, 2, 12, 1920, 1280, 4_000_000, 0, vt[0], 0), " ")
	for _, want := range []string{
		"-hwaccel videotoolbox -ss 12.000 -t 72.000 -i in.mkv",
		"-c:v h264_videotoolbox -allow_sw 0 -pix_fmt yuv420p",
		"-vf scale=1280:-2",
		"-b:v 4000000",
		"-c:a aac",
		"-b:a 160k -ac 2 -ar 48000 -output_ts_offset 12.000 -muxdelay 0 -muxpreload 0 -f hls -hls_time 6.000 -hls_list_size 0 -hls_flags temp_file -start_number 2",
		"-hls_segment_filename " + filepath.Join(dir, "seg_%05d.ts"),
		filepath.Join(dir, "session.m3u8"),
	} {
		if !strings.Contains(hw, want) {
			t.Fatalf("hw args missing %q: %s", want, hw)
		}
	}
	sw := strings.Join(HLSSegmentArgs("in.mkv", dir, 6, 0, 0, 1, 1920, 0, 0, 0, SegmentAttempt{Encoder: "libx264"}, 0), " ")
	if !strings.Contains(sw, "-c:v libx264") || !strings.Contains(sw, "-pix_fmt yuv420p -profile:v high") ||
		strings.Contains(sw, "-ss") || strings.Contains(sw, "scale=") || strings.Contains(sw, "-b:v") || strings.Contains(sw, "-hwaccel") {
		t.Fatalf("sw args = %s", sw)
	}
	win := SegmentAttempts("windows", "hevc", false)
	if len(win) < 3 || win[0].Name != "cuda-nvenc" || win[1].Name != "nvenc" || win[len(win)-1].Encoder != "libx264" {
		t.Fatalf("windows attempts = %+v", win)
	}
	cuda := strings.Join(HLSSegmentArgs("in.mkv", dir, 6, 0, 0, 1, 3840, 0, 0, 0, win[0], 0), " ")
	for _, want := range []string{"-hwaccel cuda -hwaccel_output_format cuda", "-vf scale_cuda=format=nv12", "-c:v h264_nvenc -preset p1 -tune hq -rc vbr -cq 21 -b:v 0 -profile:v high", "-f hls"} {
		if !strings.Contains(cuda, want) {
			t.Fatalf("cuda args missing %q: %s", want, cuda)
		}
	}
	winScaled := SegmentAttempts("windows", "hevc", true)
	if winScaled[0].HWAccel != "" || winScaled[0].Encoder != "h264_nvenc" {
		t.Fatalf("windows scaled attempts = %+v", winScaled)
	}
	nv := strings.Join(HLSSegmentArgs("in.mkv", dir, 6, 0, 0, 1, 3840, 1920, 10_000_000, 0, winScaled[0], 0), " ")
	for _, want := range []string{"-vf scale=1920:-2", "-c:v h264_nvenc", "-pix_fmt yuv420p", "-maxrate 10000000 -bufsize 20000000"} {
		if !strings.Contains(nv, want) {
			t.Fatalf("nvenc scaled args missing %q: %s", want, nv)
		}
	}
	vc1 := SegmentAttempts("windows", "vc1", false)
	if len(vc1) == 0 || vc1[0].HWAccel != "" {
		t.Fatalf("windows vc1 must not use cuda decode: %+v", vc1)
	}
}

func TestManagerSingleFlightAndCancel(t *testing.T) {
	m := NewManager("ffmpeg")
	var calls int32
	release := make(chan struct{})
	fn := func(ctx context.Context) error {
		atomic.AddInt32(&calls, 1)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	errc := make(chan error, 2)
	go func() { errc <- m.Run(context.Background(), "k", fn) }()
	time.Sleep(10 * time.Millisecond)
	go func() { errc <- m.Run(context.Background(), "k", fn) }()
	time.Sleep(20 * time.Millisecond)
	close(release)
	for i := 0; i < 2; i++ {
		if err := <-errc; err != nil {
			t.Fatalf("run join = %v", err)
		}
	}
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Fatalf("fn called %d times", n)
	}

	// Every caller cancelling kills the job and releases the key for a retry.
	started := make(chan struct{})
	var second int32
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		_ = m.Run(ctx, "cancel", func(ctx context.Context) error {
			close(started)
			<-ctx.Done()
			return ctx.Err()
		})
	}()
	<-started
	cancel()
	// Give the cancelled job a moment to clean up, then the same key must run again.
	deadline := time.Now().Add(time.Second)
	for {
		m.mu.Lock()
		_, running := m.jobs["cancel"]
		m.mu.Unlock()
		if !running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("cancelled job was not released")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := m.Run(context.Background(), "cancel", func(context.Context) error {
		atomic.AddInt32(&second, 1)
		return nil
	}); err != nil || second != 1 {
		t.Fatalf("retry after cancel = %v, calls=%d", err, second)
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
	args := strings.Join(HLSSegmentArgs("in.mkv", "d", 6, 0, 0, 1, 1920, 0, 0, 2, SegmentAttempt{Encoder: "libx264"}, 0), " ")
	if !strings.Contains(args, "-map 0:a:2?") {
		t.Fatalf("audio map missing: %s", args)
	}
}

func TestSegmentArgsBurnSubtitle(t *testing.T) {
	// Bitmap subtitle burn-in: scale the picture and the subtitle canvas to
	// the output size first, then overlay, mapped as [vout]; no -vf left over.
	args := strings.Join(HLSSegmentArgs("in.mkv", "d", 6, 6, 1, 1, 1920, 1280, 0, 0, SegmentAttempt{Encoder: "h264_videotoolbox"}, 5), " ")
	for _, want := range []string{
		"-filter_complex [0:v]scale=1280:-2[vmain];[0:5]scale=1280:-2[vsubsrc];[vmain][vsubsrc]overlay[vsub];[vsub]format=yuv420p[vout]",
		"-map [vout] -map 0:a:0?",
		"-c:v h264_videotoolbox",
		"-ss 6.000 -t 6.000 -i in.mkv",
		"-start_number 1",
	} {
		if !strings.Contains(args, want) {
			t.Fatalf("burn args missing %q: %s", want, args)
		}
	}
	if strings.Contains(args, "-vf ") {
		t.Fatalf("burn args must not use -vf: %s", args)
	}
	plain := strings.Join(HLSSegmentArgs("in.mkv", "d", 6, 0, 0, 1, 1920, 0, 0, 0, SegmentAttempt{Encoder: "libx264"}, 5), " ")
	if !strings.Contains(plain, "[0:v][0:5]overlay[vsub];[vsub]format=yuv420p[vout]") || !strings.Contains(plain, "-map [vout]") {
		t.Fatalf("burn no-scale args = %s", plain)
	}
}
