package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestImageThumbCachePolicyAndPlaybackIsolation(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	now := "2026-12-30T00:00:00Z"
	libID := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('L','movie','local',?,?)`, t.TempDir(), now)
	idA := mustInsert(t, db, `INSERT INTO media_file (library_id, file_kind, size_bytes, mtime_ns, relative_path, file_name, match_status, valid, created_at)
		VALUES (?, 'image', 100, 1000, 'a.png', 'a.png', 'ignored', 1, ?)`, libID, now)
	idB := mustInsert(t, db, `INSERT INTO media_file (library_id, file_kind, size_bytes, mtime_ns, relative_path, file_name, match_status, valid, created_at)
		VALUES (?, 'image', 200, 2000, 'b.png', 'b.png', 'ignored', 1, ?)`, libID, now)
	dir := imageThumbCacheDir(s.dataDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string, mod time.Time) string {
		full := filepath.Join(dir, name)
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(full, mod, mod); err != nil {
			t.Fatal(err)
		}
		return full
	}
	old := time.Now().Add(-72 * time.Hour)
	mid := time.Now().Add(-2 * time.Hour)
	newer := time.Now().Add(-1 * time.Hour)
	keepOld := write(imageThumbCacheName(idA, 100, 1000, 300), "A", old)     // 1 byte
	keepNew := write(imageThumbCacheName(idA, 100, 1000, 1280), "AA", newer) // 2 bytes
	stale := write(imageThumbCacheName(idA, 99, 1000, 300), "stale", old)    // old size
	orphan := write(imageThumbCacheName(9999, 100, 1000, 300), "orphan", old)
	tmp := write(imageThumbCacheName(idA, 100, 1000, 480)+".tmp.jpg", "tmp", old)
	junk := write("garbage.jpg", "junk", old)
	_ = idB

	// Playback cache cleanup must not touch the dedicated image-thumb dir.
	playbackOld := filepath.Join(s.dataDir, "cache", "hls", "old", "seg.ts")
	if err := os.MkdirAll(filepath.Dir(playbackOld), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(playbackOld, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(playbackOld, old, old); err != nil {
		t.Fatal(err)
	}
	cleanPlaybackCache(s.dataDir, 24*time.Hour)
	if _, err := os.Stat(playbackOld); !os.IsNotExist(err) {
		t.Fatal("playback cache entry older than 24h should be removed")
	}
	if _, err := os.Stat(keepOld); err != nil {
		t.Fatalf("image thumb removed by playback cache cleanup: %v", err)
	}

	// Stale/orphan/tmp/junk entries are removed; valid entries stay.
	s.cleanImageThumbCache(s.dataDir, 1<<20)
	for _, gone := range []string{stale, orphan, tmp, junk} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("stale cache file kept: %s", gone)
		}
	}
	for _, kept := range []string{keepOld, keepNew} {
		if _, err := os.Stat(kept); err != nil {
			t.Fatalf("valid cache file removed: %s: %v", kept, err)
		}
	}

	// Size cap trims the oldest valid thumbnail first, keeping the 2-byte one when cap=2.
	_ = mid
	s.cleanImageThumbCache(s.dataDir, 2)
	if _, err := os.Stat(keepOld); !os.IsNotExist(err) {
		t.Fatal("oldest image thumb should be trimmed by cap")
	}
	if _, err := os.Stat(keepNew); err != nil {
		t.Fatalf("newer image thumb should stay under cap: %v", err)
	}
}
