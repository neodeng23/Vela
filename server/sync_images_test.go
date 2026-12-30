package main

import (
	"archive/tar"
	"bytes"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// readManifestFromTar parses manifest.json out of an export archive body.
func readManifestFromTar(t *testing.T, data []byte) syncManifest {
	t.Helper()
	entries := readTarEntries(t, data)
	var man syncManifest
	if err := json.Unmarshal(entries["manifest.json"], &man); err != nil {
		t.Fatalf("manifest: %v", err)
	}
	return man
}

// jpegFixture writes a tiny solid-color JPEG via ffmpeg (skips the test
// when ffmpeg is unavailable) so derivative generation can run for real.
func jpegFixture(t *testing.T, dst, color string) {
	t.Helper()
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not available")
	}
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "color=c="+color+":s=320x180:d=1:r=1", "-frames:v", "1", dst)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg fixture failed: %v: %s", err, out)
	}
}

// TestSyncRunDropsStaleDerivativesAndVerifiesBytes covers three pull-side
// guarantees:
//  1. a re-scraped poster keeps its path, so the derivative of the old bytes
//     must not be served for the new original — neither while the old DB
//     (whose thumb_path still points at it) is running, nor after the swap;
//     this is enforced by derivativeFresh (mtime), not by deleting files, so
//     a failed pull leaves the running DB untouched;
//  2. a re-scrape within the same second with the same size must still
//     change the manifest hash (nanosecond mtime in the hash cache);
//  3. a response whose bytes do not match the manifest must never land.
func TestSyncRunDropsStaleDerivativesAndVerifiesBytes(t *testing.T) {
	src, srcDB := newTestServer(t)
	src.dataDir = t.TempDir()
	if _, err := srcDB.Exec(`INSERT INTO library (id, name, kind, source, root_cid, created_at) VALUES (1, 'J', 'jav', '115', 'cid-root', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO work (id, kind, jav_number, title, year, created_at, updated_at) VALUES (10, 'jav', 'ABC-778', 'w', 2020, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO media_file (library_id, work_id, size_bytes, relative_path, file_name, valid, created_at) VALUES (1, 10, 100, 'a/x.mp4', 'x.mp4', 1, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO image (id, kind, work_id, path, created_at) VALUES (1, 'poster', 10, 'images/work_10/poster.jpg', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	posterPath := filepath.Join(src.dataDir, "images", "work_10", "poster.jpg")
	if err := os.MkdirAll(filepath.Dir(posterPath), 0o755); err != nil {
		t.Fatal(err)
	}
	jpegFixture(t, posterPath, "red")
	v1, err := os.ReadFile(posterPath)
	if err != nil {
		t.Fatal(err)
	}
	srcHTTP := httptest.NewServer(src.routes())
	defer srcHTTP.Close()

	dst, dstDB := newTestServer(t)
	dst.dataDir = t.TempDir()
	// Target already knows the same image row (same path, same id), has
	// the OLD original on disk and a derivative made from it, and the
	// running DB points at that derivative — exactly the state a real
	// pre-restart target is in.
	if _, err := dstDB.Exec(`INSERT INTO work (id, kind, jav_number, title, year, created_at, updated_at) VALUES (10, 'jav', 'ABC-778', 'w', 2020, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := dstDB.Exec(`INSERT INTO image (id, kind, work_id, path, created_at) VALUES (1, 'poster', 10, 'images/work_10/poster.jpg', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	dstPoster := filepath.Join(dst.dataDir, "images", "work_10", "poster.jpg")
	if err := os.MkdirAll(filepath.Dir(dstPoster), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dstPoster, v1, 0o644); err != nil {
		t.Fatal(err)
	}
	staleThumb := filepath.Join(dst.dataDir, "images", "thumbs", "1.jpg")
	if err := os.MkdirAll(filepath.Dir(staleThumb), 0o755); err != nil {
		t.Fatal(err)
	}
	jpegFixture(t, staleThumb, "blue") // not derived from v1 on purpose: must never be served
	staleBytes, err := os.ReadFile(staleThumb)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dstDB.Exec(`UPDATE image SET thumb_path = 'images/thumbs/1.jpg' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	// Derivative older than the original it claims to be made from.
	old := time.Now().Add(-time.Hour)
	_ = os.Chtimes(staleThumb, old, old)

	servedThumb := func(stage string) []byte {
		t.Helper()
		rec := doRequest(dst.routes(), http.MethodGet, "/image/1?w=300", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: GET /image/1?w=300 = %d %s", stage, rec.Code, rec.Body.String())
		}
		return rec.Body.Bytes()
	}

	rec := doRequest(dst.routes(), http.MethodPut, "/api/sync/config", `{"base_url":"`+srcHTTP.URL+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("config = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(dst.routes(), http.MethodPost, "/api/sync/run", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("first run = %d %s", rec.Code, rec.Body.String())
	}
	// Running DB still points at the stale file, but the original is newer →
	// the stale derivative must not be served.
	if got := servedThumb("after overwrite, before restart"); bytes.Equal(got, staleBytes) {
		t.Fatalf("stale thumbs/1.jpg was served for the new original")
	}

	// Primary re-scrapes with the SAME size and a whole-second mtime: the
	// manifest hash must still change.
	jpegFixture(t, posterPath, "green")
	v2, err := os.ReadFile(posterPath)
	if err != nil {
		t.Fatal(err)
	}
	whole := time.Unix(1_700_000_000, 0)
	if err := os.Chtimes(posterPath, whole, whole); err != nil {
		t.Fatal(err)
	}
	rec = doRequest(src.routes(), http.MethodPost, "/api/sync/export", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("export = %d", rec.Code)
	}
	man := readManifestFromTar(t, rec.Body.Bytes())
	if len(man.Images) != 1 || man.Images[0].SHA1 != sha1HexBytes(v2) {
		t.Fatalf("manifest after same-size rewrite = %+v", man.Images)
	}
	if c := src.readSyncHashCache().Files["images/work_10/poster.jpg"]; c.ModTime != whole.UnixNano() {
		t.Fatalf("hash cache must key mtime in nanoseconds: %+v", c)
	}

	rec = doRequest(dst.routes(), http.MethodPost, "/api/sync/run", `{}`)
	if rec.Code != http.StatusOK || decodeMap(t, rec)["images_fetched"] != float64(1) {
		t.Fatalf("same-size rewrite must be refetched: %d %s", rec.Code, rec.Body.String())
	}
	if b, err := os.ReadFile(dstPoster); err != nil || !bytes.Equal(b, v2) {
		t.Fatalf("poster after refetch mismatch: %v", err)
	}
	if got := servedThumb("after refetch, before restart"); bytes.Equal(got, staleBytes) {
		t.Fatalf("stale thumbs/1.jpg was served after the refetch")
	}

	// Tampered primary: between export (manifest built from v2) and the
	// image request the bytes change → the pull must fail and keep the
	// previous good original. The image is re-requested because the local
	// copy is truncated first (same hash as prev, wrong size on disk).
	if err := os.WriteFile(dstPoster, v2[:len(v2)/2], 0o644); err != nil {
		t.Fatal(err)
	}
	tamperedBytes := filepath.Join(t.TempDir(), "tampered.jpg")
	jpegFixture(t, tamperedBytes, "white")
	tamper := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/sync/images" {
			_ = copyFile(tamperedBytes, posterPath)
		}
		src.routes().ServeHTTP(w, r)
	}))
	defer tamper.Close()
	rec = doRequest(dst.routes(), http.MethodPut, "/api/sync/config", `{"base_url":"`+tamper.URL+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("reconfig = %d", rec.Code)
	}
	rec = doRequest(dst.routes(), http.MethodPost, "/api/sync/run", `{}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("tampered image must fail the pull: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "校验失败") {
		t.Fatalf("error should name the verification failure: %s", rec.Body.String())
	}
	if b, err := os.ReadFile(dstPoster); err != nil || !bytes.Equal(b, v2[:len(v2)/2]) {
		t.Fatalf("tampered bytes must never land: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst.dataDir, "images", "work_10", "poster.jpg.part")); !os.IsNotExist(err) {
		t.Fatalf(".part must be removed on verification failure: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst.dataDir, "tmp", syncIncomingName)); !os.IsNotExist(err) {
		t.Fatalf("failed pull must not leave an incoming archive: %v", err)
	}
	// A failed pull must not have touched the running DB's derivative state.
	var tp string
	if err := dstDB.QueryRow(`SELECT COALESCE(thumb_path, '') FROM image WHERE id = 1`).Scan(&tp); err != nil || tp != "images/thumbs/1.jpg" {
		t.Fatalf("failed pull must leave thumb_path untouched: %q %v", tp, err)
	}
	if _, err := os.Stat(staleThumb); err != nil {
		t.Fatalf("failed pull must leave derivative files untouched: %v", err)
	}
}

func sha1HexBytes(b []byte) string {
	sum := sha1.Sum(b)
	return hex.EncodeToString(sum[:])
}

// TestSyncRunRejectsCorruptSnapshotArchive: the DB inside the archive is
// validated during the pull, before any image is written; a corrupt one
// must fail cleanly and leave nothing for the next server start.
func TestSyncRunRejectsCorruptSnapshotArchive(t *testing.T) {
	badTar := filepath.Join(t.TempDir(), "bad.tar")
	badDB := []byte("this is not sqlite")
	sum := sha256.Sum256(badDB)
	manJSON, _ := json.Marshal(syncManifest{
		SchemaVersion: 6,
		Images:        []syncImageEntry{{Path: "images/work_1/poster.jpg", Size: 9, SHA1: sha1Hex("poster-v1")}},
		DBSize:        int64(len(badDB)),
		DBSHA256:      hex.EncodeToString(sum[:]),
		DBChunks:      []syncDBChunk{{Hash: syncChunkHash(badDB), Len: len(badDB)}},
	})
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = writeTarBytes(tw, "manifest.json", manJSON)
	_ = writeTarBytes(tw, syncDBChunkPrefix+syncChunkHash(badDB), badDB)
	_ = tw.Close()
	if err := os.WriteFile(badTar, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	srcHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, badTar)
	}))
	defer srcHTTP.Close()

	dst, _ := newTestServer(t)
	dst.dataDir = t.TempDir()
	rec := doRequest(dst.routes(), http.MethodPut, "/api/sync/config", `{"base_url":"`+srcHTTP.URL+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("config = %d", rec.Code)
	}
	rec = doRequest(dst.routes(), http.MethodPost, "/api/sync/run", `{}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("corrupt archive must fail the pull: %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dst.dataDir, "tmp", syncIncomingName)); !os.IsNotExist(err) {
		t.Fatalf("refused pull must not leave an incoming archive: %v", err)
	}
	if _, err := os.Stat(dst.prevSyncManifestPath()); !os.IsNotExist(err) {
		t.Fatalf("refused pull must not write a prev manifest: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst.dataDir, "images")); !os.IsNotExist(err) {
		t.Fatalf("no image must be written before the snapshot is validated: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst.dataDir, "tmp", syncStageDirName)); !os.IsNotExist(err) {
		t.Fatalf("validation must not leave a stage dir behind: %v", err)
	}
}
