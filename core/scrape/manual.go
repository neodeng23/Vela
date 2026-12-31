package scrape

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// ErrManualUnsupported / ErrManualQueryRequired / ErrManualCandidateRequired
// guard the manual scrape dialog.
var (
	ErrManualUnsupported       = errors.New("scrape: no manual search source for this work kind")
	ErrManualQueryRequired     = errors.New("scrape: query is required")
	ErrManualCandidateRequired = errors.New("scrape: candidate source and id are required")
)

// ManualCandidate is one search hit offered in the manual scrape dialog: the
// source it came from plus display fields so the user can tell hits apart.
type ManualCandidate struct {
	Source    string `json:"source"`
	ID        string `json:"id"`
	Title     string `json:"title"`
	Year      int    `json:"year,omitempty"`
	Overview  string `json:"overview,omitempty"`
	PosterURL string `json:"poster_url,omitempty"`
}

// CandidateSource is one source's outcome for a manual name search.
type CandidateSource struct {
	Source string `json:"source"`
	Status string `json:"status"` // ok | skipped | error
	Error  string `json:"error,omitempty"`
}

// SearchCandidates runs the name the user typed in the manual scrape dialog
// against the sources routed for the work's kind. Movie/series search by
// title; JAV kinds use the text as the number/code (free text falls back to
// JavDB's full-text search). It never filters by year and never auto-picks:
// the user chooses from the hits.
func (s *Service) SearchCandidates(ctx context.Context, workID int64, query string) ([]ManualCandidate, []CandidateSource, error) {
	w, err := s.Q.GetWork(ctx, workID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	kind := classify(w)
	if kind == "" || len(s.Route(kind)) == 0 {
		return nil, nil, ErrManualUnsupported
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil, ErrManualQueryRequired
	}
	items := []ManualCandidate{}
	sources := []CandidateSource{}
	for _, name := range s.Route(kind) {
		sc := s.sources[name]
		if sc == nil {
			continue
		}
		pol := sc.Policy()
		cs := CandidateSource{Source: name}
		if cd, err := s.Q.GetSourceCooldown(ctx, name); err == nil && cd.Until > s.nowStr() {
			cs.Status = "skipped"
			cs.Error = "cooldown until " + cd.Until
			sources = append(sources, cs)
			continue
		}
		qctx := withRequestBudget(ctx, pol.MaxRequests)
		q := Query{Kind: kind, Title: query, Manual: true}
		if kind != KindMovie && kind != KindSeries {
			q.Number = query
		}
		cands, err := sc.Search(qctx, q)
		if err != nil {
			cs.Status = "error"
			cs.Error = err.Error()
			var rl *RateLimitError
			if errors.As(err, &rl) {
				s.noteRefusal(ctx, name, pol, rl)
			}
			sources = append(sources, cs)
			continue
		}
		s.clearCooldown(ctx, name)
		cs.Status = "ok"
		sources = append(sources, cs)
		for _, c := range cands {
			items = append(items, ManualCandidate{
				Source: name, ID: c.ID, Title: c.Title, Year: c.Year,
				Overview: c.Overview, PosterURL: c.PosterURL,
			})
		}
	}
	return items, sources, nil
}

// ScrapeCandidate scrapes the search hit the user picked in the manual scrape
// dialog: only that hit's source is asked, Fetch turns the hit into a draft
// and the pipeline settles/persists it like a normal scrape.
func (s *Service) ScrapeCandidate(ctx context.Context, workID int64, sourceName, candidateID string) (*Result, error) {
	w, err := s.Q.GetWork(ctx, workID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sourceName = strings.TrimSpace(sourceName)
	candidateID = strings.TrimSpace(candidateID)
	sc := s.sources[sourceName]
	if sc == nil {
		return nil, fmt.Errorf("%w: %s", ErrUnknownSource, sourceName)
	}
	if candidateID == "" {
		return nil, ErrManualCandidateRequired
	}
	kind := classify(w)
	res := &Result{WorkID: workID, Kind: kind}
	if kind == "" {
		res.Status = "skipped"
		res.Message = "kind not supported by scrape yet: " + w.Kind
		return res, nil
	}
	pol := sc.Policy()
	sr := SourceResult{Source: sourceName}
	if cd, err := s.Q.GetSourceCooldown(ctx, sourceName); err == nil && cd.Until > s.nowStr() {
		sr.Status = "skipped"
		sr.Error = "cooldown until " + cd.Until
		res.Sources = append(res.Sources, sr)
		s.record(ctx, workID, sr, "", "")
		return res, nil
	}
	qctx := withRequestBudget(ctx, pol.MaxRequests)
	cand := Candidate{Source: sourceName, ID: candidateID}
	d, err := sc.Fetch(qctx, cand)
	if err != nil {
		s.failSource(ctx, workID, &sr, pol, err)
		res.Sources = append(res.Sources, sr)
		return res, nil
	}
	if d.Source == "" {
		d.Source = sourceName
	}
	sr.Status = "ok"
	sr.ID = cand.ID
	sr.URL = d.URL
	res.Sources = append(res.Sources, sr)
	s.clearCooldown(ctx, sourceName)
	s.record(ctx, workID, sr, d.SourceID, d.URL)
	return s.finishScrape(ctx, w, kind, []string{sourceName}, res, []*Draft{d})
}
