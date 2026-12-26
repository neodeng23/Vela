package main

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestIdentityMiddlewareInjectsUser(t *testing.T) {
	var got int64
	h := withIdentity(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = userIDFromContext(r.Context())
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if got != singleUserID || got == 0 {
		t.Fatalf("userIDFromContext = %d, want %d", got, singleUserID)
	}
	if userIDFromContext(context.Background()) != 0 {
		t.Fatal("context without identity should yield 0")
	}
}

func TestManualEditEntitiesFiltersAndProjection(t *testing.T) {
	s, db := newTestServer(t)
	root := t.TempDir()
	now := "2026-12-25T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('mv','movie','local',?,?)`, root, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	wRes, err := db.Exec(`INSERT INTO work (kind, title, year, field_owners, created_at, updated_at) VALUES ('movie','Old Title',1999,'{"title":"scrape:dmm"}',?,?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	workID, _ := wRes.LastInsertId()
	fRes, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, container, video_codec, audio_codec, width, bitrate, valid, created_at)
	                      VALUES (?, ?, 'video', 5, 'a.mp4', 'a.mp4', 'matched', 'mp4', 'h264', 'aac', 1920, 4000000, 1, ?)`, libID, workID, now)
	if err != nil {
		t.Fatal(err)
	}
	fileID, _ := fRes.LastInsertId()
	if _, err := db.Exec(`INSERT INTO person (name, normalized_name, kind, updated_at, created_at) VALUES ('Jane Doe','jane doe','person',?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	var personID int64
	_ = db.QueryRow(`SELECT id FROM person WHERE normalized_name='jane doe'`).Scan(&personID)
	if _, err := db.Exec(`INSERT INTO work_person (work_id, person_id, role) VALUES (?, ?, 'actress')`, workID, personID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO tag (name, normalized_name) VALUES ('Drama','drama')`); err != nil {
		t.Fatal(err)
	}
	var tagID int64
	_ = db.QueryRow(`SELECT id FROM tag WHERE normalized_name='drama'`).Scan(&tagID)
	if _, err := db.Exec(`INSERT INTO work_tag (work_id, tag_id) VALUES (?, ?)`, workID, tagID); err != nil {
		t.Fatal(err)
	}
	h := s.routes()

	// PATCH work manual fields → owners updated to user.
	rec := doRequest(h, http.MethodPatch, "/api/works/"+strconv.FormatInt(workID, 10),
		`{"title":"New Title","year":2024,"maker":"Maker X","release_family":"censored","critic_rating":8.5,"release_date":"2024-02-03"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch work = %d %s", rec.Code, rec.Body.String())
	}
	var title, owners string
	var year int64
	if err := db.QueryRow(`SELECT title, year, field_owners FROM work WHERE id=?`, workID).Scan(&title, &year, &owners); err != nil {
		t.Fatal(err)
	}
	if title != "New Title" || year != 2024 {
		t.Fatalf("work not updated: title=%q year=%d", title, year)
	}
	var ownerMap map[string]string
	if err := json.Unmarshal([]byte(owners), &ownerMap); err != nil {
		t.Fatalf("field_owners invalid: %v (%s)", err, owners)
	}
	for _, k := range []string{"title", "year", "maker", "release_family", "critic_rating", "release_date"} {
		if ownerMap[k] != "user" {
			t.Fatalf("owner[%s] = %q, want user (owners=%s)", k, ownerMap[k], owners)
		}
	}
	if ownerMap["synopsis"] == "user" {
		t.Fatalf("untouched owner overwritten: %s", owners)
	}
	if rec := doRequest(h, http.MethodPatch, "/api/works/"+strconv.FormatInt(workID, 10), `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty patch = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodPatch, "/api/works/"+strconv.FormatInt(workID, 10), `{"release_family":"nope"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad family = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodPatch, "/api/works/"+strconv.FormatInt(workID, 10), `{"title":" "}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty title = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodPatch, "/api/works/99999", `{"title":"x"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("missing work patch = %d", rec.Code)
	}

	// Persons / tags endpoints and work filters.
	rec = doRequest(h, http.MethodGet, "/api/persons", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"Jane Doe"`) || !strings.Contains(rec.Body.String(), `"work_count":1`) {
		t.Fatalf("persons list = %d %.300s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(h, http.MethodGet, "/api/persons/"+strconv.FormatInt(personID, 10), ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Jane Doe"`) {
		t.Fatalf("person detail = %d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(h, http.MethodGet, "/api/persons/99999", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing person = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodGet, "/api/tags", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Drama"`) {
		t.Fatalf("tags list = %d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(h, http.MethodGet, "/api/tags/"+strconv.FormatInt(tagID, 10), ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"Drama"`) {
		t.Fatalf("tag detail = %d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(h, http.MethodGet, "/api/works?person_id="+strconv.FormatInt(personID, 10), ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":1`) {
		t.Fatalf("works by person = %d %.200s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(h, http.MethodGet, "/api/works?tag_ids="+strconv.FormatInt(tagID, 10), ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":1`) {
		t.Fatalf("works by tag = %d %.200s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(h, http.MethodGet, "/api/works?person_id=99999", ""); !strings.Contains(rec.Body.String(), `"total":0`) {
		t.Fatalf("works by unknown person = %.200s", rec.Body.String())
	}

	// Projection patch.
	if rec := doRequest(h, http.MethodPatch, "/api/files/"+strconv.FormatInt(fileID, 10)+"/projection", `{"projection":"equirect180"}`); rec.Code != http.StatusOK {
		t.Fatalf("patch projection = %d %s", rec.Code, rec.Body.String())
	}
	var proj string
	_ = db.QueryRow(`SELECT projection FROM media_file WHERE id=?`, fileID).Scan(&proj)
	if proj != "equirect180" {
		t.Fatalf("projection = %q", proj)
	}
	if rec := doRequest(h, http.MethodPatch, "/api/files/"+strconv.FormatInt(fileID, 10)+"/projection", `{"projection":"fish"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad projection = %d", rec.Code)
	}
}

func TestFileTracksSubtitleAndBackup(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	root := t.TempDir()
	now := "2026-12-25T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('mv','movie','local',?,?)`, root, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	wRes, err := db.Exec(`INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','Film',?,?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	workID, _ := wRes.LastInsertId()
	if err := os.WriteFile(filepath.Join(root, "Film.mp4"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Film.vtt"), []byte("WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nhi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Other.vtt"), []byte("WEBVTT\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fRes, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, container, video_codec, audio_codec, width, bitrate, valid, created_at)
	                      VALUES (?, ?, 'video', 1, 'Film.mp4', 'Film.mp4', 'matched', 'mp4', 'h264', 'aac', 1920, 4000000, 1, ?)`, libID, workID, now)
	if err != nil {
		t.Fatal(err)
	}
	fid, _ := fRes.LastInsertId()
	if _, err := db.Exec(`INSERT INTO media_stream (media_file_id, "index", kind, codec, language, channels, is_default) VALUES
		(?, 0, 'video', 'h264', NULL, NULL, 1),
		(?, 1, 'audio', 'aac', 'jpn', 2, 1),
		(?, 2, 'audio', 'dts', 'eng', 6, 0),
		(?, 3, 'subtitle', 'subrip', 'chi', NULL, 0),
		(?, 4, 'subtitle', 'hdmv_pgs_subtitle', 'eng', NULL, 0)`, fid, fid, fid, fid, fid); err != nil {
		t.Fatal(err)
	}
	h := s.routes()

	rec := doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fid, 10)+"/tracks", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("tracks = %d %s", rec.Code, rec.Body.String())
	}
	var tr tracksJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &tr); err != nil {
		t.Fatal(err)
	}
	if len(tr.Audio) != 2 || tr.Audio[0].Ordinal != 0 || tr.Audio[1].Codec != "dts" || tr.Audio[1].Channels != 6 {
		t.Fatalf("audio tracks = %+v", tr.Audio)
	}
	if len(tr.Subtitles) != 3 {
		t.Fatalf("subtitle tracks = %+v", tr.Subtitles)
	}
	emb0, emb1, ext0 := tr.Subtitles[0], tr.Subtitles[1], tr.Subtitles[2]
	if emb0.Key != "emb-0" || !emb0.Convertible || emb0.URL == "" {
		t.Fatalf("emb0 = %+v", emb0)
	}
	if emb1.Key != "emb-1" || emb1.Convertible || emb1.URL != "" {
		t.Fatalf("emb1 (bitmap) = %+v", emb1)
	}
	if ext0.Key != "ext-0" || !ext0.Convertible || ext0.FileName != "Film.vtt" || ext0.URL == "" {
		t.Fatalf("ext0 = %+v (Other.vtt should be ignored)", ext0)
	}
	// Bitmap subtitle must be rejected, external .vtt served verbatim.
	if rec := doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fid, 10)+"/subtitles/emb-1.vtt", ""); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("bitmap subtitle = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fid, 10)+"/subtitles/ext-0.vtt", "")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "WEBVTT") || !strings.Contains(rec.Header().Get("Content-Type"), "text/vtt") {
		t.Fatalf("external vtt = %d %q", rec.Code, rec.Body.String())
	}
	if rec := doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fid, 10)+"/subtitles/bogus.vtt", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad subtitle name = %d", rec.Code)
	}

	// Audio selection forces HLS transcode with a=<ordinal> in the source URL.
	rec = doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fid, 10)+"/plan?audio=1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("plan audio = %d %s", rec.Code, rec.Body.String())
	}
	var plan map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	if plan["protocol"] != "hls" || !strings.Contains(plan["src"].(string), "a=1") {
		t.Fatalf("audio plan = %v", plan)
	}
	// force=transcode overrides normal selection.
	rec = doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fid, 10)+"/plan?force=transcode", "")
	var fplan map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &fplan)
	if fplan["protocol"] != "hls" || fplan["reason"] != "forced transcode" {
		t.Fatalf("force plan = %v", fplan)
	}

	// Backup streams a real SQLite file.
	rec = doRequest(h, http.MethodGet, "/api/backup", "")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "SQLite format 3") {
		t.Fatalf("backup = %d %.100q", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "vela-backup-") {
		t.Fatalf("backup disposition = %q", rec.Header().Get("Content-Disposition"))
	}
}

