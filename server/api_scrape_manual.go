package main

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/neodeng23/Vela/core/scrape"
)

// handleScrapeLinks lists, for the work's kind, the sources that accept a
// pasted work-page URL together with the URL to open on the source's own site
// (the link-scrape tab of the scrape dialog shows it for the chosen source).
func (s *server) handleScrapeLinks(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid work id")
		return
	}
	items, err := s.scrapeService().WorkLinks(r.Context(), id)
	if err != nil {
		if errors.Is(err, scrape.ErrNotFound) {
			writeError(w, http.StatusNotFound, "work not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleScrapeSearch powers the manual scrape dialog: the user typed a name,
// the response lists the candidates of every routed source so the user can
// pick one.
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
	items, sources, err := s.scrapeService().SearchCandidates(scrape.WithManualSession(r.Context()), id, req.Query)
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
	res, err := s.scrapeService().ScrapeCandidate(scrape.WithManualSession(r.Context()), id, req.Source, req.ID)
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
