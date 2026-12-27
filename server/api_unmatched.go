package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/neodeng23/Vela/core/model"
)

// handleUnmatchedAttach manually attaches an unmatched media_file to an
// existing work (one of the four unmatched-pool exits).
func (s *server) handleUnmatchedAttach(w http.ResponseWriter, r *http.Request) {
	id, err := strconvParseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid media file id")
		return
	}
	var req struct {
		WorkID int64 `json:"work_id"`
	}
	if err := jsonDecodeBody(r, &req); err != nil || req.WorkID <= 0 {
		writeError(w, http.StatusBadRequest, "work_id is required")
		return
	}
	ctx := r.Context()
	mf, err := s.q.GetMediaFile(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "media file not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if mf.MatchStatus == "matched" || mf.WorkID.Valid {
		writeError(w, http.StatusConflict, "media file is already matched")
		return
	}
	if _, err := s.q.GetWork(ctx, req.WorkID); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "work not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.q.AttachMediaFileToWork(ctx, model.AttachMediaFileToWorkParams{
		WorkID: sql.NullInt64{Int64: req.WorkID, Valid: true}, ID: id,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "work_id": req.WorkID})
}

// handleUnmatchedCreate creates a new work and attaches the unmatched file to
// it (manual create exit). region follows the file's library.
func (s *server) handleUnmatchedCreate(w http.ResponseWriter, r *http.Request) {
	id, err := strconvParseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid media file id")
		return
	}
	var req struct {
		Kind          string `json:"kind"`
		Title         string `json:"title"`
		Year          int64  `json:"year"`
		JavNumber     string `json:"jav_number"`
		ReleaseFamily string `json:"release_family"`
	}
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		writeError(w, http.StatusBadRequest, "title is required")
		return
	}
	switch req.Kind {
	case "movie", "series", "jav":
	default:
		writeError(w, http.StatusBadRequest, "kind must be movie, series or jav")
		return
	}
	ctx := r.Context()
	mf, err := s.q.GetMediaFile(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "media file not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if mf.MatchStatus == "matched" || mf.WorkID.Valid {
		writeError(w, http.StatusConflict, "media file is already matched")
		return
	}
	params := model.CreateWorkParams{
		Kind: req.Kind, Title: req.Title, CreatedAt: model.Now(), UpdatedAt: model.Now(),
	}
	if req.Year > 0 {
		params.Year = sql.NullInt64{Int64: req.Year, Valid: true}
	}
	if req.Kind == "jav" {
		if n := strings.TrimSpace(req.JavNumber); n != "" {
			params.JavNumber = sql.NullString{String: strings.ToUpper(n), Valid: true}
		}
		switch req.ReleaseFamily {
		case "censored", "amateur", "uncensored", "fc2", "western":
			params.ReleaseFamily = sql.NullString{String: req.ReleaseFamily, Valid: true}
		}
	}
	if lib, lerr := s.q.GetLibrary(ctx, mf.LibraryID); lerr == nil {
		params.Region = lib.Region
	}
	res, err := s.q.CreateWork(ctx, params)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	workID, _ := res.LastInsertId()
	if err := s.q.AttachMediaFileToWork(ctx, model.AttachMediaFileToWorkParams{
		WorkID: sql.NullInt64{Int64: workID, Valid: true}, ID: id,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "work_id": workID})
}

// handleUnmatchedIgnoreBatch marks many unmatched files ignored in one go so
// they leave the unmatched pool (file itself untouched). The unmatched page's
// 批量忽略 uses it: ids are only honored while the row is still in the pool
// (unmatched + no work), so a stale selection can never touch a matched file.
func (s *server) handleUnmatchedIgnoreBatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > 500 {
		writeError(w, http.StatusBadRequest, "ids must contain 1-500 ids")
		return
	}
	seen := make(map[int64]bool, len(req.IDs))
	args := make([]any, 0, len(req.IDs))
	for _, id := range req.IDs {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		args = append(args, id)
	}
	if len(args) == 0 {
		writeError(w, http.StatusBadRequest, "ids must contain 1-500 ids")
		return
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(args)), ",")
	res, err := s.db.ExecContext(r.Context(),
		`UPDATE media_file SET match_status = 'ignored'
		 WHERE match_status = 'unmatched' AND work_id IS NULL AND id IN (`+placeholders+`)`,
		args...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	ignored, _ := res.RowsAffected()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "ignored": ignored})
}

// handleUnmatchedIgnore marks the file ignored so it leaves the unmatched pool.
func (s *server) handleUnmatchedIgnore(w http.ResponseWriter, r *http.Request) {
	id, err := strconvParseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid media file id")
		return
	}
	if _, err := s.q.GetMediaFile(r.Context(), id); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "media file not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.q.IgnoreMediaFile(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
