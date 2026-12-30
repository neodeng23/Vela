package main

import (
	"archive/tar"
	"bytes"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeng23/Vela/core/model"
)

// readTarEntries parses a tar byte stream into name -> content.
func readTarEntries(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	tr := tar.NewReader(bytes.NewReader(data))
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatalf("tar.Next: %v", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatalf("read tar entry %s: %v", hdr.Name, err)
		}
		out[hdr.Name] = b
	}
}

func TestSyncExportStripsLocalAndSecrets(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec(`INSERT INTO library (id, name, kind, source, root_cid, created_at) VALUES (1, 'J', 'jav', '115', 'cid-root', '2026-01-01T00:00:00Z')`)
	exec(`INSERT INTO library (id, name, kind, source, root_path, created_at) VALUES (2, 'PVR', 'jav', 'local', '/Volumes/Media/PVR', '2026-01-01T00:00:00Z')`)
	exec(`INSERT INTO work (id, kind, title, created_at, updated_at) VALUES (10, 'jav', 'w-115', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)
	exec(`INSERT INTO work (id, kind, title, created_at, updated_at) VALUES (11, 'jav', 'w-local', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)
	exec(`INSERT INTO media_file (library_id, work_id, size_bytes, relative_path, file_name, valid, created_at) VALUES (1, 10, 100, 'a/x.mp4', 'x.mp4', 1, '2026-01-01T00:00:00Z')`)
	exec(`INSERT INTO media_file (library_id, work_id, size_bytes, relative_path, file_name, valid, created_at) VALUES (2, 11, 200, 'y.mp4', 'y.mp4', 1, '2026-01-01T00:00:00Z')`)
	exec(`INSERT INTO setting (key, value, updated_at) VALUES ('115.cookie', 'UID=secret', '2026-01-01T00:00:00Z')`)
	exec(`INSERT INTO job (type, status, created_at) VALUES ('scan', 'done', '2026-01-01T00:00:00Z')`)
	// A 115-work image (exported via manifest + /api/sync/images) and a
	// local-only work image (dropped with its work). The 115 image has a
	// derivative path set on the Mac side; the snapshot must clear it.
	imgDir := filepath.Join(s.dataDir, "images", "work_10")
	if err := os.MkdirAll(imgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(imgDir, "poster.jpg"), []byte("jpg-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	localImg := filepath.Join(s.dataDir, "images", "work_11")
	if err := os.MkdirAll(localImg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localImg, "poster.jpg"), []byte("local-only"), 0o644); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO image (id, kind, work_id, path, thumb_path, mid_path, created_at) VALUES (1, 'poster', 10, 'images/work_10/poster.jpg', 'images/thumbs/1.jpg', 'images/mid/1.jpg', '2026-01-01T00:00:00Z')`)
	// A second row pointing at the same file (live data has a few of these):
	// the manifest must list the path once.
	exec(`INSERT INTO image (id, kind, work_id, path, created_at) VALUES (3, 'poster', 10, 'images/work_10/poster.jpg', '2026-01-01T00:00:00Z')`)
	exec(`INSERT INTO image (id, kind, work_id, path, created_at) VALUES (2, 'poster', 11, 'images/work_11/poster.jpg', '2026-01-01T00:00:00Z')`)

	rec := doRequest(s.routes(), http.MethodPost, "/api/sync/export", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("export = %d %s", rec.Code, rec.Body.String())
	}
	entries := readTarEntries(t, rec.Body.Bytes())
	if _, ok := entries["manifest.json"]; !ok {
		t.Fatalf("missing manifest.json; entries: %v", keysOf(entries))
	}
	// Images are no longer in the archive.
	for name := range entries {
		if strings.HasPrefix(name, "images/") {
			t.Fatalf("images must not be in the export archive; found %s", name)
		}
	}
	if _, ok := entries["vela.db"]; ok {
		t.Fatalf("raw vela.db must not be in the chunked export archive")
	}
	var man syncManifest
	if err := json.Unmarshal(entries["manifest.json"], &man); err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if len(man.DBChunks) == 0 || man.DBSHA256 == "" || man.DBSize <= 0 {
		t.Fatalf("manifest missing db chunk metadata: %+v", man)
	}
	chunkEntries := 0
	for name := range entries {
		if strings.HasPrefix(name, syncDBChunkPrefix) {
			chunkEntries++
		}
	}
	if chunkEntries == 0 {
		t.Fatalf("first export (empty known list) must include all db chunks")
	}
	dbBytes, _ := syncArchiveSnapshot(t, rec.Body.Bytes(), "")
	if int64(len(dbBytes)) != man.DBSize {
		t.Fatalf("reconstructed db size = %d, want %d", len(dbBytes), man.DBSize)
	}
	if man.SchemaVersion == 0 {
		t.Fatalf("manifest schema_version missing: %+v", man)
	}
	// Manifest lists only the 115-work original, with size + sha1.
	if len(man.Images) != 1 || man.Images[0].Path != "images/work_10/poster.jpg" {
		t.Fatalf("manifest images = %+v; want only the 115 poster", man.Images)
	}
	if man.Images[0].Size != int64(len("jpg-bytes")) || man.Images[0].SHA1 != sha1Hex("jpg-bytes") {
		t.Fatalf("manifest image entry = %+v", man.Images[0])
	}
	// The hash cache makes a second export reuse the hash (no recompute).
	cache := s.readSyncHashCache()
	if c, ok := cache.Files["images/work_10/poster.jpg"]; !ok || c.SHA1 != sha1Hex("jpg-bytes") {
		t.Fatalf("hash cache not written: %+v", cache)
	}

	// /api/sync/images streams exactly the requested originals; unsafe or
	// missing paths are skipped (the puller works off the manifest).
	body := `{"paths":["images/work_10/poster.jpg","../vela.db","images/../../vela.db","vela.db","images/work_999/missing.jpg"]}`
	rec = doRequest(s.routes(), http.MethodPost, "/api/sync/images", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("images = %d %s", rec.Code, rec.Body.String())
	}
	got := readTarEntries(t, rec.Body.Bytes())
	if string(got["images/work_10/poster.jpg"]) != "jpg-bytes" {
		t.Fatalf("requested image missing; entries: %v", keysOf(got))
	}
	if len(got) != 1 {
		t.Fatalf("unsafe/missing paths must be skipped; entries: %v", keysOf(got))
	}
	if _, ok := got["vela.db"]; ok {
		t.Fatalf("path traversal reached vela.db")
	}
	rec = doRequest(s.routes(), http.MethodPost, "/api/sync/images", `{"paths":[]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("empty paths = %d, want 400", rec.Code)
	}

	snapPath := filepath.Join(t.TempDir(), "snap.db")
	if err := os.WriteFile(snapPath, dbBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	sdb, err := sql.Open("sqlite", "file:"+snapPath)
	if err != nil {
		t.Fatal(err)
	}
	defer sdb.Close()
	count := func(q string) int {
		t.Helper()
		var n int
		if err := sdb.QueryRow(q).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	if n := count(`SELECT count(*) FROM library`); n != 1 {
		t.Fatalf("library count = %d, want 1 (local dropped)", n)
	}
	if n := count(`SELECT count(*) FROM library WHERE source <> '115'`); n != 0 {
		t.Fatalf("local library survived export")
	}
	if n := count(`SELECT count(*) FROM work`); n != 1 {
		t.Fatalf("work count = %d, want 1 (local-only work dropped)", n)
	}
	if n := count(`SELECT count(*) FROM work WHERE id = 10`); n != 1 {
		t.Fatalf("115 work missing from snapshot")
	}
	if n := count(`SELECT count(*) FROM media_file`); n != 1 {
		t.Fatalf("media_file count = %d, want 1", n)
	}
	if n := count(`SELECT count(*) FROM image`); n != 2 {
		t.Fatalf("image count = %d, want 2 (local-only image dropped by cascade, duplicate path kept)", n)
	}
	if n := count(`SELECT count(DISTINCT path) FROM image`); n != 1 {
		t.Fatalf("distinct image paths = %d, want 1", n)
	}
	if n := count(`SELECT count(*) FROM image WHERE thumb_path IS NOT NULL OR mid_path IS NOT NULL`); n != 0 {
		t.Fatalf("derivative paths must be cleared in the snapshot")
	}
	if n := count(`SELECT count(*) FROM setting`); n != 0 {
		t.Fatalf("setting not stripped from snapshot")
	}
	if n := count(`SELECT count(*) FROM job`); n != 0 {
		t.Fatalf("job not stripped from snapshot")
	}
}

func sha1Hex(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func keysOf(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// syncArchiveSnapshot parses manifest.json from an export tar archive and
// reconstructs the full snapshot database from its chunks (reusing chunks in
// baselinePath when provided).
func syncArchiveSnapshot(t *testing.T, data []byte, baselinePath string) ([]byte, syncManifest) {
	t.Helper()
	entries := readTarEntries(t, data)
	var man syncManifest
	if err := json.Unmarshal(entries["manifest.json"], &man); err != nil {
		t.Fatalf("manifest: %v", err)
	}
	tarPath := filepath.Join(t.TempDir(), "export.tar")
	if err := os.WriteFile(tarPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "snap.db")
	if _, err := reconstructSyncDB(tarPath, out, baselinePath, man); err != nil {
		t.Fatalf("reconstructSyncDB: %v", err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b, man
}

func TestImportSyncArchiveSwapsDataKeepsCookie(t *testing.T) {
	// Build a snapshot db with a 115 library + work + file.
	srcSrv, srcDB := newTestServer(t)
	if _, err := srcDB.Exec(`INSERT INTO library (id, name, kind, source, root_cid, created_at) VALUES (1, 'J-new', 'jav', '115', 'cid', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO work (id, kind, title, created_at, updated_at) VALUES (10, 'jav', 'w-new', '2026-02-01T00:00:00Z', '2026-02-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO media_file (library_id, work_id, size_bytes, relative_path, file_name, valid, created_at) VALUES (1, 10, 100, 'a/x.mp4', 'x.mp4', 1, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	tmpSnap := filepath.Join(t.TempDir(), "snap.db")
	esc := "'" + tmpSnap + "'"
	if _, err := srcDB.Exec("VACUUM INTO " + esc); err != nil {
		t.Fatal(err)
	}

	// Build the archive: manifest + vela.db (no images in the archive).
	archPath := filepath.Join(t.TempDir(), "incoming.tar")
	af, err := os.Create(archPath)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(af)
	if err := writeTarBytes(tw, "manifest.json", []byte(`{"schema_version":6}`)); err != nil {
		t.Fatal(err)
	}
	if err := writeTarFile(tw, tmpSnap, "vela.db"); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := af.Close(); err != nil {
		t.Fatal(err)
	}
	_ = srcSrv

	// Target data dir: an old DB with a cookie + images already merged in
	// by pullSyncImages (one referenced by the new DB, one stale).
	dataDir := t.TempDir()
	oldDB, _, err := model.Open(filepath.Join(dataDir, "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := oldDB.Exec(`INSERT INTO setting (key, value, updated_at) VALUES ('115.cookie', 'UID=keep-me', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := oldDB.Exec(`INSERT INTO library (id, name, kind, source, root_cid, created_at) VALUES (99, 'OLD', 'jav', '115', 'old', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := oldDB.Close(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"new.jpg", "old.jpg"} {
		if err := os.MkdirAll(filepath.Join(dataDir, "images"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dataDir, "images", name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := importSyncArchive(dataDir, archPath); err != nil {
		t.Fatalf("importSyncArchive: %v", err)
	}

	got, _, err := model.Open(filepath.Join(dataDir, "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer got.Close()
	var libName string
	if err := got.QueryRow(`SELECT name FROM library WHERE id = 1`).Scan(&libName); err != nil || libName != "J-new" {
		t.Fatalf("library = %q, %v; want J-new", libName, err)
	}
	var n int
	if err := got.QueryRow(`SELECT count(*) FROM library`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("library count = %d, %v; want 1 (target old data gone)", n, err)
	}
	var cookie string
	if err := got.QueryRow(`SELECT value FROM setting WHERE key = '115.cookie'`).Scan(&cookie); err != nil || cookie != "UID=keep-me" {
		t.Fatalf("cookie not preserved: %q %v", cookie, err)
	}
	// The clean snapshot is kept as the incremental-sync baseline; it must
	// not include the local 115 cookie inserted into the live DB above.
	basePath := filepath.Join(dataDir, syncBaselineName)
	if st, err := os.Stat(basePath); err != nil || st.Size() == 0 {
		t.Fatalf("sync baseline missing after import: %v %v", st, err)
	}
	baseDB, err := sql.Open("sqlite", "file:"+basePath)
	if err != nil {
		t.Fatal(err)
	}
	var baseSettings int
	if err := baseDB.QueryRow(`SELECT count(*) FROM setting`).Scan(&baseSettings); err != nil {
		baseDB.Close()
		t.Fatal(err)
	}
	baseDB.Close()
	if baseSettings != 0 {
		t.Fatalf("baseline snapshot must stay clean (settings=%d)", baseSettings)
	}
	// images/ is merged in place by the puller, never rotated by the import.
	if b, err := os.ReadFile(filepath.Join(dataDir, "images", "new.jpg")); err != nil || string(b) != "new.jpg" {
		t.Fatalf("merged image must survive import: %q %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(dataDir, "images", "old.jpg")); err != nil || string(b) != "old.jpg" {
		t.Fatalf("images/ must not be rotated by import: %q %v", b, err)
	}
	backups, err := filepath.Glob(filepath.Join(dataDir, "backups", "db-pre-sync-*", "vela.db"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("pre-sync backup missing: %v %v", backups, err)
	}
}

func TestSyncMergeUserStateByNaturalKey(t *testing.T) {
	s, db := newTestServer(t)
	if _, err := db.Exec(`INSERT INTO work (id, kind, jav_number, title, year, created_at, updated_at) VALUES (10, 'jav', 'ABC-001', 'work a', 2020, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	body := `{"progress":[{"work":{"jav_number":"ABC-001","kind":"jav","title":"ignored"},"position_sec":123,"duration_sec":3600,"finished":false,"updated_at":"2026-12-27T10:00:00Z"}],"work_state":[{"work":{"jav_number":"ABC-001","kind":"jav","title":"ignored"},"is_favorite":true,"is_watched":true,"user_rating":4,"climax_count":2,"updated_at":"2026-12-27T10:00:00Z"}]}`
	rec := doRequest(s.routes(), http.MethodPost, "/api/sync/merge", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("merge = %d %s", rec.Code, rec.Body.String())
	}
	out := decodeMap(t, rec)
	if int(out["progress_updated"].(float64)) != 1 || int(out["work_state_updated"].(float64)) != 1 {
		t.Fatalf("merge counts: %s", rec.Body.String())
	}
	var pos int64
	if err := db.QueryRow(`SELECT position_sec FROM play_progress WHERE work_id = 10`).Scan(&pos); err != nil || pos != 123 {
		t.Fatalf("progress = %d, %v", pos, err)
	}
	var fav, watched, rating, climax int64
	if err := db.QueryRow(`SELECT is_favorite, is_watched, COALESCE(user_rating,0), COALESCE(climax_count,0) FROM work WHERE id = 10`).Scan(&fav, &watched, &rating, &climax); err != nil {
		t.Fatal(err)
	}
	if fav != 1 || watched != 1 || rating != 4 || climax != 2 {
		t.Fatalf("work state = %d/%d/%d/%d", fav, watched, rating, climax)
	}
	// Older timestamps must be ignored.
	older := `{"progress":[{"work":{"jav_number":"ABC-001","kind":"jav"},"position_sec":1,"duration_sec":10,"updated_at":"2026-12-26T10:00:00Z"}],"work_state":[{"work":{"jav_number":"ABC-001","kind":"jav"},"is_favorite":false,"updated_at":"2026-12-26T10:00:00Z"}]}`
	rec = doRequest(s.routes(), http.MethodPost, "/api/sync/merge", older)
	if rec.Code != http.StatusOK {
		t.Fatalf("older merge = %d %s", rec.Code, rec.Body.String())
	}
	if err := db.QueryRow(`SELECT position_sec FROM play_progress WHERE work_id = 10`).Scan(&pos); err != nil || pos != 123 {
		t.Fatalf("older progress overwrote: %d %v", pos, err)
	}
	if err := db.QueryRow(`SELECT is_favorite FROM work WHERE id = 10`).Scan(&fav); err != nil || fav != 1 {
		t.Fatalf("older work state overwrote: %d %v", fav, err)
	}
}

func TestSyncRunTwoWayMerge(t *testing.T) {
	src, srcDB := newTestServer(t)
	src.dataDir = t.TempDir()
	if _, err := srcDB.Exec(`INSERT INTO library (id, name, kind, source, root_cid, created_at) VALUES (1, 'J', 'jav', '115', 'cid-root', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO work (id, kind, jav_number, title, year, created_at, updated_at) VALUES (10, 'jav', 'ABC-777', 'w', 2020, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO media_file (library_id, work_id, size_bytes, relative_path, file_name, valid, created_at) VALUES (1, 10, 100, 'a/x.mp4', 'x.mp4', 1, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	// Two originals on the primary.
	for name, content := range map[string]string{"work_10/poster.jpg": "poster-v1", "work_10/still.jpg": "still"} {
		if err := os.MkdirAll(filepath.Join(src.dataDir, "images", "work_10"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(src.dataDir, "images", name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := srcDB.Exec(`INSERT INTO image (id, kind, work_id, path, created_at) VALUES (1, 'poster', 10, 'images/work_10/poster.jpg', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO image (id, kind, work_id, path, created_at) VALUES (2, 'still', 10, 'images/work_10/still.jpg', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	srcHTTP := httptest.NewServer(src.routes())
	defer srcHTTP.Close()

	dst, dstDB := newTestServer(t)
	dst.dataDir = t.TempDir()
	// Local work with a different row id but the same natural key.
	if _, err := dstDB.Exec(`INSERT INTO work (id, kind, jav_number, title, year, created_at, updated_at, is_favorite) VALUES (77, 'jav', 'ABC-777', 'w', 2020, '2026-01-01T00:00:00Z', '2026-12-27T09:00:00Z', 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := dstDB.Exec(`INSERT INTO play_progress (work_id, position_sec, duration_sec, finished, updated_at) VALUES (77, 456, 3600, 0, '2026-12-27T09:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	rec := doRequest(dst.routes(), http.MethodPut, "/api/sync/config", `{"base_url":"`+srcHTTP.URL+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("config = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(dst.routes(), http.MethodPost, "/api/sync/run", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("run = %d %s", rec.Code, rec.Body.String())
	}
	out := decodeMap(t, rec)
	if out["restart_required"] != true {
		t.Fatalf("run response: %s", rec.Body.String())
	}
	if out["images_fetched"] != float64(2) {
		t.Fatalf("first pull must fetch both originals: %s", rec.Body.String())
	}
	if st, err := os.Stat(filepath.Join(dst.dataDir, "tmp", syncIncomingName)); err != nil || st.Size() == 0 {
		t.Fatalf("incoming archive missing: %v %v", st, err)
	}
	for name, want := range map[string]string{"poster.jpg": "poster-v1", "still.jpg": "still"} {
		if b, err := os.ReadFile(filepath.Join(dst.dataDir, "images", "work_10", name)); err != nil || string(b) != want {
			t.Fatalf("image %s after first pull = %q, %v", name, b, err)
		}
	}
	var fav, pos int64
	if err := srcDB.QueryRow(`SELECT is_favorite FROM work WHERE id = 10`).Scan(&fav); err != nil || fav != 1 {
		t.Fatalf("remote favorite = %d, %v", fav, err)
	}
	if err := srcDB.QueryRow(`SELECT position_sec FROM play_progress WHERE work_id = 10`).Scan(&pos); err != nil || pos != 456 {
		t.Fatalf("remote progress = %d, %v", pos, err)
	}
	rec = doRequest(dst.routes(), http.MethodGet, "/api/sync/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	st := decodeMap(t, rec)
	if st["configured"] != true || st["last_result"] != "ok" || st["last_images"] != float64(2) {
		t.Fatalf("status body: %s", rec.Body.String())
	}

	// Second sync with nothing changed on the primary: no image is refetched.
	rec = doRequest(dst.routes(), http.MethodPost, "/api/sync/run", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("second run = %d %s", rec.Code, rec.Body.String())
	}
	if out = decodeMap(t, rec); out["images_fetched"] != float64(0) {
		t.Fatalf("unchanged images must not be refetched: %s", rec.Body.String())
	}

	// Primary changes one poster and adds a new still: exactly those two
	// are fetched, the untouched still is left alone.
	if err := os.WriteFile(filepath.Join(src.dataDir, "images", "work_10", "poster.jpg"), []byte("poster-v2-longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src.dataDir, "images", "work_10", "still2.jpg"), []byte("still-two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO image (id, kind, work_id, path, created_at) VALUES (3, 'still', 10, 'images/work_10/still2.jpg', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	// Simulate a truncated local copy of the untouched still: same hash as
	// before but wrong size on disk → refetched.
	if err := os.WriteFile(filepath.Join(dst.dataDir, "images", "work_10", "still.jpg"), []byte("st"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec = doRequest(dst.routes(), http.MethodPost, "/api/sync/run", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("third run = %d %s", rec.Code, rec.Body.String())
	}
	if out = decodeMap(t, rec); out["images_fetched"] != float64(3) {
		t.Fatalf("changed + new + size-mismatch images must be fetched: %s", rec.Body.String())
	}
	for name, want := range map[string]string{"poster.jpg": "poster-v2-longer", "still.jpg": "still", "still2.jpg": "still-two"} {
		if b, err := os.ReadFile(filepath.Join(dst.dataDir, "images", "work_10", name)); err != nil || string(b) != want {
			t.Fatalf("image %s after third pull = %q, %v", name, b, err)
		}
	}
	// The previous manifest is what the next diff is based on.
	if prev := dst.readPrevSyncManifest(); len(prev.Images) != 3 {
		t.Fatalf("prev manifest images = %d, want 3", len(prev.Images))
	}
}

// TestSyncRunRefusesOldPrimaryManifest: a primary backend older than this
// build sends a manifest without the images list. Applying it would swap in
// a DB whose image files were never fetched, so the pull must fail cleanly
// and leave nothing behind for the next server start.
func TestSyncRunRefusesOldPrimaryManifest(t *testing.T) {
	// Primary: a server whose export is replaced by the old archive shape
	// (manifest without images, images/ inside the tar).
	src, srcDB := newTestServer(t)
	src.dataDir = t.TempDir()
	if _, err := srcDB.Exec(`INSERT INTO library (id, name, kind, source, root_cid, created_at) VALUES (1, 'J', 'jav', '115', 'cid-root', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO work (id, kind, jav_number, title, year, created_at, updated_at) VALUES (10, 'jav', 'ABC-777', 'w', 2020, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO media_file (library_id, work_id, size_bytes, relative_path, file_name, valid, created_at) VALUES (1, 10, 100, 'a/x.mp4', 'x.mp4', 1, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	oldTar := filepath.Join(src.dataDir, "old-export.tar")
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = writeTarBytes(tw, "manifest.json", []byte(`{"schema_version":6}`))
	_ = writeTarBytes(tw, "images/work_10/poster.jpg", []byte("old-shape"))
	_ = tw.Close()
	if err := os.WriteFile(oldTar, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	srcHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, oldTar)
	}))
	defer srcHTTP.Close()

	dst, _ := newTestServer(t)
	dst.dataDir = t.TempDir()
	rec := doRequest(dst.routes(), http.MethodPut, "/api/sync/config", `{"base_url":"`+srcHTTP.URL+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("config = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(dst.routes(), http.MethodPost, "/api/sync/run", `{}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("run against old primary = %d %s; want 502", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "主后端版本太旧") {
		t.Fatalf("error should name the old primary: %s", rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dst.dataDir, "tmp", syncIncomingName)); !os.IsNotExist(err) {
		t.Fatalf("refused pull must not leave an incoming archive: %v", err)
	}
	if _, err := os.Stat(dst.prevSyncManifestPath()); !os.IsNotExist(err) {
		t.Fatalf("refused pull must not write a prev manifest: %v", err)
	}
	rec = doRequest(dst.routes(), http.MethodGet, "/api/sync/status", "")
	st := decodeMap(t, rec)
	if st["last_result"] != "error" {
		t.Fatalf("status after refused pull: %s", rec.Body.String())
	}
}

// A sync whose pulled snapshot is semantically identical to the local DB must
// not request a local-server restart (or leave an incoming archive behind).
func TestSyncRunUnchangedSkipsRestart(t *testing.T) {
	setup := func(s *server, db *sql.DB, title string, extraLocal bool) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO library (id, name, kind, source, root_cid, created_at) VALUES (1, 'J', 'jav', '115', 'cid-root', '2026-01-01T00:00:00Z')`); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO work (id, kind, jav_number, title, year, created_at, updated_at) VALUES (10, 'jav', 'ABC-777', ?, 2020, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, title); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO media_file (library_id, work_id, size_bytes, relative_path, file_name, valid, created_at) VALUES (1, 10, 100, 'a/x.mp4', 'x.mp4', 1, '2026-01-01T00:00:00Z')`); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(s.dataDir, "images", "work_10"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(s.dataDir, "images", "work_10", "poster.jpg"), []byte("poster-v1"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO image (id, kind, work_id, path, thumb_path, created_at) VALUES (1, 'poster', 10, 'images/work_10/poster.jpg', 'images/thumbs/1.jpg', '2026-01-01T00:00:00Z')`); err != nil {
			t.Fatal(err)
		}
		if extraLocal {
			if _, err := db.Exec(`INSERT INTO setting (key, value, updated_at) VALUES ('115.cookie', 'UID=local', '2026-01-01T00:00:00Z')`); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`INSERT INTO job (type, status, created_at) VALUES ('scan', 'done', '2026-01-01T00:00:00Z')`); err != nil {
				t.Fatal(err)
			}
		}
	}
	src, srcDB := newTestServer(t)
	src.dataDir = t.TempDir()
	setup(src, srcDB, "w", false)
	srcHTTP := httptest.NewServer(src.routes())
	defer srcHTTP.Close()

	dst, dstDB := newTestServer(t)
	dst.dataDir = t.TempDir()
	setup(dst, dstDB, "w", true)
	rec := doRequest(dst.routes(), http.MethodPut, "/api/sync/config", `{"base_url":"`+srcHTTP.URL+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("config = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(dst.routes(), http.MethodPost, "/api/sync/run", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("run = %d %s", rec.Code, rec.Body.String())
	}
	out := decodeMap(t, rec)
	if out["restart_required"] != false || out["unchanged"] != true {
		t.Fatalf("unchanged sync response = %s", rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dst.dataDir, "tmp", syncIncomingName)); !os.IsNotExist(err) {
		t.Fatalf("unchanged sync must not leave incoming archive: %v", err)
	}

	// A real change on the primary must still request apply/restart.
	if _, err := srcDB.Exec(`UPDATE work SET title = 'w2' WHERE id = 10`); err != nil {
		t.Fatal(err)
	}
	rec = doRequest(dst.routes(), http.MethodPost, "/api/sync/run", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("second run = %d %s", rec.Code, rec.Body.String())
	}
	out = decodeMap(t, rec)
	if out["restart_required"] != true || out["unchanged"] != false {
		t.Fatalf("changed sync response = %s", rec.Body.String())
	}
	if st, err := os.Stat(filepath.Join(dst.dataDir, "tmp", syncIncomingName)); err != nil || st.Size() == 0 {
		t.Fatalf("changed sync must leave incoming archive: %v %v", st, err)
	}
}
