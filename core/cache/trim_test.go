package cache

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeFile(t *testing.T, path string, size int, mtime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func TestTrimMaxBytesDeletesOldestFirst(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	old := filepath.Join(root, "old.bin")
	mid := filepath.Join(root, "sub", "mid.bin")
	neu := filepath.Join(root, "sub", "new.bin")
	writeFile(t, old, 100, now.Add(-3*time.Hour))
	writeFile(t, mid, 100, now.Add(-2*time.Hour))
	writeFile(t, neu, 100, now.Add(-1*time.Hour))

	// cap 150 bytes -> must remove old.bin (300 -> 200 still > 150) then mid.bin.
	res := TrimMaxBytes(root, 150)
	if res.TotalBytes != 300 || res.RemovedFiles != 2 || res.FreedBytes != 200 {
		t.Fatalf("trim result = %+v", res)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("oldest file was not removed")
	}
	if _, err := os.Stat(mid); !os.IsNotExist(err) {
		t.Fatalf("middle file was not removed")
	}
	if _, err := os.Stat(neu); err != nil {
		t.Fatalf("newest file should stay: %v", err)
	}
	// Under the cap again: nothing to do.
	if r2 := TrimMaxBytes(root, 150); r2.RemovedFiles != 0 {
		t.Fatalf("second trim removed %d files", r2.RemovedFiles)
	}
	// Missing root / zero cap are no-ops.
	if r3 := TrimMaxBytes(filepath.Join(root, "nope"), 10); r3.RemovedFiles != 0 {
		t.Fatalf("missing root trim = %+v", r3)
	}
	if r4 := TrimMaxBytes(root, 0); r4.RemovedFiles != 0 {
		t.Fatalf("zero cap trim = %+v", r4)
	}
}

func TestCleanOlderThan(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	stale := filepath.Join(root, "stale.bin")
	fresh := filepath.Join(root, "fresh.bin")
	writeFile(t, stale, 10, now.Add(-48*time.Hour))
	writeFile(t, fresh, 10, now.Add(-time.Hour))
	if n := CleanOlderThan(root, 24*time.Hour); n != 1 {
		t.Fatalf("CleanOlderThan removed %d, want 1", n)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatal("stale file still present")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatalf("fresh file removed: %v", err)
	}
	if n := CleanOlderThan(filepath.Join(root, "nope"), time.Hour); n != 0 {
		t.Fatalf("missing root clean = %d", n)
	}
}

func TestStatsAndRemoveAll(t *testing.T) {
	root := t.TempDir()
	if f, b := Stats(root); f != 0 || b != 0 {
		t.Fatalf("empty root: files=%d bytes=%d", f, b)
	}
	if _, b := Stats(filepath.Join(root, "missing")); b != 0 {
		t.Fatal("missing root must report zeros")
	}
	mk := func(rel string, n int) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mk("hls/a/seg1.ts", 100)
	mk("hls/a/seg2.ts", 200)
	mk("remux/f1.mp4", 300)
	f, b := Stats(root)
	if f != 3 || b != 600 {
		t.Fatalf("stats: files=%d bytes=%d, want 3/600", f, b)
	}
	removed, skipped := RemoveAll(root)
	if removed != 3 || skipped != 0 {
		t.Fatalf("removed=%d skipped=%d", removed, skipped)
	}
	if f, b := Stats(root); f != 0 || b != 0 {
		t.Fatalf("after remove: files=%d bytes=%d", f, b)
	}
	// Empty subdirs gone, root kept.
	if _, err := os.Stat(filepath.Join(root, "hls")); !os.IsNotExist(err) {
		t.Fatal("empty subdir not removed")
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatal("root must be kept")
	}
	// Idempotent.
	if r, s := RemoveAll(root); r != 0 || s != 0 {
		t.Fatalf("second remove: removed=%d skipped=%d", r, s)
	}
}
