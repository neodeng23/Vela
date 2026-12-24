package probe

import (
	"context"
	"os"
	"os/exec"
	"testing"
)

func openFixture(t *testing.T, name string) (*os.File, int64) {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatalf("open fixture: %v", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	st, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	return f, st.Size()
}

func TestProbeMP4InProcess(t *testing.T) {
	f, size := openFixture(t, "tiny_h264.mp4")
	p, err := probeMP4(Source{R: f, Size: size, Name: "tiny_h264.mp4"})
	if err != nil {
		t.Fatalf("probeMP4: %v", err)
	}
	if p.Container != "mp4" || p.VideoCodec != "h264" || p.AudioCodec != "aac" {
		t.Fatalf("profile = %+v", p)
	}
	if p.Width != 320 || p.Height != 240 || p.PixelFormat != "yuv420p" {
		t.Fatalf("video = %dx%d %s", p.Width, p.Height, p.PixelFormat)
	}
	if p.DurationSec != 2 || p.FPS < 24.9 || p.FPS > 25.1 {
		t.Fatalf("duration=%d fps=%f", p.DurationSec, p.FPS)
	}
	if len(p.Streams) != 2 || p.Streams[0].Kind != "video" || p.Streams[1].Kind != "audio" || p.Streams[1].Channels != 1 {
		t.Fatalf("streams = %+v", p.Streams)
	}
}

func TestProbeMKVInProcess(t *testing.T) {
	f, size := openFixture(t, "tiny_hevc10.mkv")
	p, err := probeMKV(Source{R: f, Size: size, Name: "tiny_hevc10.mkv"})
	if err != nil {
		t.Fatalf("probeMKV: %v", err)
	}
	if p.Container != "mkv" || p.VideoCodec != "hevc" || p.AudioCodec != "aac" {
		t.Fatalf("profile = %+v", p)
	}
	if p.Width != 320 || p.Height != 240 || p.PixelFormat != "yuv420p10le" {
		t.Fatalf("video = %dx%d %s", p.Width, p.Height, p.PixelFormat)
	}
	if p.DurationSec != 2 || p.FPS < 24.9 || p.FPS > 25.1 {
		t.Fatalf("duration=%d fps=%f", p.DurationSec, p.FPS)
	}
	if len(p.Streams) != 2 {
		t.Fatalf("streams = %+v", p.Streams)
	}
}

func TestProbeMatchesFFprobe(t *testing.T) {
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
	for _, name := range []string{"tiny_h264.mp4", "tiny_hevc10.mkv"} {
		t.Run(name, func(t *testing.T) {
			f, size := openFixture(t, name)
			local, err := Probe(context.Background(), Source{R: f, Size: size, Name: name, LocalPath: "testdata/" + name})
			if err != nil {
				t.Fatalf("Probe: %v", err)
			}
			ff, err := runFFprobe(context.Background(), "testdata/"+name)
			if err != nil {
				t.Fatalf("ffprobe: %v", err)
			}
			if local.VideoCodec != ff.VideoCodec || local.AudioCodec != ff.AudioCodec ||
				local.Width != ff.Width || local.Height != ff.Height || local.PixelFormat != ff.PixelFormat {
				t.Fatalf("fast=%+v\nffprobe=%+v", local, ff)
			}
			if local.DurationSec != ff.DurationSec {
				t.Fatalf("duration fast=%d ffprobe=%d", local.DurationSec, ff.DurationSec)
			}
		})
	}
}

func TestProbeAVIFFprobeFallback(t *testing.T) {
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}
	f, size := openFixture(t, "tiny_mpeg4.avi")
	// No LocalPath: exercises the remote path (copy first 4 MiB to a temp file).
	p, err := Probe(context.Background(), Source{R: f, Size: size, Name: "tiny_mpeg4.avi"})
	if err != nil {
		t.Fatalf("Probe avi: %v", err)
	}
	if p.Container != "avi" || p.VideoCodec != "mpeg4" || p.Width != 160 || p.Height != 120 || p.DurationSec != 1 {
		t.Fatalf("avi profile = %+v", p)
	}
}
