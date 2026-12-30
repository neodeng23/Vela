package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	imageThumbDirName = "image-thumbs"
	// Image thumbnails live outside dataDir/cache so playback cache cleanup
	// (24h expiry / 20GB cap) neither deletes them nor counts them.
	imageThumbCacheMaxBytes int64 = 1 << 30 // 1 GiB
	imageThumbConcurrency         = 4       // global ffmpeg/115 fetch cap
)

func imageThumbCacheDir(dataDir string) string {
	return filepath.Join(dataDir, imageThumbDirName)
}

func imageThumbCacheName(fileID, sizeBytes, mtimeNs int64, width int) string {
	return fmt.Sprintf("f%d_%d_%d_%d.jpg", fileID, sizeBytes, mtimeNs, width)
}

// cleanImageThumbCache removes cache entries that do not correspond to a
// currently valid image media_file (stale size/mtime after replacement,
// deleted files, orphan ids, temp files) and then trims the oldest entries
// until the dedicated cache directory is within maxBytes.
func (s *server) cleanImageThumbCache(dataDir string, maxBytes int64) {
	if dataDir == "" || s.db == nil {
		return
	}
	dir := imageThumbCacheDir(dataDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type fileKey struct{ id, size, mtime int64 }
	valid := map[fileKey]bool{}
	rows, err := s.db.Query(`SELECT id, size_bytes, COALESCE(mtime_ns, 0) FROM media_file WHERE file_kind = 'image' AND valid = 1`)
	if err != nil {
		return
	}
	for rows.Next() {
		var id, size, mtime int64
		if err := rows.Scan(&id, &size, &mtime); err != nil {
			rows.Close()
			return
		}
		valid[fileKey{id, size, mtime}] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return
	}
	rows.Close()

	type keptFile struct {
		path string
		size int64
		mod  time.Time
	}
	var kept []keptFile
	var total int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		full := filepath.Join(dir, name)
		if strings.HasSuffix(name, ".tmp.jpg") {
			_ = os.Remove(full)
			continue
		}
		var id, size, mtime int64
		var w int
		n, perr := fmt.Sscanf(name, "f%d_%d_%d_%d.jpg", &id, &size, &mtime, &w)
		if perr != nil || n != 4 || w <= 0 || name != imageThumbCacheName(id, size, mtime, w) || !valid[fileKey{id, size, mtime}] {
			_ = os.Remove(full)
			continue
		}
		info, ierr := e.Info()
		if ierr != nil {
			continue
		}
		kept = append(kept, keptFile{full, info.Size(), info.ModTime()})
		total += info.Size()
	}
	if maxBytes <= 0 || total <= maxBytes {
		return
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].mod.Before(kept[j].mod) })
	for _, f := range kept {
		if total <= maxBytes {
			break
		}
		if err := os.Remove(f.path); err == nil {
			total -= f.size
		}
	}
}

// removeImageThumbs deletes every cached thumbnail for one media file (used
// when the file is deleted; harmless when called for non-image ids).
func (s *server) removeImageThumbs(fileID int64) {
	if s.dataDir == "" || fileID <= 0 {
		return
	}
	dir := imageThumbCacheDir(s.dataDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	prefix := fmt.Sprintf("f%d_", fileID)
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), prefix) || !strings.HasSuffix(e.Name(), ".jpg") {
			continue
		}
		_ = os.Remove(filepath.Join(dir, e.Name()))
	}
}

// pruneOldImageThumbs removes cached thumbnails for the same file id whose
// size/mtime part differs from the current source file (replaced content).
// Other widths of the current content stay cached.
func (s *server) pruneOldImageThumbs(fileID, sizeBytes, mtimeNs int64, dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	prefix := fmt.Sprintf("f%d_", fileID)
	keepPrefix := fmt.Sprintf("f%d_%d_%d_", fileID, sizeBytes, mtimeNs)
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ".jpg") || strings.HasPrefix(name, keepPrefix) {
			continue
		}
		_ = os.Remove(filepath.Join(dir, name))
	}
}