func TestImageThumbGeneratedOnDemand(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	if err := os.MkdirAll(filepath.Join(s.dataDir, "images"), 0o755); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 640, 480))
	for y := 0; y < 480; y++ {
		for x := 0; x < 640; x++ {
			img.Set(x, y, color.RGBA{R: 200, G: 40, B: 20, A: 255})
		}
	}
	f, err := os.Create(filepath.Join(s.dataDir, "images", "poster.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(f, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	now := "2026-12-25T00:00:00Z"
	res, err := db.Exec(`INSERT INTO image (kind, path, created_at) VALUES ('poster','images/poster.jpg',?)`, now)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	rec := doRequest(s.routes(), http.MethodGet, "/image/"+strconv.FormatInt(id, 10)+"?w=320", "")
	if rec.Code != http.StatusOK || rec.Body.Len() == 0 || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("thumb response = %d %q len=%d", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}
	thumbPath := filepath.Join(s.dataDir, "images", "thumbs", strconv.FormatInt(id, 10)+".jpg")
	if _, err := os.Stat(thumbPath); err != nil {
		t.Fatalf("thumb file missing: %v", err)
	}
	var stored string
	if err := db.QueryRow(`SELECT thumb_path FROM image WHERE id=?`, id).Scan(&stored); err != nil || stored != "images/thumbs/"+strconv.FormatInt(id, 10)+".jpg" {
		t.Fatalf("thumb_path = %q err=%v", stored, err)
	}
	// A second request serves the cached thumb.
	rec2 := doRequest(s.routes(), http.MethodGet, "/image/"+strconv.FormatInt(id, 10)+"?w=300", "")
	if rec2.Code != http.StatusOK || rec2.Body.Len() != rec.Body.Len() {
		t.Fatalf("cached thumb = %d len=%d vs %d", rec2.Code, rec2.Body.Len(), rec.Body.Len())
	}
}

func TestEmbeddedSubtitleConversionWithFFmpeg(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not available")
	}
	s, db := newTestServer(t)
	root := t.TempDir()
	sub := filepath.Join(root, "sub.srt")
	if err := os.WriteFile(sub, []byte("1\n00:00:00,000 --> 00:00:00,800\nhello sub\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	media := filepath.Join(root, "cli.mkv")
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "color=c=black:s=64x64:d=1:r=5",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1",
		"-f", "lavfi", "-i", "sine=frequency=880:duration=1",
		"-i", sub,
		"-map", "0:v", "-map", "1:a", "-map", "2:a", "-map", "3:s",
		"-c:v", "libx264", "-c:a", "aac", "-c:s", "srt", media)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg fixture failed: %v: %s", err, out)
	}
	now := "2026-12-25T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('mv','movie','local',?,?)`, root, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	wRes, err := db.Exec(`INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','Cli',?,?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	workID, _ := wRes.LastInsertId()
	fRes, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, container, video_codec, audio_codec, width, bitrate, valid, duration_sec, created_at)
	                      VALUES (?, ?, 'video', 1000, 'cli.mkv', 'cli.mkv', 'matched', 'mkv', 'h264', 'aac', 64, 400000, 1, 1, ?)`, libID, workID, now)
	if err != nil {
		t.Fatal(err)
	}
	fid, _ := fRes.LastInsertId()
	if _, err := db.Exec(`INSERT INTO media_stream (media_file_id, "index", kind, codec, language, channels, is_default) VALUES
		(?, 0, 'video', 'h264', NULL, NULL, 1),
		(?, 1, 'audio', 'aac', 'jpn', 1, 1),
		(?, 2, 'audio', 'aac', 'eng', 1, 0),
		(?, 3, 'subtitle', 'subrip', 'chi', NULL, 0)`, fid, fid, fid, fid); err != nil {
		t.Fatal(err)
	}
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fid, 10)+"/subtitles/emb-0.vtt", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "WEBVTT") || !strings.Contains(rec.Body.String(), "hello sub") {
		t.Fatalf("embedded vtt = %d %q", rec.Code, rec.Body.String())
	}
	// External sidecar .srt also converts.
	if err := os.WriteFile(filepath.Join(root, "cli.en.srt"), []byte("1\n00:00:00,000 --> 00:00:00,800\nsidecar line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec = doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fid, 10)+"/subtitles/ext-0.vtt", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "sidecar line") {
		t.Fatalf("external srt vtt = %d %q", rec.Code, rec.Body.String())
	}
}
