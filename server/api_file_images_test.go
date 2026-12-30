package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func makePNGBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestFolderBrowseMixesImagesWithVideos(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-30T00:00:00Z"
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('L','movie','local',?,?)`, t.TempDir(), now)
	wID := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','Video One',?,?)`, now, now)
	imgA := mustInsert(t, db, `INSERT INTO media_file (library_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, width, height, created_at) VALUES (?, 'image', 100, '相册/a.png', 'a.png', 'ignored', 1, 64, 96, ?)`, lib, now)
	imgB := mustInsert(t, db, `INSERT INTO media_file (library_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, 'image', 200, '相册/b.jpg', 'b.jpg', 'ignored', 1, ?)`, lib, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, 'image', 300, '相册/子/c.webp', 'c.webp', 'ignored', 1, ?)`, lib, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 400, '相册/v.mp4', 'v.mp4', 'matched', 1, ?)`, lib, wID, now)

	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/libraries/"+strconv.FormatInt(lib, 10)+"/folders?path=相册", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("folders = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Dirs []struct {
			Name      string `json:"name"`
			Count     int    `json:"count"`
			WorkCount int    `json:"work_count"`
		} `json:"dirs"`
		Files []struct {
			FileID     int64  `json:"file_id"`
			WorkID     int64  `json:"work_id"`
			FileName   string `json:"file_name"`
			Title      string `json:"title"`
			Kind       string `json:"kind"`
			Poster     string `json:"poster"`
			CoverShape string `json:"cover_shape"`
			SizeBytes  int64  `json:"size_bytes"`
			Width      int64  `json:"width"`
			Height     int64  `json:"height"`
		} `json:"files"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Files) != 3 {
		t.Fatalf("files = %d %v", len(out.Files), out.Files)
	}
	byName := map[string]int{}
	for i, f := range out.Files {
		byName[f.FileName] = i
	}
	a := out.Files[byName["a.png"]]
	if a.Kind != "image" || a.WorkID != 0 || a.Title != "a.png" || a.Poster != "/api/files/"+strconv.FormatInt(imgA, 10)+"/image" ||
		a.Width != 64 || a.Height != 96 || a.CoverShape != "portrait" || a.SizeBytes != 100 {
		t.Fatalf("image a = %+v", a)
	}
	b := out.Files[byName["b.jpg"]]
	if b.Kind != "image" || b.CoverShape != "landscape" || b.Poster != "/api/files/"+strconv.FormatInt(imgB, 10)+"/image" {
		t.Fatalf("image b = %+v", b)
	}
	v := out.Files[byName["v.mp4"]]
	if v.Kind != "movie" || v.WorkID != wID || v.Poster != "" {
		t.Fatalf("video = %+v", v)
	}
	// Subfolder with only an image must appear and count it (work_count = 0).
	if len(out.Dirs) != 1 || out.Dirs[0].Name != "子" || out.Dirs[0].Count != 1 || out.Dirs[0].WorkCount != 0 {
		t.Fatalf("dirs = %+v", out.Dirs)
	}
	// Subfolder view shows the image too.
	rec = doRequest(h, http.MethodGet, "/api/libraries/"+strconv.FormatInt(lib, 10)+"/folders?path=相册/子", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"file_name":"c.webp"`) {
		t.Fatalf("sub folder = %d %s", rec.Code, rec.Body.String())
	}
	// Unmatched stays video-only: images are ignored, not unmatched.
	rec = doRequest(h, http.MethodGet, "/api/unmatched", "")
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"a.png"`) {
		t.Fatalf("unmatched = %d %s", rec.Code, rec.Body.String())
	}
}

func TestImageFileEndpointAndLifecycle(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	rootA := t.TempDir()
	rootB := t.TempDir()
	now := "2026-12-30T00:00:00Z"
	libA := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('A','movie','local',?,?)`, rootA, now)
	libB := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('B','movie','local',?,?)`, rootB, now)
	raw := makePNGBytes(t, 64, 96)
	if err := os.WriteFile(filepath.Join(rootA, "pic.png"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	fid := mustInsert(t, db, `INSERT INTO media_file (library_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, width, height, created_at)
		VALUES (?, 'image', ?, 'pic.png', 'pic.png', 'ignored', 1, 64, 96, ?)`, libA, len(raw), now)
	h := s.routes()

	// Original stream serves the PNG bytes with image/png.
	rec := doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fid, 10)+"/stream", "")
	if rec.Code != http.StatusOK || rec.Body.Len() != len(raw) || !strings.HasPrefix(rec.Header().Get("Content-Type"), "image/png") {
		t.Fatalf("stream = %d ct=%s len=%d", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}

	// Thumbnail endpoint: ffmpeg-generated JPEG cached under dataDir/image-thumbs.
	rec = doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fid, 10)+"/image?w=120", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("thumb = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		if !strings.HasPrefix(rec.Header().Get("Content-Type"), "image/jpeg") {
			t.Fatalf("thumb ct = %s", rec.Header().Get("Content-Type"))
		}
		body := rec.Body.Bytes()
		if len(body) < 3 || body[0] != 0xFF || body[1] != 0xD8 {
			t.Fatalf("thumb is not jpeg: % x", body[:min(8, len(body))])
		}
		matches, _ := filepath.Glob(filepath.Join(s.dataDir, "image-thumbs", "*.jpg"))
		if len(matches) != 1 {
			t.Fatalf("thumb cache files = %v", matches)
		}
	}
	// A non-image media_file is rejected by the image endpoint.
	if _, err := db.Exec(`UPDATE media_file SET file_kind = 'video' WHERE id = ?`, fid); err != nil {
		t.Fatal(err)
	}
	if rec = doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fid, 10)+"/image", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("video on image endpoint = %d", rec.Code)
	}
	if _, err := db.Exec(`UPDATE media_file SET file_kind = 'image' WHERE id = ?`, fid); err != nil {
		t.Fatal(err)
	}

	// Rename keeps the image ignored and detached from works.
	rec = doRequest(h, http.MethodPost, "/api/files/"+strconv.FormatInt(fid, 10)+"/rename", `{"name":"renamed.png"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(rootA, "renamed.png")); err != nil {
		t.Fatal(err)
	}
	var kind, status, rel, name string
	var workID sql.NullInt64
	if err := db.QueryRow(`SELECT file_kind, match_status, relative_path, file_name, work_id FROM media_file WHERE id = ?`, fid).
		Scan(&kind, &status, &rel, &name, &workID); err != nil {
		t.Fatal(err)
	}
	if kind != "image" || status != "ignored" || workID.Valid || rel != "renamed.png" || name != "renamed.png" {
		t.Fatalf("after rename = kind %s status %s work %v rel %s name %s", kind, status, workID, rel, name)
	}

	// Move across libraries keeps it an image file; RematchFile must not parse it.
	rec = doRequest(h, http.MethodPost, "/api/files/"+strconv.FormatInt(fid, 10)+"/move", `{"target_library_id":`+strconv.FormatInt(libB, 10)+`}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("move = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(rootB, "renamed.png")); err != nil {
		t.Fatal(err)
	}
	var libNow int64
	var workNow int64
	if err := db.QueryRow(`SELECT library_id, file_kind, match_status, COALESCE(work_id, 0) FROM media_file WHERE id = ?`, fid).
		Scan(&libNow, &kind, &status, &workNow); err != nil {
		t.Fatal(err)
	}
	if libNow != libB || kind != "image" || status != "ignored" || workNow != 0 {
		t.Fatalf("after move lib=%d kind=%s status=%s work=%d", libNow, kind, status, workNow)
	}
	// Folder browse on B shows it.
	rec = doRequest(h, http.MethodGet, "/api/libraries/"+strconv.FormatInt(libB, 10)+"/folders", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"file_name":"renamed.png"`) {
		t.Fatalf("folders B = %d %s", rec.Code, rec.Body.String())
	}

	// Delete removes the file + cached thumbs and marks the row invalid.
	rec = doRequest(h, http.MethodDelete, "/api/files/"+strconv.FormatInt(fid, 10), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(rootB, "renamed.png")); !os.IsNotExist(err) {
		t.Fatal("deleted image still exists")
	}
	var valid int
	if err := db.QueryRow(`SELECT valid FROM media_file WHERE id = ?`, fid).Scan(&valid); err != nil {
		t.Fatal(err)
	}
	if valid != 0 {
		t.Fatalf("valid = %d", valid)
	}
	if matches, _ := filepath.Glob(filepath.Join(s.dataDir, "image-thumbs", "f"+strconv.FormatInt(fid, 10)+"_*.jpg")); len(matches) != 0 {
		t.Fatalf("cached thumbs left after delete: %v", matches)
	}
}

func TestFolderBrowseExactPathWithSpecialChars(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-30T00:00:00Z"
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('L','movie','local',?,?)`, t.TempDir(), now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, 'image', 10, '100%_相册/a.png', 'a.png', 'ignored', 1, ?)`, lib, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, 'image', 20, '100xx相册/b.png', 'b.png', 'ignored', 1, ?)`, lib, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, 'image', 30, '100%_相册/子/c.png', 'c.png', 'ignored', 1, ?)`, lib, now)
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/libraries/"+strconv.FormatInt(lib, 10)+"/folders?path="+url.QueryEscape("100%_相册"), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("folders = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Dirs []struct {
			Name  string `json:"name"`
			Count int    `json:"count"`
		} `json:"dirs"`
		Files []struct {
			FileName string `json:"file_name"`
		} `json:"files"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Files) != 1 || out.Files[0].FileName != "a.png" {
		t.Fatalf("files = %+v", out.Files)
	}
	if len(out.Dirs) != 1 || out.Dirs[0].Name != "子" || out.Dirs[0].Count != 1 {
		t.Fatalf("dirs = %+v", out.Dirs)
	}
}
