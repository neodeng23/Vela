package scrape

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/model"
)

// SourceResult is one source's outcome inside a Result.
type SourceResult struct {
	Source string `json:"source"`
	Status string `json:"status"` // ok | not_found | error | skipped
	ID     string `json:"id,omitempty"`
	URL    string `json:"url,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Result summarises one Scrape call.
type Result struct {
	WorkID  int64             `json:"work_id"`
	Kind    Kind              `json:"kind"`
	Status  string            `json:"status"` // ok | not_found | skipped
	Message string            `json:"message,omitempty"`
	Sources []SourceResult    `json:"sources"`
	Fields  []string          `json:"fields,omitempty"`
	Owners  map[string]string `json:"owners,omitempty"`
}

// classify maps a work to its routing kind.
func classify(w model.Work) Kind {
	switch w.Kind {
	case "movie":
		return KindMovie
	case "series":
		return KindSeries
	case "jav":
		switch w.ReleaseFamily.String {
		case "amateur":
			return KindJAVAmateur
		case "uncensored":
			return KindJAVUncensored
		case "fc2":
			return KindFC2
		case "western":
			return KindJAVWestern
		default:
			return KindJAVCensored
		}
	}
	return ""
}

// Scrape resolves metadata for one work: route by kind, query every source in
// route order (skipping cooled-down sources), settle field by field by
// priority, then persist (respecting field_owners=user).
func (s *Service) Scrape(ctx context.Context, workID int64) (*Result, error) {
	w, err := s.Q.GetWork(ctx, workID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	kind := classify(w)
	if kind == "" || len(s.Route(kind)) == 0 {
		res := &Result{WorkID: workID, Kind: kind}
		res.Status = "skipped"
		if kind == "" {
			res.Message = "kind not supported by scrape yet: " + w.Kind
		} else {
			res.Message = "no scrape source for kind " + string(kind)
		}
		return res, nil
	}
	q := Query{Kind: kind, Number: w.JavNumber.String, Title: w.Title, Year: int(w.Year.Int64)}
	return s.scrapeWith(ctx, w, kind, s.Route(kind), q)
}

// sourceForURL decides which source a pasted work-page URL belongs to.
func sourceForURL(rawURL string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	on := func(domain string) bool {
		return host == domain || strings.HasSuffix(host, "."+domain)
	}
	switch {
	case on("javdb.com"):
		return "javdb", true
	case on("javbus.com"):
		return "javbus", true
	case on("dmm.co.jp"):
		return "dmm", true
	case on("r18.dev"):
		return "r18dev", true
	case on("1pondo.tv"):
		return "1pondo", true
	case on("caribbeancom.com"):
		return "caribbeancom", true
	case on("fc2cmadb.com"):
		return "fc2cmadb", true
	case on("themoviedb.org"):
		return "tmdb", true
	}
	return "", false
}

// ScrapeURL is link scraping: the user pasted a JavDB or JavBus work-page URL,
// so only that source is queried (its Search reads the URL) and the pipeline
// settles/persists exactly like a normal scrape.
func (s *Service) ScrapeURL(ctx context.Context, workID int64, rawURL string) (*Result, error) {
	src, ok := sourceForURL(rawURL)
	if !ok {
		return nil, ErrUnsupportedURL
	}
	w, err := s.Q.GetWork(ctx, workID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	kind := classify(w)
	q := Query{Kind: kind, Number: w.JavNumber.String, Title: w.Title, Year: int(w.Year.Int64), URL: strings.TrimSpace(rawURL)}
	return s.scrapeWith(ctx, w, kind, []string{src}, q)
}

func (s *Service) scrapeWith(ctx context.Context, w model.Work, kind Kind, route []string, q Query) (*Result, error) {
	workID := w.ID
	res := &Result{WorkID: workID, Kind: kind}
	var drafts []*Draft
	for _, name := range route {
		sc := s.sources[name]
		if sc == nil {
			continue
		}
		pol := sc.Policy()
		sr := SourceResult{Source: name}
		if cd, err := s.Q.GetSourceCooldown(ctx, name); err == nil && cd.Until > s.nowStr() {
			sr.Status = "skipped"
			sr.Error = "cooldown until " + cd.Until
			res.Sources = append(res.Sources, sr)
			s.record(ctx, workID, sr, "", "")
			continue
		}
		qctx := withRequestBudget(ctx, pol.MaxRequests)
		cands, err := sc.Search(qctx, q)
		if err != nil {
			s.failSource(ctx, workID, &sr, pol, err)
			res.Sources = append(res.Sources, sr)
			continue
		}
		s.clearCooldown(ctx, name)
		cand, ok := pickCandidate(kind, q, cands)
		if !ok {
			sr.Status = "not_found"
			res.Sources = append(res.Sources, sr)
			s.record(ctx, workID, sr, "", "")
			continue
		}
		d, err := sc.Fetch(qctx, cand)
		if err != nil {
			s.failSource(ctx, workID, &sr, pol, err)
			res.Sources = append(res.Sources, sr)
			continue
		}
		if d.Source == "" {
			d.Source = name
		}
		sr.Status = "ok"
		sr.ID = cand.ID
		sr.URL = d.URL
		res.Sources = append(res.Sources, sr)
		s.clearCooldown(ctx, name)
		s.record(ctx, workID, sr, d.SourceID, d.URL)
		drafts = append(drafts, d)
	}

	return s.finishScrape(ctx, w, kind, route, res, drafts)
}

// finishScrape settles the collected drafts into field values and persists
// them on the work; shared by every scrape entry point (route scrape, link
// scrape, manual candidate pick).
func (s *Service) finishScrape(ctx context.Context, w model.Work, kind Kind, route []string, res *Result, drafts []*Draft) (*Result, error) {
	if len(drafts) == 0 {
		res.Status = "not_found"
		return res, nil
	}
	sel := s.settle(kind, route, drafts)
	if err := s.persist(ctx, w, kind, sel); err != nil {
		return nil, err
	}
	res.Status = "ok"
	res.Owners = sel.owners
	res.Fields = make([]string, 0, len(sel.values))
	for k := range sel.values {
		res.Fields = append(res.Fields, k)
	}
	sort.Strings(res.Fields)
	return res, nil
}

func (s *Service) failSource(ctx context.Context, workID int64, sr *SourceResult, pol Policy, err error) {
	sr.Status = "error"
	sr.Error = err.Error()
	switch {
	case errors.Is(err, ErrNotFound):
		sr.Status = "not_found"
		sr.Error = ""
	default:
		var rl *RateLimitError
		if errors.As(err, &rl) {
			s.noteRefusal(ctx, sr.Source, pol, rl)
		}
	}
	s.record(ctx, workID, *sr, "", "")
}

func (s *Service) record(ctx context.Context, workID int64, sr SourceResult, sourceID, url string) {
	err := s.Q.UpsertScrapeRecord(ctx, model.UpsertScrapeRecordParams{
		WorkID:    workID,
		Source:    sr.Source,
		SourceID:  nsStr(sourceID),
		SourceUrl: nsStr(url),
		Status:    sr.Status,
		Message:   nsStr(sr.Error),
		ScrapedAt: s.nowStr(),
	})
	if err != nil {
		slog.Warn("scrape record write failed", "err", err)
	}
}

// clearCooldown resets a source's refusal count after a successful request.
func (s *Service) clearCooldown(ctx context.Context, source string) {
	if err := s.Q.DeleteSourceCooldown(ctx, source); err != nil {
		slog.Warn("cooldown clear failed", "source", source, "err", err)
	}
}

// noteRefusal applies the source's own Policy to a refusal or 429 and
// persists the cooldown:
//   - 403 / anti-bot: pause RefusePause doubled per consecutive refusal, capped
//     at RefuseCap;
//   - 429 with Retry-After: pause exactly that long (does not count a strike);
//   - 429 without: RateLimitPause.
func (s *Service) noteRefusal(ctx context.Context, source string, pol Policy, rl *RateLimitError) {
	now := s.now()
	strikes := int64(0)
	if cd, err := s.Q.GetSourceCooldown(ctx, source); err == nil {
		strikes = cd.Strikes
	}
	limit := pol.RefuseCap
	if limit <= 0 {
		limit = 24 * time.Hour
	}
	base := pol.RefusePause
	if base <= 0 {
		base = 15 * time.Minute
	}
	ratePause := pol.RateLimitPause
	if ratePause <= 0 {
		ratePause = 15 * time.Minute
	}
	var until time.Time
	switch {
	case rl.Status == http.StatusTooManyRequests && rl.RetryAfter > 0:
		until = now.Add(rl.RetryAfter)
	case rl.Status == http.StatusTooManyRequests:
		until = now.Add(ratePause)
	default:
		strikes++
		pause := base
		for i := int64(1); i < strikes && pause < limit; i++ {
			pause *= 2
		}
		if pause > limit {
			pause = limit
		}
		until = now.Add(pause)
	}
	if !until.After(now) {
		until = now.Add(time.Second)
	}
	err := s.Q.UpsertSourceCooldown(ctx, model.UpsertSourceCooldownParams{
		Source:    source,
		Reason:    nsStr(rl.Error()),
		Until:     until.UTC().Format(time.RFC3339),
		Strikes:   strikes,
		UpdatedAt: s.nowStr(),
	})
	if err != nil {
		slog.Warn("cooldown write failed", "source", source, "err", err)
	}
}

func titleKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(normalizeName(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 0x2E80 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func pickCandidate(kind Kind, q Query, cands []Candidate) (Candidate, bool) {
	if len(cands) == 0 {
		return Candidate{}, false
	}
	switch kind {
	case KindMovie, KindSeries:
		// A candidate is only acceptable if the title matches or the year
		// is exact — score then only orders the accepted ones. Without
		// this gate the first TMDB hit bound itself to works whose title
		// and year both disagreed.
		qn := titleKey(q.Title)
		acceptable := func(c Candidate) bool {
			if qn != "" && titleKey(c.Title) == qn {
				return true
			}
			return q.Year > 0 && c.Year > 0 && c.Year == q.Year
		}
		best, bestScore := -1, 0
		for i, c := range cands {
			if !acceptable(c) {
				continue
			}
			score := 0
			if qn != "" && titleKey(c.Title) == qn {
				score += 4
			}
			if q.Year > 0 && c.Year > 0 {
				d := c.Year - q.Year
				if d < 0 {
					d = -d
				}
				if d == 0 {
					score += 2
				} else if d == 1 {
					score += 1
				}
			}
			if i == 0 {
				score++ // TMDB relevance order tie-break
			}
			if score > bestScore {
				best, bestScore = i, score
			}
		}
		if best < 0 {
			return Candidate{}, false
		}
		return cands[best], true
	default:
		// JAV sources filter by number already; first hit is the work.
		return cands[0], true
	}
}

// ---- settlement -------------------------------------------------------------
