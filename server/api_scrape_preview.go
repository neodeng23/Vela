package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/neodeng23/Vela/core/scrape"
)

type previewEntry struct {
	workID  int64
	result  *scrape.PreviewResult
	expires time.Time
}

type scrapePreviewRequest struct {
	Source string `json:"source"`
	URL    string `json:"url"`
}

// handleScrapePreview fetches per-field candidate values without writing the
// work; the returned token identifies the in-memory preview for apply.
func (s *server) handleScrapePreview(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid work id")
		return
	}
	var req scrapePreviewRequest
	if r.ContentLength != 0 {
		if err := jsonDecodeBody(r, &req); err != nil {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
	}
	svc := s.scrapeService()
	res, err := svc.Preview(scrape.WithManualSession(r.Context()), id, req.Source, req.URL)
	if err != nil {
		switch {
		case errors.Is(err, scrape.ErrNotFound):
			writeError(w, http.StatusNotFound, "work not found")
		case errors.Is(err, scrape.ErrUnsupportedURL):
			writeError(w, http.StatusBadRequest, "unsupported URL (only JavDB/JavBus work pages)")
		case errors.Is(err, scrape.ErrUnknownSource):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusBadGateway, err.Error())
		}
		return
	}
	token := ""
	if res.Status == "ok" && len(res.Fields) > 0 {
		var b [16]byte
		if _, err := rand.Read(b[:]); err != nil {
			writeError(w, http.StatusInternalServerError, "token generation failed")
			return
		}
		token = hex.EncodeToString(b[:])
		s.previewMu.Lock()
		if s.previews == nil {
			s.previews = map[string]*previewEntry{}
		}
		now := time.Now()
		for k, v := range s.previews {
			if now.After(v.expires) {
				delete(s.previews, k)
			}
		}
		s.previews[token] = &previewEntry{workID: id, result: res, expires: now.Add(10 * time.Minute)}
		s.previewMu.Unlock()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"token": token, "work_id": res.WorkID, "kind": res.Kind, "status": res.Status,
		"message": res.Message, "sources": res.Sources, "fields": res.Fields,
	})
}

// handleScrapeApply applies the selected fields from a preview token.
func (s *server) handleScrapeApply(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid work id")
		return
	}
	var req struct {
		Token  string   `json:"token"`
		Fields []string `json:"fields"`
	}
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Token == "" {
		writeError(w, http.StatusBadRequest, "token is required")
		return
	}
	s.previewMu.Lock()
	entry := s.previews[req.Token]
	if entry != nil && (time.Now().After(entry.expires) || entry.workID != id) {
		delete(s.previews, req.Token)
		entry = nil
	}
	s.previewMu.Unlock()
	if entry == nil {
		writeError(w, http.StatusGone, "preview expired; run preview again")
		return
	}
	res, err := s.scrapeService().ApplyPreview(r.Context(), id, entry.result, req.Fields)
	if err != nil {
		switch {
		case errors.Is(err, scrape.ErrEmptyPreview):
			writeError(w, http.StatusBadRequest, "no fields selected")
		case errors.Is(err, scrape.ErrUnknownPreviewField):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, scrape.ErrNotFound):
			writeError(w, http.StatusNotFound, "work not found")
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	s.previewMu.Lock()
	delete(s.previews, req.Token)
	s.previewMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"status": res.Status, "fields": res.Fields, "owners": res.Owners,
	})
}
