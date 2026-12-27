package main

import (
	"archive/tar"
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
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

	// image dir is copied as-is (only when present)
	imgDir := filepath.Join(s.dataDir, "images", "work_10")
	if err := os.MkdirAll(imgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(imgDir, "poster.jpg"), []byte("jpg-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := doRequest(s.routes(), http.MethodGet, "/api/sync/export", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("export = %d %s", rec.Code, rec.Body.String())
	}
	entries := readTarEntries(t, rec.Body.Bytes())
	if _, ok := entries["manifest.json"]; !ok {
		t.Fatalf("missing manifest.json; entries: %v", keysOf(entries))
	}
	if string(entries["images/work_10/poster.jpg"]) != "jpg-bytes" {
		t.Fatalf("image not exported; entries: %v", keysOf(entries))
	}
	dbBytes, ok := entries["vela.db"]
	if !ok || len(dbBytes) == 0 {
		t.Fatalf("missing vela.db; entries: %v", keysOf(entries))
	}
	var man syncManifest
	if err := json.Unmarshal(entries["manifest.json"], &man); err != nil {
		t.Fatalf("manifest: %v", err)
	}
	if man.SchemaVersion == 0 {
		t.Fatalf("manifest schema_version missing: %+v", man)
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
	if n := count(`SELECT count(*) FROM setting`); n != 0 {
		t.Fatalf("setting not stripped from snapshot")
	}
	if n := count(`SELECT count(*) FROM job`); n != 0 {
		t.Fatalf("job not stripped from snapshot")
	}
}

func keysOf(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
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

	// Build the archive: manifest + vela.db + images/new.jpg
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
	if err := writeTarBytes(tw, "images/new.jpg", []byte("new-image")); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := af.Close(); err != nil {
		t.Fatal(err)
	}
	_ = srcSrv

	// Target data dir: an old DB with a cookie + an old image.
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
	if err := os.MkdirAll(filepath.Join(dataDir, "images"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "images", "old.jpg"), []byte("old-image"), 0o644); err != nil {
		t.Fatal(err)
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
	if _, err := os.Stat(filepath.Join(dataDir, "images", "new.jpg")); err != nil {
		t.Fatalf("new image missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "images", "old.jpg")); !os.IsNotExist(err) {
		t.Fatalf("old image should be gone, err=%v", err)
	}
	backups, err := filepath.Glob(filepath.Join(dataDir, "backups", "db-pre-sync-*", "vela.db"))
	if err != nil || len(backups) != 1 {
		t.Fatalf("pre-sync backup missing: %v %v", backups, err)
	}
}
