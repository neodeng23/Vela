package main

import (
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
)

// handleFileImage serves a cached thumbnail for an image-kind media_file.
// GET /api/files/{id}/image?w=300 — generated lazily with ffmpeg and keyed by
// file id + size + mtime + width so a replaced file never serves stale bytes.
// On generation failure it falls back to the original stream.
func (s *server) handleFileImage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid file id")
		return
	}
	f, err := s.q.GetMediaFile(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (f.Valid == 0 || f.FileKind != "image")) {
		writeError(w, http.StatusNotFound, "image file not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	lib, err := s.q.GetLibrary(r.Context(), f.LibraryID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	wv, _ := strconv.Atoi(r.URL.Query().Get("w"))
	if wv <= 0 {
		wv = 480
	}
	if wv < 32 {
		wv = 32
	}
	if wv > 1280 {
		wv = 1280
	}
	if s.dataDir != "" {
		dir := imageThumbCacheDir(s.dataDir)
		full := filepath.Join(dir, imageThumbCacheName(f.ID, f.SizeBytes, f.MtimeNs.Int64, wv))
		if serveCachedFile(w, r, full) {
			return
		}
		if s.imageGen != nil {
			release, aerr := s.imageGen.acquire(r.Context(), "fileimg:"+strconv.FormatInt(f.ID, 10)+":"+strconv.Itoa(wv))
			if aerr != nil {
				return
			}
			defer release()
			if serveCachedFile(w, r, full) {
				return
			}
			// Global cap: a folder of images must not spawn unbounded ffmpeg
			// processes / 115 downurl calls at once.
			if s.imageThumbGate != nil {
				grelease, gerr := s.imageThumbGate.acquire(r.Context(), "image-thumbs")
				if gerr != nil {
					return
				}
				defer grelease()
			}
			if serveCachedFile(w, r, full) {
				return
			}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				slog.Warn("image thumb cache dir", "err", err)
			} else {
				tmp := full + ".tmp.jpg"
				if gerr := s.generateImageThumb(r.Context(), s.mediaInput(f, lib), tmp, wv); gerr != nil {
					_ = os.Remove(tmp)
					slog.Warn("generate file image thumb", "file", f.ID, "err", gerr)
				} else if rerr := os.Rename(tmp, full); rerr == nil {
					s.pruneOldImageThumbs(f.ID, f.SizeBytes, f.MtimeNs.Int64, dir)
					serveCachedFile(w, r, full)
					return
				} else {
					_ = os.Remove(tmp)
					slog.Warn("cache file image thumb", "file", f.ID, "err", rerr)
				}
			}
		}
	}
	switch lib.Source {
	case "local":
		s.streamLocal(w, r, lib, f)
	case "115":
		s.relay115(w, r, f)
	default:
		writeError(w, http.StatusBadGateway, "unsupported library source")
	}
}

func serveCachedFile(w http.ResponseWriter, r *http.Request, full string) bool {
	f, err := os.Open(full)
	if err != nil {
		return false
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() || st.Size() == 0 {
		return false
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, filepath.Base(full), st.ModTime(), f)
	return true
}
