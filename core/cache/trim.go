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
