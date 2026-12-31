package cache

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// This file is the single place that knows how derived media caches
// (<dataDir>/cache: HLS segments, remux outputs, subtitle chunks, thumbnails)
// are evicted. Callers pass the cache root; nothing else re-implements the
// walk/sort/delete rules.

// CleanOlderThan deletes every file under root whose mtime is older than
// maxAge and returns how many files were removed. Missing root is not an
// error (nothing to clean).
func CleanOlderThan(root string, maxAge time.Duration) int {
	if root == "" || maxAge <= 0 {
		return 0
	}
	cutoff := time.Now().Add(-maxAge)
	removed := 0
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, ierr := d.Info()
		if ierr == nil && info.ModTime().Before(cutoff) {
			if os.Remove(path) == nil {
				removed++
			}
		}
		return nil
	})
	return removed
}

// TrimResult reports one TrimMaxBytes pass.
type TrimResult struct {
	TotalBytes   int64 // bytes under root before trimming
	RemovedFiles int
	FreedBytes   int64
}

// TrimMaxBytes enforces the cache size cap: it deletes the oldest files under
// root (by mtime) until the total is at or below maxBytes. Missing root or a
// non-positive cap is a no-op.
func TrimMaxBytes(root string, maxBytes int64) TrimResult {
	var res TrimResult
	if root == "" || maxBytes <= 0 {
		return res
	}
	type entry struct {
		path string
		size int64
		mod  time.Time
	}
	var files []entry
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		res.TotalBytes += info.Size()
		files = append(files, entry{p, info.Size(), info.ModTime()})
		return nil
	})
	if res.TotalBytes <= maxBytes {
		return res
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	total := res.TotalBytes
	for _, f := range files {
		if total <= maxBytes {
			break
		}
		if err := os.Remove(f.path); err == nil {
			total -= f.size
			res.RemovedFiles++
			res.FreedBytes += f.size
		}
	}
	return res
}

// Stats reports how many regular files live under root and their total
// size. A missing root reports zeros (nothing cached yet).
func Stats(root string) (files int, bytes int64) {
	if root == "" {
		return 0, 0
	}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		files++
		bytes += info.Size()
		return nil
	})
	return files, bytes
}

// RemoveAll deletes every regular file under root and returns how many were
// removed plus how many could not be (a file being written on Windows
// stays locked and is skipped, not an error). Empty subdirectories are
// removed too; root itself is kept.
func RemoveAll(root string) (removed, skipped int) {
	if root == "" {
		return 0, 0
	}
	type dirEntry struct {
		path string
	}
	var dirs []dirEntry
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root {
				dirs = append(dirs, dirEntry{p})
			}
			return nil
		}
		if os.Remove(p) == nil {
			removed++
		} else {
			skipped++
		}
		return nil
	})
	// Deepest first so parents become empty by the time we reach them.
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i].path) > len(dirs[j].path) })
	for _, d := range dirs {
		_ = os.Remove(d.path) // fails on a non-empty dir (locked file): fine
	}
	return removed, skipped
}
