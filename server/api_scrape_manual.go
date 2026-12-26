package main

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/neodeng23/Vela/core/scrape"
)

// handleScrapeSearch powers the manual scrape dialog for movie / series
// works: the user typed a name, the response lists the candidates of every
// routed source so the user can pick one.
func (s *server) handleScrapeSearch(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid work id")
		return
	}
	var req struct {
		Query string `json:"query"`
	}
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	items, sources, err := s.scrapeService().SearchCandidates(r.Context(), id, req.Query)
	if err != nil {
		switch {
		case errors.Is(err, scrape.ErrNotFound):
			writeError(w, http.StatusNotFound, "work not found")
		case errors.Is(err, scrape.ErrManualUnsupported), errors.Is(err, scrape.ErrManualQueryRequired):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "sources": sources})
}

// handleScrapeCandidate scrapes the candidate the user picked in the manual
// scrape dialog (source + candidate id from the search response).
func (s *server) handleScrapeCandidate(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid work id")
		return
	}
	var req struct {
		Source string `json:"source"`
		ID     string `json:"id"`
	}
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	res, err := s.scrapeService().ScrapeCandidate(r.Context(), id, req.Source, req.ID)
	if err != nil {
		switch {
		case errors.Is(err, scrape.ErrNotFound):
			writeError(w, http.StatusNotFound, "work not found")
		case errors.Is(err, scrape.ErrUnknownSource),
			errors.Is(err, scrape.ErrManualCandidateRequired):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, res)
}
