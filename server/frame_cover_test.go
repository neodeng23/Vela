package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/transcode"
)

func TestFrameCoverSeekSeconds(t *testing.T) {
	cases := []struct {
		dur  int64
		want int64
	}{
		{0, 30}, {60, 30}, {600, 30},
		{601, 60}, {1200, 120}, {3600, 360},
	}
	for _, c := range cases {
		if got := frameCoverSeekSeconds(c.dur); got != c.want {
			t.Errorf("frameCoverSeekSeconds(%d) = %d, want %d", c.dur, got, c.want)
		}
	}
}

func TestWorkHasPoster(t *testing.T) {
	s, db := newTestServer(t)
	ctx := context.Background()
	now := model.Now()
	w := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav','W',?,?)`, now, now)
	work, err := s.q.GetWork(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	has, err := s.workHasPoster(ctx, work)
	if err != nil || has {
		t.Fatalf("posterless work: has=%v err=%v", has, err)
	}
	mustInsert(t, db, `INSERT INTO image (kind, work_id, path, created_at) VALUES ('poster', ?, 'images/p.jpg', ?)`, w, now)
	has, err = s.workHasPoster(ctx, work)
	if err != nil || !has {
		t.Fatalf("with poster: has=%v err=%v", has, err)
	}
}

func TestFrameCoverFolderWorkIDs(t *testing.T) {
	s, db := newTestServer(t)
	ctx := context.Background()
	now := model.Now()
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('J','jav','115','root',?)`, now)
	w1 := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav','A',?,?)`, now, now)
	w2 := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav','B',?,?)`, now, now)
	w3 := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav','C',?,?)`, now, now)
	for _, p := range []struct {
		w    int64
		path string
	}{{w1, "a/1.mp4"}, {w2, "a/2.mp4"}, {w3, "b/3.mp4"}} {
		mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','f.mp4',?,0,1,?)`, lib, p.w, p.path, now)
	}
	mustInsert(t, db, `INSERT INTO image (kind, work_id, path, created_at) VALUES ('poster', ?, 'images/b.jpg', ?)`, w2, now)

	ids, err := s.frameCoverFolderWorkIDs(ctx, lib, "a")
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != w1 {
		t.Fatalf("folder a ids = %v, want [%d] (w2 has poster)", ids, w1)
	}
	ids, err = s.frameCoverFolderWorkIDs(ctx, lib, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != w1 || ids[1] != w3 {
		t.Fatalf("root ids = %v, want [%d %d]", ids, w1, w3)
	}
}

func testNoiseJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 220, 220))
	rnd := rand.New(rand.NewSource(1))
	for i := range img.Pix {
		img.Pix[i] = byte(rnd.Intn(256))
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	if buf.Len() < frameCoverMinBytes {
		t.Fatalf("noise jpeg too small: %d bytes", buf.Len())
	}
	return buf.Bytes()
}

// fakeFFmpeg returns a shell script standing in for ffmpeg: it ignores the
// arguments and writes a fixed jpeg to the last argument (the output path).
func fakeFFmpeg(t *testing.T, jpegData []byte) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "src.jpg")
	if err := os.WriteFile(src, jpegData, 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(dir, "fake-ffmpeg")
	body := "#!/bin/sh\nfor last; do :; done\ncat '" + src + "' > \"$last\"\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return script
}

func TestFrameCoverJobInstallsPosterOnce(t *testing.T) {
	s, db := newTestServer(t)
	now := model.Now()
	s.dataDir = t.TempDir()
	s.trans = &transcode.Manager{FFmpegPath: fakeFFmpeg(t, testNoiseJPEG(t))}

	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('J','jav','115','root',?)`, now)
	w := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav','W',?,?)`, now, now)
	f := mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','f.mp4','a/f.mp4',100,1,?)`, lib, w, now)

	h := s.routes()
	rec := doRequest(h, http.MethodPost, "/api/files/"+strconv.FormatInt(f, 10)+"/frame-cover", "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("frame-cover = %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		JobID int64 `json:"job_id"`
		Total int   `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.JobID == 0 || resp.Total != 1 {
		t.Fatalf("resp = %+v", resp)
	}
	deadline := time.Now().Add(5 * time.Second)
	var status string
	for time.Now().Before(deadline) {
		job, err := s.q.GetJob(context.Background(), resp.JobID)
		if err != nil {
			t.Fatal(err)
		}
		status = job.Status
		if status == "done" || status == "failed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if status != "done" {
		job, _ := s.q.GetJob(context.Background(), resp.JobID)
		t.Fatalf("job status = %s err=%v detail=%v", status, job.Error, job.Detail)
	}
	var kind, source, path string
	if err := db.QueryRow(`SELECT kind, source, path FROM image WHERE work_id = ?`, w).Scan(&kind, &source, &path); err != nil {
		t.Fatalf("poster image row: %v", err)
	}
	if kind != "poster" || source != "frame" {
		t.Fatalf("image row = kind %q source %q", kind, source)
	}
	if _, err := os.Stat(filepath.Join(s.dataDir, filepath.FromSlash(path))); err != nil {
		t.Fatalf("poster file missing: %v", err)
	}

	// Second click: work now has a cover, so the API skips it.
	rec = doRequest(h, http.MethodPost, "/api/files/"+strconv.FormatInt(f, 10)+"/frame-cover", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("second frame-cover = %d %s", rec.Code, rec.Body.String())
	}
	var skipped struct {
		Skipped bool `json:"skipped"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &skipped); err != nil {
		t.Fatal(err)
	}
	if !skipped.Skipped {
		t.Fatalf("expected skipped=true, got %s", rec.Body.String())
	}
}
