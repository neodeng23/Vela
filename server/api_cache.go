package main

import (
	"log/slog"
	"net/http"
	"path/filepath"

	"github.com/neodeng23/Vela/core/cache"
)

// Derived-cache statistics and cleanup for the storage view (Android
// settings §8.3, web admin and the Windows client share these two routes).
//
// Two caches live under the data dir:
//
//	cache/         playback: HLS segments, remux outputs, subtitle chunks,
//	               video thumbnails. Regenerated on demand; capped by
//	               playbackCacheMaxBytes with oldest-first eviction.
//	image-thumbs/  poster/actor image thumbs served to clients. Regenerated
//	               lazily on the next image request.
//
// Nothing here touches user data (DB, images originals, 115 cookie).

type cacheStats struct {
	PlaybackBytes int64 `json:"playback_bytes"`
	PlaybackFiles int   `json:"playback_files"`
	ImageThumbs   int64 `json:"image_thumbs_bytes"`
	ImageThumbCnt int   `json:"image_thumb_files"`
	PlaybackMax   int64 `json:"max_bytes"`
	ImageThumbMax int64 `json:"image_thumbs_max_bytes"`
}

func (s *server) handleCacheStats(w http.ResponseWriter, r *http.Request) {
	pfiles, pb := cache.Stats(filepath.Join(s.dataDir, "cache"))
	tfiles, tb := cache.Stats(imageThumbCacheDir(s.dataDir))
	writeJSON(w, http.StatusOK, cacheStats{
		PlaybackBytes: pb,
		PlaybackFiles: pfiles,
		ImageThumbs:   tb,
		ImageThumbCnt: tfiles,
		PlaybackMax:   playbackCacheMaxBytes,
		ImageThumbMax: imageThumbCacheMaxBytes,
	})
}

type cacheCleanRequest struct {
	Target string `json:"target"`
}

type cacheCleanResult struct {
	Target         string `json:"target"`
	RemovedFiles   int    `json:"removed_files"`
	SkippedFiles   int    `json:"skipped_files"`
	FreedBytes     int64  `json:"freed_bytes"`
	RemainingBytes int64  `json:"remaining_bytes"`
}

// handleCacheClean empties one derived cache. A file that cannot be
// removed (a segment still being written on Windows) is counted as skipped
// and left alone; on Linux/macOS an open file is unlinked and the writer
// finishes into the now-anonymous inode.
func (s *server) handleCacheClean(w http.ResponseWriter, r *http.Request) {
	var req cacheCleanRequest
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	var root string
	switch req.Target {
	case "playback":
		root = filepath.Join(s.dataDir, "cache")
	case "image_thumbs":
		root = imageThumbCacheDir(s.dataDir)
	default:
		writeError(w, http.StatusBadRequest, "target must be playback or image_thumbs")
		return
	}
	_, beforeBytes := cache.Stats(root)
	removed, skipped := cache.RemoveAll(root)
	_, afterBytes := cache.Stats(root)
	slog.Info("cache: cleaned", "target", req.Target, "removed", removed, "skipped", skipped, "freed", beforeBytes-afterBytes)
	writeJSON(w, http.StatusOK, cacheCleanResult{
		Target:         req.Target,
		RemovedFiles:   removed,
		SkippedFiles:   skipped,
		FreedBytes:     beforeBytes - afterBytes,
		RemainingBytes: afterBytes,
	})
}
