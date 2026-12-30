package main

import (
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// TestHLSSessionProducesContiguousSegments proves the on-demand segment
// handler now runs one ffmpeg session per run of segments: after asking for
// segment 0 the follow-up segments appear on their own (a per-segment ffmpeg
// would only ever write the requested file).
func TestHLSSessionProducesContiguousSegments(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not installed")
	}
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	srcDir := t.TempDir()
	src := filepath.Join(srcDir, "clip.mkv")
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=size=320x180:rate=25:duration=13",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=13",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-g", "50", "-c:a", "aac", src)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg fixture: %v %s", err, out)
	}
	now := "2026-12-30T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('local mv', 'movie', 'local', ?, ?)`, srcDir, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	res, err := db.Exec(`INSERT INTO media_file (library_id, file_kind, size_bytes, relative_path, file_name, match_status, container, video_codec, audio_codec, pixel_format, width, height, bitrate, duration_sec, valid, created_at)
	                     VALUES (?, 'video', 100, 'clip.mkv', 'clip.mkv', 'matched', 'mkv', 'h264', 'aac', 'yuv420p', 320, 180, 100000, 13, 1, ?)`, libID, now)
	if err != nil {
		t.Fatal(err)
	}
	fid, _ := res.LastInsertId()
	h := s.routes()
	base := "/api/files/" + strconv.FormatInt(fid, 10)

	rec := doRequest(h, http.MethodGet, base+"/hls/seg_00000.ts?w=320", "")
	if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
		t.Fatalf("segment 0 = %d (%d bytes)", rec.Code, rec.Body.Len())
	}
	segDir := filepath.Join(s.dataDir, "cache", "hls", fmt.Sprintf("v%d_f%d_100_w320_b0", hlsCacheVersion, fid))
	deadline := time.Now().Add(30 * time.Second)
	for !hlsSegmentReady(segDir, 1) && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if !hlsSegmentReady(segDir, 1) {
		t.Fatal("session did not produce follow-up segment 1 without a request")
	}
	// A cached segment is served without waiting for any session.
	rec = doRequest(h, http.MethodGet, base+"/hls/seg_00001.ts?w=320", "")
	if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
		t.Fatalf("segment 1 = %d (%d bytes)", rec.Code, rec.Body.Len())
	}
}
