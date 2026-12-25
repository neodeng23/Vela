package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"github.com/neodeng23/Vela/core/model"
)

// handlePutPlayTracks remembers the selected audio/subtitle track ordinals for
// one work (play_progress.audio_stream_index / subtitle_stream_index).
func (s *server) handlePutPlayTracks(w http.ResponseWriter, r *http.Request) {
	workID, err := strconv.ParseInt(r.PathValue("workId"), 10, 64)
	if err != nil || workID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid work id")
		return
	}
	var req struct {
		AudioStreamIndex    *int64 `json:"audio_stream_index"`
		SubtitleStreamIndex *int64 `json:"subtitle_stream_index"`
	}
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	toNull := func(name string, v *int64) (sql.NullInt64, bool) {
		if v == nil {
			return sql.NullInt64{}, true
		}
		if *v < 0 || *v > 63 {
			writeError(w, http.StatusBadRequest, name+" must be 0-63 or null")
			return sql.NullInt64{}, false
		}
		return sql.NullInt64{Int64: *v, Valid: true}, true
	}
	audio, ok := toNull("audio_stream_index", req.AudioStreamIndex)
	if !ok {
		return
	}
	sub, ok := toNull("subtitle_stream_index", req.SubtitleStreamIndex)
	if !ok {
		return
	}
	ctx := r.Context()
	if _, err := s.q.GetWork(ctx, workID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "work not found")
		} else {
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	if err := s.q.UpdatePlayTracks(ctx, model.UpdatePlayTracksParams{
		WorkID: workID, AudioStreamIndex: audio, SubtitleStreamIndex: sub, UpdatedAt: model.Now(),
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
