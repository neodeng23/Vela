package main

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSyncExportChunkDelta checks the stateless chunk protocol directly:
// a first export contains every chunk; sending the client's known hashes
// returns no db chunks; after a DB change only changed chunks are sent and
// the client can rebuild the exact new snapshot from its baseline + delta.
func TestSyncExportChunkDelta(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec: %v", err)
		}
	}
	exec(`INSERT INTO library (id, name, kind, source, root_cid, created_at) VALUES (1, 'J', 'jav', '115', 'cid-root', '2026-01-01T00:00:00Z')`)
	exec(`INSERT INTO work (id, kind, title, created_at, updated_at) VALUES (10, 'jav', 'before-title', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)
	exec(`INSERT INTO media_file (library_id, work_id, size_bytes, relative_path, file_name, valid, created_at) VALUES (1, 10, 100, 'a/x.mp4', 'x.mp4', 1, '2026-01-01T00:00:00Z')`)

	rec := doRequest(s.routes(), http.MethodPost, "/api/sync/export", `{"chunks":[]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("full export = %d %s", rec.Code, rec.Body.String())
	}
	fullBody := append([]byte(nil), rec.Body.Bytes()...)
	fullEntries := readTarEntries(t, fullBody)
	var man1 syncManifest
	if err := json.Unmarshal(fullEntries["manifest.json"], &man1); err != nil {
		t.Fatal(err)
	}
	if len(man1.DBChunks) < 2 || man1.DBSHA256 == "" || man1.DBSize <= 0 {
		t.Fatalf("manifest db chunk metadata invalid: %+v", man1)
	}
	if n := countChunkEntries(fullEntries); n == 0 {
		t.Fatal("first export must include db chunks")
	}
	fullDB, _ := syncArchiveSnapshot(t, fullBody, "")
	baseline := filepath.Join(t.TempDir(), "baseline.db")
	if err := os.WriteFile(baseline, fullDB, 0o644); err != nil {
		t.Fatal(err)
	}

	// Same DB, client has every chunk from the baseline: no chunk payload.
	hashes := make([]string, len(man1.DBChunks))
	for i, c := range man1.DBChunks {
		hashes[i] = c.Hash
	}
	body, _ := json.Marshal(syncExportRequest{Chunks: hashes})
	rec = doRequest(s.routes(), http.MethodPost, "/api/sync/export", string(body))
	if rec.Code != http.StatusOK {
		t.Fatalf("no-change export = %d %s", rec.Code, rec.Body.String())
	}
	noChangeBody := append([]byte(nil), rec.Body.Bytes()...)
	noChangeEntries := readTarEntries(t, noChangeBody)
	if n := countChunkEntries(noChangeEntries); n != 0 {
		t.Fatalf("unchanged snapshot sent %d chunk entries, want 0", n)
	}
	var man2 syncManifest
	if err := json.Unmarshal(noChangeEntries["manifest.json"], &man2); err != nil {
		t.Fatal(err)
	}
	if man2.DBSHA256 != man1.DBSHA256 || len(man2.DBChunks) != len(man1.DBChunks) {
		t.Fatalf("unchanged snapshot changed manifest: %+v vs %+v", man2, man1)
	}
	rebuiltSame, _ := syncArchiveSnapshot(t, noChangeBody, baseline)
	if !bytes.Equal(rebuiltSame, fullDB) {
		t.Fatal("rebuilt unchanged snapshot differs from baseline")
	}

	// Change one work row: only the affected chunk(s) are sent, and the
	// rebuilt database contains the new value.
	exec(`UPDATE work SET title = 'after-title', updated_at = '2026-01-02T00:00:00Z' WHERE id = 10`)
	rec = doRequest(s.routes(), http.MethodPost, "/api/sync/export", string(body))
	if rec.Code != http.StatusOK {
		t.Fatalf("delta export = %d %s", rec.Code, rec.Body.String())
	}
	deltaBody := append([]byte(nil), rec.Body.Bytes()...)
	deltaEntries := readTarEntries(t, deltaBody)
	var man3 syncManifest
	if err := json.Unmarshal(deltaEntries["manifest.json"], &man3); err != nil {
		t.Fatal(err)
	}
	sent := countChunkEntries(deltaEntries)
	if sent == 0 || sent >= len(man3.DBChunks) {
		t.Fatalf("delta sent %d chunks of %d; want 0 < sent < total", sent, len(man3.DBChunks))
	}
	if man3.DBSHA256 == man1.DBSHA256 {
		t.Fatal("changed snapshot kept the old hash")
	}
	rebuilt, _ := syncArchiveSnapshot(t, deltaBody, baseline)
	outPath := filepath.Join(t.TempDir(), "rebuilt.db")
	if err := os.WriteFile(outPath, rebuilt, 0o644); err != nil {
		t.Fatal(err)
	}
	rdb, err := sql.Open("sqlite", "file:"+outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rdb.Close()
	var title string
	if err := rdb.QueryRow(`SELECT title FROM work WHERE id = 10`).Scan(&title); err != nil || title != "after-title" {
		t.Fatalf("rebuilt title = %q, %v", title, err)
	}
}

func countChunkEntries(entries map[string][]byte) int {
	n := 0
	for name := range entries {
		if strings.HasPrefix(name, syncDBChunkPrefix) {
			n++
		}
	}
	return n
}

// TestScanSyncChunksShiftStable verifies content-defined boundaries resync
// after an insertion near the start: most bytes of the shifted input reuse
// chunks from the original.
func TestScanSyncChunksShiftStable(t *testing.T) {
	data := make([]byte, 300*1024)
	x := uint64(0x12345678)
	for i := range data {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		data[i] = byte(x >> 24)
	}
	chunkHashes := func(b []byte) (map[string]int, int) {
		sizes := map[string]int{}
		total := 0
		if err := scanSyncChunks(bytes.NewReader(b), func(_ int64, d []byte, h string) error {
			sizes[h] = len(d)
			total++
			return nil
		}); err != nil {
			t.Fatalf("scanSyncChunks: %v", err)
		}
		return sizes, total
	}
	orig, origCount := chunkHashes(data)
	shifted := make([]byte, 0, len(data)+7)
	shifted = append(shifted, data[:12345]...)
	shifted = append(shifted, []byte("INSERT7")...)
	shifted = append(shifted, data[12345:]...)
	shiftSizes, shiftedCount := chunkHashes(shifted)
	reused := 0
	for h, n := range shiftSizes {
		if _, ok := orig[h]; ok {
			reused += n
		}
	}
	if reused*10 < len(shifted)*8 {
		t.Fatalf("shifted input reused only %d/%d bytes (orig chunks %d, shifted %d); want >=80%%",
			reused, len(shifted), origCount, shiftedCount)
	}
}

func writeFakeSyncArchive(t *testing.T, man syncManifest, chunks map[string][]byte) string {
	t.Helper()
	tmp := filepath.Join(t.TempDir(), "fake.tar")
	f, err := os.Create(tmp)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(f)
	manJSON, _ := json.Marshal(man)
	if err := writeTarBytes(tw, "manifest.json", manJSON); err != nil {
		t.Fatal(err)
	}
	for h, b := range chunks {
		if err := writeTarBytes(tw, syncDBChunkPrefix+h, b); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return tmp
}

// TestSyncRunIncrementalChunksAndFallback exercises the pull side end to end:
// first pull downloads all chunks, subsequent pulls reuse the applied baseline
// and only fetch changed chunks, and a missing baseline falls back to a full
// transfer. The incoming tar always carries a complete vela.db.
func TestSyncRunIncrementalChunksAndFallback(t *testing.T) {
	src, srcDB := newTestServer(t)
	src.dataDir = t.TempDir()
	if _, err := srcDB.Exec(`INSERT INTO library (id, name, kind, source, root_cid, created_at) VALUES (1, 'J', 'jav', '115', 'cid-root', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO work (id, kind, title, created_at, updated_at) VALUES (10, 'jav', 'first-title', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO media_file (library_id, work_id, size_bytes, relative_path, file_name, valid, created_at) VALUES (1, 10, 100, 'a/x.mp4', 'x.mp4', 1, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	// A few rows so the snapshot spans multiple chunks.
	for i := 0; i < 40; i++ {
		if _, err := srcDB.Exec(`INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav', ?, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, strings.Repeat("x", 2000)+string(rune('a'+i%26))); err != nil {
			t.Fatal(err)
		}
	}
	srcHTTP := httptest.NewServer(src.routes())
	defer srcHTTP.Close()

	dst, _ := newTestServer(t)
	dst.dataDir = t.TempDir()
	rec := doRequest(dst.routes(), http.MethodPut, "/api/sync/config", `{"base_url":"`+srcHTTP.URL+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("config = %d %s", rec.Code, rec.Body.String())
	}
	run := func() map[string]any {
		t.Helper()
		r := doRequest(dst.routes(), http.MethodPost, "/api/sync/run", `{}`)
		if r.Code != http.StatusOK {
			t.Fatalf("sync run = %d %s", r.Code, r.Body.String())
		}
		return decodeMap(t, r)
	}
	out := run()
	total := int(out["db_chunks_total"].(float64))
	if total < 2 {
		t.Fatalf("test DB produced only %d chunks", total)
	}
	if int(out["db_chunks_fetched"].(float64)) != total || int(out["db_chunks_reused"].(float64)) != 0 {
		t.Fatalf("first run should fetch all chunks: %s", mustJSON(out))
	}
	firstBytes := int64(out["bytes"].(float64))

	// Simulate the next-start apply: the incoming tar holds vela.db; copy it
	// to the baseline path the way importSyncArchive does after swapping.
	incoming := filepath.Join(dst.dataDir, "tmp", syncIncomingName)
	tarBytes, err := os.ReadFile(incoming)
	if err != nil {
		t.Fatal(err)
	}
	entries := readTarEntries(t, tarBytes)
	dbBytes, ok := entries["vela.db"]
	if !ok || len(dbBytes) == 0 {
		t.Fatal("incoming archive must contain a complete vela.db")
	}
	baseline := filepath.Join(dst.dataDir, syncBaselineName)
	if err := os.WriteFile(baseline, dbBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Unchanged primary: manifest only, zero chunks downloaded.
	out = run()
	if int(out["db_chunks_fetched"].(float64)) != 0 || int(out["db_chunks_reused"].(float64)) != total {
		t.Fatalf("unchanged run should reuse all chunks: %s", mustJSON(out))
	}
	if int64(out["bytes"].(float64)) >= firstBytes/2 {
		t.Fatalf("unchanged run bytes = %v, want <%d (manifest only)", out["bytes"], firstBytes/2)
	}

	// Change one work: only its changed chunk(s) are downloaded, and the
	// incoming archive now contains the updated snapshot.
	if _, err := srcDB.Exec(`UPDATE work SET title = 'second-title', updated_at = '2026-01-02T00:00:00Z' WHERE id = 10`); err != nil {
		t.Fatal(err)
	}
	out = run()
	fetched := int(out["db_chunks_fetched"].(float64))
	reused := int(out["db_chunks_reused"].(float64))
	if fetched == 0 || fetched >= total || reused+fetched != total {
		t.Fatalf("delta run chunks: fetched=%d reused=%d total=%d", fetched, reused, total)
	}
	tarBytes, err = os.ReadFile(incoming)
	if err != nil {
		t.Fatal(err)
	}
	entries = readTarEntries(t, tarBytes)
	dbBytes = entries["vela.db"]
	if len(dbBytes) == 0 {
		t.Fatal("incoming archive after delta missing vela.db")
	}
	checkPath := filepath.Join(t.TempDir(), "check.db")
	if err := os.WriteFile(checkPath, dbBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	cdb, err := sql.Open("sqlite", "file:"+checkPath)
	if err != nil {
		t.Fatal(err)
	}
	var title string
	if err := cdb.QueryRow(`SELECT title FROM work WHERE id = 10`).Scan(&title); err != nil || title != "second-title" {
		cdb.Close()
		t.Fatalf("incoming snapshot title = %q, %v; want second-title", title, err)
	}
	cdb.Close()

	// Missing baseline: automatic full transfer, still succeeds.
	if err := os.Remove(baseline); err != nil {
		t.Fatal(err)
	}
	out = run()
	if int(out["db_chunks_fetched"].(float64)) != total || int(out["db_chunks_reused"].(float64)) != 0 {
		t.Fatalf("run without baseline should fetch all chunks: %s", mustJSON(out))
	}
}

// TestSyncRunRefusesOldPrimaryWithoutDBChunks: a primary manifest that has
// the images list but no database chunk list is an old build; the pull must
// refuse cleanly without leaving an incoming archive.
func TestSyncRunRefusesOldPrimaryWithoutDBChunks(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "old.tar")
	f, err := os.Create(tmp)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(f)
	_ = writeTarBytes(tw, "manifest.json", []byte(`{"schema_version":6,"images":[]}`))
	_ = tw.Close()
	_ = f.Close()
	srcHTTP := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, tmp)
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
		t.Fatalf("run against old primary = %d %s; want 502", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "数据库分块") {
		t.Fatalf("error should mention missing database chunks: %s", rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dst.dataDir, "tmp", syncIncomingName)); !os.IsNotExist(err) {
		t.Fatalf("refused pull left incoming archive: %v", err)
	}
}

// TestReconstructSyncDBRejectsBadChunks covers corrupt and missing chunk
// payloads in the downloaded archive.
func TestReconstructSyncDBRejectsBadChunks(t *testing.T) {
	db := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	ch := syncChunkHash(db)
	full := sha256.Sum256(db)
	man := syncManifest{
		DBChunks: []syncDBChunk{{Hash: ch, Len: len(db)}}, DBSize: int64(len(db)),
		DBSHA256: hex.EncodeToString(full[:]), Images: []syncImageEntry{},
	}
	// Corrupt payload under the right hash name.
	badTar := writeFakeSyncArchive(t, man, map[string][]byte{ch: []byte("corrupted")})
	out := filepath.Join(t.TempDir(), "out.db")
	if _, err := reconstructSyncDB(badTar, out, "", man); err == nil || !strings.Contains(err.Error(), "校验失败") {
		t.Fatalf("corrupt chunk error = %v; want 校验失败", err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatalf("failed reconstruct left output file: %v", err)
	}
	// Missing payload.
	emptyTar := writeFakeSyncArchive(t, man, nil)
	if _, err := reconstructSyncDB(emptyTar, out, "", man); err == nil || !strings.Contains(err.Error(), "缺失") {
		t.Fatalf("missing chunk error = %v; want 缺失", err)
	}
	// Wrong final hash after valid chunks.
	badHashMan := man
	badHashMan.DBSHA256 = strings.Repeat("0", 64)
	goodTar := writeFakeSyncArchive(t, badHashMan, map[string][]byte{ch: db})
	if _, err := reconstructSyncDB(goodTar, out, "", badHashMan); err == nil || !strings.Contains(err.Error(), "校验失败") {
		t.Fatalf("bad final hash error = %v; want 校验失败", err)
	}
}
