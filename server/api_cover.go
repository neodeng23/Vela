package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/imageinfo"
	"github.com/neodeng23/Vela/core/model"
)

const coverMaxBytes = 16 << 20

// handleWorkCover installs a manual poster for a work — a player frame capture
// or an uploaded image (multipart field "file"). Previous posters become
// stills so the new poster is the one shown, and field_owners.cover becomes
// user so re-scraping never replaces it.
func (s *server) handleWorkCover(w http.ResponseWriter, r *http.Request) {
	id, err := strconvParseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid work id")
		return
	}
	if s.dataDir == "" {
		writeError(w, http.StatusInternalServerError, "data dir unavailable")
		return
	}
	ctx := r.Context()
	w0, err := s.q.GetWork(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "work not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		writeError(w, http.StatusBadRequest, "multipart/form-data required")
		return
	}
	if err := r.ParseMultipartForm(coverMaxBytes + (1 << 20)); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form")
		return
	}
	file, hdr, ferr := r.FormFile("file")
	if ferr != nil {
		writeError(w, http.StatusBadRequest, "file is required")
		return
	}
	data, err := io.ReadAll(io.LimitReader(file, coverMaxBytes+1))
	file.Close()
	if err != nil {
		writeError(w, http.StatusBadRequest, "read upload failed")
		return
	}
	if len(data) == 0 || len(data) > coverMaxBytes {
		writeError(w, http.StatusBadRequest, "image must be between 1 byte and 16 MiB")
		return
	}
	wpx, hpx, derr := imageinfo.Dimensions(data)
	if derr != nil || wpx <= 0 || hpx <= 0 {
		writeError(w, http.StatusBadRequest, "unsupported or corrupt image")
		return
	}
	ext := ".png"
	if strings.Contains(strings.ToLower(hdr.Filename), ".jpg") || strings.Contains(strings.ToLower(hdr.Filename), ".jpeg") {
		ext = ".jpg"
	}
	relDir := filepath.Join("images", fmt.Sprintf("work_%d", id))
	relPath := filepath.Join(relDir, fmt.Sprintf("cover_%d%s", time.Now().Unix(), ext))
	absDir := filepath.Join(s.dataDir, relDir)
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.WriteFile(filepath.Join(s.dataDir, relPath), data, 0o644); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.q.DemoteWorkPosters(ctx, sql.NullInt64{Int64: id, Valid: true}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	res, err := s.q.InsertImage(ctx, model.InsertImageParams{
		Kind: "poster", WorkID: sql.NullInt64{Int64: id, Valid: true},
		Path: relPath, Width: sql.NullInt64{Int64: int64(wpx), Valid: true},
		Height: sql.NullInt64{Int64: int64(hpx), Valid: true},
		Source: sql.NullString{String: "upload", Valid: true}, CreatedAt: model.Now(),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	owners := map[string]string{}
	if w0.FieldOwners != "" {
		_ = json.Unmarshal([]byte(w0.FieldOwners), &owners)
	}
	owners["cover"] = "user"
	enc, _ := json.Marshal(owners)
	_ = s.q.SetWorkFieldOwners(ctx, model.SetWorkFieldOwnersParams{FieldOwners: string(enc), UpdatedAt: model.Now(), ID: id})
	imgID, _ := res.LastInsertId()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "image_id": imgID, "path": relPath})
}
