package scrape

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/imageinfo"
	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/personcat"
	"github.com/neodeng23/Vela/core/region"
)

// Service runs the scrape pipeline against the DB.
type Service struct {
	Q       *model.Queries
	DB      *sql.DB
	DataDir string
	HTTP    *http.Client
	Now     func() time.Time

	sources       map[string]Source
	personSources map[string]PersonSource
	routing       *routingTable
}

// NewService wires the scrape sources; each source brings its own Policy,
// HTTP client and host slots.
func NewService(q *model.Queries, db *sql.DB, dataDir string) *Service {
	keyFn := func(ctx context.Context) string {
		if v, err := q.GetSetting(ctx, "tmdb.api_key"); err == nil && v != "" {
			return v
		}
		return defaultTMDBKey
	}
	javbusCookie := func(ctx context.Context) string {
		v, _ := q.GetSetting(ctx, "javbus.cookie")
		return v
	}
	s := &Service{Q: q, DB: db, DataDir: dataDir, HTTP: &http.Client{Timeout: 30 * time.Second}}
	s.sources = map[string]Source{}
	s.personSources = map[string]PersonSource{}
	javbus := NewJavBus(dataDir, javbusCookie)
	for _, ps := range []PersonSource{
		NewBabepedia(dataDir),
		javbus,
	} {
		s.personSources[ps.Name()] = ps
	}
	for _, sc := range []Source{
		NewTMDB(keyFn, dataDir),
		NewR18Dev(dataDir),
		NewOnePondo(dataDir),
		NewCaribbeancom(dataDir),
		NewJavDB(dataDir),
		javbus,
		NewDMM(dataDir),
		NewFC2CMADB(dataDir),
	} {
		s.sources[sc.Name()] = sc
	}
	s.loadRouting(context.Background())
	return s
}

// routingOverride is the setting "scrape.routing" shape: per-kind route
// order and per-field priority lists edited through the settings API.
type routingOverride struct {
	Routes     map[string][]string            `json:"routes,omitempty"`
	Priorities map[string]map[string][]string `json:"priorities,omitempty"`
}

// routingTable is the effective routing (defaults with persisted overrides).
type routingTable struct {
	routes     map[Kind][]string
	priorities map[Kind]map[string][]string
}

func defaultRoutingTable() *routingTable {
	rt := &routingTable{routes: map[Kind][]string{}, priorities: map[Kind]map[string][]string{}}
	for _, k := range allKinds {
		rt.routes[k] = append([]string(nil), routesByKind[k]...)
		rt.priorities[k] = DefaultPriority(k)
	}
	return rt
}

// loadRouting builds the routing table from the defaults plus the persisted
// override setting (unknown kinds or unknown sources are ignored).
func (s *Service) loadRouting(ctx context.Context) {
	rt := defaultRoutingTable()
	raw, err := s.Q.GetSetting(ctx, settingScrapeRouting)
	if err == nil && raw != "" {
		var o routingOverride
		if json.Unmarshal([]byte(raw), &o) == nil {
			s.applyRoutingOverride(rt, o)
		}
	}
	s.routing = rt
}

// ReloadRouting re-reads the persisted override after the settings API saved it.
func (s *Service) ReloadRouting(ctx context.Context) error {
	s.loadRouting(ctx)
	return nil
}

func (s *Service) knownSource(name string) bool {
	_, ok := s.sources[name]
	return ok
}

func (s *Service) applyRoutingOverride(rt *routingTable, o routingOverride) {
	for ks, route := range o.Routes {
		kind := Kind(ks)
		if _, ok := rt.routes[kind]; !ok {
			continue
		}
		var kept []string
		seen := map[string]bool{}
		for _, src := range route {
			if s.knownSource(src) && !seen[src] {
				kept = append(kept, src)
				seen[src] = true
			}
		}
		rt.routes[kind] = kept
	}
	for ks, prio := range o.Priorities {
		kind := Kind(ks)
		base, ok := rt.priorities[kind]
		if !ok {
			continue
		}
		for field, order := range prio {
			var kept []string
			seen := map[string]bool{}
			for _, src := range order {
				if s.knownSource(src) && !seen[src] {
					kept = append(kept, src)
					seen[src] = true
				}
			}
			base[field] = kept
		}
	}
}

// Route returns the effective query order for kind.
func (s *Service) Route(kind Kind) []string {
	if s.routing != nil {
		if r, ok := s.routing.routes[kind]; ok {
			return append([]string(nil), r...)
		}
	}
	return append([]string(nil), routesByKind[kind]...)
}

// Priority returns a copy of the effective per-field settlement order.
func (s *Service) Priority(kind Kind) map[string][]string {
	out := map[string][]string{}
	if s.routing != nil {
		if p, ok := s.routing.priorities[kind]; ok {
			for f, order := range p {
				out[f] = append([]string(nil), order...)
			}
			return out
		}
	}
	return DefaultPriority(kind)
}

func (s *Service) fieldOrder(kind Kind, route []string, field string) []string {
	order := s.Priority(kind)[field]
	if len(order) == 0 {
		return route
	}
	out := append([]string(nil), order...)
	seen := map[string]bool{}
	for _, src := range out {
		seen[src] = true
	}
	for _, src := range route {
		if !seen[src] {
			out = append(out, src)
			seen[src] = true
		}
	}
	return out
}

// SourceNames returns every registered source name, sorted.
func (s *Service) SourceNames() []string {
	out := make([]string, 0, len(s.sources))
	for name := range s.sources {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Source returns one registered source by name (nil when unknown).
func (s *Service) Source(name string) Source { return s.sources[name] }

// PersonSourceNames returns the names of the registered performer-profile
// sources in stable order.
func (s *Service) PersonSourceNames() []string {
	out := make([]string, 0, len(s.personSources))
	for name := range s.personSources {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

const settingScrapeRouting = "scrape.routing"

// SetSource replaces a source (tests inject fakes).
func (s *Service) SetSource(sc Source) {
	if s.sources == nil {
		s.sources = map[string]Source{}
	}
	s.sources[sc.Name()] = sc
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) nowStr() string { return s.now().UTC().Format(time.RFC3339) }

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
	switch {
	case host == "javdb.com" || strings.HasSuffix(host, ".javdb.com"):
		return "javdb", true
	case host == "javbus.com" || strings.HasSuffix(host, ".javbus.com"):
		return "javbus", true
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
		best, bestScore := -1, 0
		qn := titleKey(q.Title)
		for i, c := range cands {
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

type selection struct {
	values map[string]any
	owners map[string]string
}

// draftFields flattens a Draft into its non-empty fields.
func draftFields(d *Draft) map[string]any {
	m := map[string]any{}
	s := func(k, v string) {
		if v != "" {
			m[k] = v
		}
	}
	s("title", d.Title)
	s("original_title", d.OriginalTitle)
	s("release_date", d.ReleaseDate)
	s("end_date", d.EndDate)
	if d.DurationSec > 0 {
		m["duration_sec"] = d.DurationSec
	}
	s("maker", d.Maker)
	s("label", d.Label)
	s("director", d.Director)
	s("series_name", d.SeriesName)
	s("synopsis", d.Synopsis)
	if d.CriticRating > 0 {
		m["critic_rating"] = d.CriticRating
	}
	s("tagline", d.Tagline)
	s("official_rating", d.OfficialRating)
	s("homepage_url", d.HomepageURL)
	s("status", d.Status)
	s("imdb_id", d.IMDbID)
	s("tmdb_id", d.TMDBID)
	if len(d.ExternalIDs) > 0 {
		m["external_ids"] = d.ExternalIDs
	}
	if len(d.Genres) > 0 {
		m["genres"] = d.Genres
	}
	if len(d.ProductionCompanies) > 0 {
		m["production_companies"] = d.ProductionCompanies
	}
	if len(d.ProductionCountries) > 0 {
		m["production_countries"] = d.ProductionCountries
	}
	if len(d.Actors) > 0 {
		m["actors"] = d.Actors
	}
	if len(d.Tags) > 0 {
		m["tags"] = d.Tags
	}
	s("cover", d.CoverURL)
	if len(d.Seasons) > 0 {
		m["seasons"] = d.Seasons
	}
	return m
}

// settle picks every field from the highest-priority source that has it
// using the default routing (kept for tests).
func settle(kind Kind, route []string, drafts []*Draft) *selection {
	return settleBy(func(field string) []string { return fieldOrder(kind, route, field) }, drafts)
}

// settle picks every field using the service's effective routing.
func (s *Service) settle(kind Kind, route []string, drafts []*Draft) *selection {
	return settleBy(func(field string) []string { return s.fieldOrder(kind, route, field) }, drafts)
}

func settleBy(order func(field string) []string, drafts []*Draft) *selection {
	bySource := map[string]*Draft{}
	for _, d := range drafts {
		if _, exists := bySource[d.Source]; !exists {
			bySource[d.Source] = d
		}
	}
	flat := map[string]map[string]any{}
	all := map[string]bool{}
	for src, d := range bySource {
		f := draftFields(d)
		flat[src] = f
		for k := range f {
			all[k] = true
		}
	}
	names := make([]string, 0, len(all))
	for k := range all {
		names = append(names, k)
	}
	sort.Strings(names)
	sel := &selection{values: map[string]any{}, owners: map[string]string{}}
	for _, field := range names {
		for _, src := range order(field) {
			if v, ok := flat[src][field]; ok {
				sel.values[field] = v
				sel.owners[field] = "scrape:" + src
				break
			}
		}
	}
	return sel
}

// ---- persistence -------------------------------------------------------------

func (s *Service) persist(ctx context.Context, w model.Work, kind Kind, sel *selection) error {
	owners := map[string]string{}
	if w.FieldOwners != "" {
		_ = json.Unmarshal([]byte(w.FieldOwners), &owners)
	}
	userOwned := func(field string) bool { return owners[field] == "user" }
	// TMDB id is unique across works. If another work already owns the scraped
	// TMDB entry: two series works for the same show (e.g. a season folder that
	// was once parsed as its own series) are folded into the existing series
	// and the scrape continues on it; any other collision is a clear error
	// instead of a raw UNIQUE constraint failure.
	if v, ok := sel.values["tmdb_id"]; ok && !userOwned("tmdb_id") {
		if tmdb, ok := v.(string); ok && tmdb != "" && tmdb != w.TmdbID.String {
			other, err := s.Q.GetWorkByTmdbID(ctx, sql.NullString{String: tmdb, Valid: true})
			switch {
			case err == nil && other.ID != w.ID:
				if w.Kind == "series" && other.Kind == "series" {
					if merr := s.mergeSeriesWork(ctx, w.ID, other.ID); merr != nil {
						return merr
					}
					reloaded, rerr := s.Q.GetWork(ctx, other.ID)
					if rerr != nil {
						return rerr
					}
					w = reloaded
					owners = map[string]string{}
					if w.FieldOwners != "" {
						_ = json.Unmarshal([]byte(w.FieldOwners), &owners)
					}
				} else {
					return fmt.Errorf("tmdb_id %s 已被作品 #%d 占用，无法重复绑定", tmdb, other.ID)
				}
			case err != nil && !errors.Is(err, sql.ErrNoRows):
				return err
			}
		}
	}
	val := func(field string) (any, bool) {
		if userOwned(field) {
			return nil, false
		}
		v, ok := sel.values[field]
		return v, ok
	}
	strval := func(field, cur string) string {
		if v, ok := val(field); ok {
			if sv, ok := v.(string); ok {
				return sv
			}
		}
		return cur
	}

	params := model.UpdateWorkScrapeParams{
		ID:                  w.ID,
		TmdbID:              w.TmdbID,
		ImdbID:              w.ImdbID,
		ExternalIds:         w.ExternalIds,
		Title:               strval("title", w.Title),
		OriginalTitle:       w.OriginalTitle,
		ReleaseDate:         w.ReleaseDate,
		Year:                w.Year,
		EndDate:             w.EndDate,
		DurationSec:         w.DurationSec,
		Synopsis:            w.Synopsis,
		CriticRating:        w.CriticRating,
		Tagline:             w.Tagline,
		OfficialRating:      w.OfficialRating,
		HomepageUrl:         w.HomepageUrl,
		ProductionCompanies: w.ProductionCompanies,
		ProductionCountries: w.ProductionCountries,
		Genres:              w.Genres,
		Status:              w.Status,
		Maker:               w.Maker,
		Label:               w.Label,
		Director:            w.Director,
		SeriesName:          w.SeriesName,
		UpdatedAt:           s.nowStr(),
	}
	if v, ok := val("original_title"); ok {
		params.OriginalTitle = nsStr(v.(string))
	}
	if v, ok := val("release_date"); ok {
		params.ReleaseDate = nsStr(v.(string))
	}
	if v, ok := val("end_date"); ok {
		params.EndDate = nsStr(v.(string))
	}
	if v, ok := val("duration_sec"); ok {
		params.DurationSec = sql.NullInt64{Int64: v.(int64), Valid: true}
	}
	if v, ok := val("synopsis"); ok {
		params.Synopsis = nsStr(v.(string))
	}
	if v, ok := val("critic_rating"); ok {
		params.CriticRating = sql.NullFloat64{Float64: v.(float64), Valid: true}
	}
	if v, ok := val("tagline"); ok {
		params.Tagline = nsStr(v.(string))
	}
	if v, ok := val("official_rating"); ok {
		params.OfficialRating = nsStr(v.(string))
	}
	if v, ok := val("homepage_url"); ok {
		params.HomepageUrl = nsStr(v.(string))
	}
	if v, ok := val("status"); ok {
		params.Status = nsStr(v.(string))
	}
	if v, ok := val("imdb_id"); ok {
		params.ImdbID = nsStr(v.(string))
	}
	if v, ok := val("tmdb_id"); ok {
		params.TmdbID = nsStr(v.(string))
	}
	if v, ok := val("external_ids"); ok {
		params.ExternalIds = nsStr(jsonString(v))
	}
	if v, ok := val("genres"); ok {
		params.Genres = nsStr(jsonString(v))
	}
	if v, ok := val("production_companies"); ok {
		params.ProductionCompanies = nsStr(jsonString(v))
	}
	if v, ok := val("production_countries"); ok {
		params.ProductionCountries = nsStr(jsonString(v))
	}
	if v, ok := val("maker"); ok {
		params.Maker = nsStr(v.(string))
	}
	if v, ok := val("label"); ok {
		params.Label = nsStr(v.(string))
	}
	if v, ok := val("director"); ok {
		params.Director = nsStr(v.(string))
	}
	if v, ok := val("series_name"); ok {
		params.SeriesName = nsStr(v.(string))
	}
	// year follows a scraped release date when the owner is not the user.
	if params.ReleaseDate.Valid && len(params.ReleaseDate.String) >= 4 && !userOwned("release_date") {
		var y int64
		if _, err := fmt.Sscanf(params.ReleaseDate.String[:4], "%d", &y); err == nil && y > 1800 {
			params.Year = sql.NullInt64{Int64: y, Valid: true}
		}
	}
	for field, owner := range sel.owners {
		if userOwned(field) {
			continue
		}
		owners[field] = owner
	}
	params.FieldOwners = jsonString(owners)
	// Content region for movies/series follows TMDB production countries once
	// (the column is only filled when still empty — never overrides a value).
	if (w.Kind == "movie" || w.Kind == "series") && w.Region == "" {
		if v, ok := val("production_countries"); ok {
			if raw := jsonString(v); region.FromCountriesJSON(raw) != region.Unknown {
				_ = s.Q.SetWorkRegion(ctx, model.SetWorkRegionParams{Region: region.FromCountriesJSON(raw), ID: w.ID})
			}
		}
	}
	if err := s.Q.UpdateWorkScrape(ctx, params); err != nil {
		return err
	}

	// series seasons: persist TMDB season name/overview/air date/episode count
	// and fill the local episode works from each season's episode list.
	if kind == KindSeries {
		if v, ok := val("seasons"); ok {
			if seasons, ok := v.([]Season); ok {
				for _, se := range seasons {
					if se.Number <= 0 {
						continue
					}
					_ = s.Q.UpdateSeasonMeta(ctx, model.UpdateSeasonMetaParams{
						Name:         nsStr(se.Name),
						Overview:     nsStr(se.Overview),
						AirDate:      nsStr(se.AirDate),
						EpisodeCount: sql.NullInt64{Int64: int64(se.EpisodeCount), Valid: se.EpisodeCount > 0},
						SeriesID:     w.ID,
						SeasonNumber: int64(se.Number),
					})
					s.persistSeriesEpisodes(ctx, w.ID, se, sel.owners["seasons"])
				}
			}
		}
	}

	// persons (user-edited cast is protected from scrape overwrite)
	if v, ok := val("actors"); ok && !userOwned("persons") {
		actors := v.([]Actor)
		if err := s.Q.DeleteWorkPersons(ctx, w.ID); err != nil {
			return err
		}
		actorCategory := personcat.ForScrapeKind(string(kind))
		if kind == KindMovie || kind == KindSeries {
			countriesRaw := w.ProductionCountries.String
			if cv, ok := val("production_countries"); ok {
				countriesRaw = jsonString(cv)
			}
			actorCategory = personcat.FromProductionCountriesJSON(countriesRaw)
		}
		for i, a := range actors {
			name := strings.TrimSpace(a.Name)
			if name == "" {
				continue
			}
			pid, err := s.ensurePerson(ctx, name, a.Gender, kind, actorCategory)
			if err != nil {
				return err
			}
			role := a.Role
			if role == "" {
				if a.Gender == "female" || (a.Gender == "" && kind != KindMovie && kind != KindSeries) {
					role = "actress"
				} else {
					role = "actor"
				}
			}
			if err := s.Q.InsertWorkPerson(ctx, model.InsertWorkPersonParams{
				WorkID: w.ID, PersonID: pid, Role: role,
				CharacterName: nsStr(a.Character), OrderIndex: int64(i),
			}); err != nil {
				return err
			}
		}
	}

	// tags (scrape-sourced rows only; user tags survive)
	if v, ok := val("tags"); ok {
		tags := v.([]string)
		if err := s.Q.DeleteWorkTagsScrape(ctx, w.ID); err != nil {
			return err
		}
		owner := sel.owners["tags"]
		src := strings.TrimPrefix(owner, "scrape:")
		for _, t := range tags {
			tid, err := s.ensureTag(ctx, t, src)
			if err != nil {
				return err
			}
			if tid == 0 {
				continue
			}
			if err := s.Q.InsertWorkTag(ctx, model.InsertWorkTagParams{WorkID: w.ID, TagID: tid, Source: nsStr(owner)}); err != nil {
				return err
			}
		}
	}

	// poster
	if v, ok := val("cover"); ok {
		url := v.(string)
		if path, width, height, err := s.downloadImage(ctx, w.ID, "poster", url); err != nil {
			slog.Warn("scrape cover download failed", "work", w.ID, "err", err)
		} else {
			_ = s.Q.DeleteWorkScrapeImages(ctx, model.DeleteWorkScrapeImagesParams{
				WorkID: sql.NullInt64{Int64: w.ID, Valid: true}, Kind: "poster",
			})
			if _, err := s.Q.InsertImage(ctx, model.InsertImageParams{
				Kind: "poster", WorkID: sql.NullInt64{Int64: w.ID, Valid: true},
				Path: path, Width: sql.NullInt64{Int64: int64(width), Valid: width > 0},
				Height:    sql.NullInt64{Int64: int64(height), Valid: height > 0},
				SourceUrl: nsStr(url), Source: nsStr(sel.owners["cover"]),
				CreatedAt: s.nowStr(),
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// mergeSeriesWork folds the source series work into the target series work of
// the same show: seasons and episode works move over (a target season with
// the same number is reused), then the now-empty source series is removed.
func (s *Service) mergeSeriesWork(ctx context.Context, sourceID, targetID int64) error {
	if sourceID == targetID {
		return nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	type seasonRow struct {
		id     int64
		number int64
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, season_number FROM season WHERE series_id = ? ORDER BY season_number`, sourceID)
	if err != nil {
		return err
	}
	var seasons []seasonRow
	for rows.Next() {
		var r seasonRow
		if err := rows.Scan(&r.id, &r.number); err != nil {
			rows.Close()
			return err
		}
		seasons = append(seasons, r)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, sr := range seasons {
		var dstID int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM season WHERE series_id = ? AND season_number = ?`, targetID, sr.number).Scan(&dstID)
		if errors.Is(err, sql.ErrNoRows) {
			res, ierr := tx.ExecContext(ctx, `INSERT INTO season (series_id, season_number, name, overview, air_date, episode_count)
SELECT ?, season_number, name, overview, air_date, episode_count FROM season WHERE id = ?`, targetID, sr.id)
			if ierr != nil {
				return ierr
			}
			dstID, _ = res.LastInsertId()
		} else if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE work SET series_id = ?, season_id = ? WHERE series_id = ? AND season_id = ?`, targetID, dstID, sourceID, sr.id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE work SET series_id = ? WHERE series_id = ?`, targetID, sourceID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM season WHERE series_id = ?`, sourceID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM work WHERE id = ? AND kind = 'series'`, sourceID); err != nil {
		return err
	}
	return tx.Commit()
}

// persistSeriesEpisodes fills the local episode works of one season from the
// source's episode list (TMDB seasons/{n}): episode title, air date, synopsis,
// runtime and the still image. Episode numbers with no local episode work are
// ignored, and fields owned by the user (field_owners=user) stay untouched.
func (s *Service) persistSeriesEpisodes(ctx context.Context, seriesID int64, season Season, owner string) {
	if len(season.Episodes) == 0 || season.Number <= 0 {
		return
	}
	se, err := s.Q.GetSeason(ctx, model.GetSeasonParams{SeriesID: seriesID, SeasonNumber: int64(season.Number)})
	if err != nil {
		return // the library has no local season row for this season
	}
	for _, ep := range season.Episodes {
		if ep.Number <= 0 {
			continue
		}
		w, err := s.Q.GetEpisodeWork(ctx, model.GetEpisodeWorkParams{
			SeriesID:      sql.NullInt64{Int64: seriesID, Valid: true},
			SeasonID:      sql.NullInt64{Int64: se.ID, Valid: true},
			EpisodeNumber: sql.NullInt64{Int64: int64(ep.Number), Valid: true},
		})
		if err != nil {
			continue // no local episode work for this episode number
		}
		owners := map[string]string{}
		if w.FieldOwners != "" {
			_ = json.Unmarshal([]byte(w.FieldOwners), &owners)
		}
		userOwned := func(field string) bool { return owners[field] == "user" }
		params := model.UpdateEpisodeScrapeParams{
			Title: w.Title, AirDate: w.AirDate, Synopsis: w.Synopsis,
			DurationSec: w.DurationSec, FieldOwners: w.FieldOwners,
			UpdatedAt: s.nowStr(), ID: w.ID,
		}
		updated := false
		if ep.Title != "" && !userOwned("title") {
			params.Title = ep.Title
			owners["title"] = owner
			updated = true
		}
		if ep.AirDate != "" && !userOwned("air_date") {
			params.AirDate = nsStr(ep.AirDate)
			owners["air_date"] = owner
			updated = true
		}
		if ep.Overview != "" && !userOwned("synopsis") {
			params.Synopsis = nsStr(ep.Overview)
			owners["synopsis"] = owner
			updated = true
		}
		if ep.RuntimeSec > 0 && !userOwned("duration_sec") {
			params.DurationSec = sql.NullInt64{Int64: ep.RuntimeSec, Valid: true}
			owners["duration_sec"] = owner
			updated = true
		}
		if updated {
			params.FieldOwners = jsonString(owners)
			if err := s.Q.UpdateEpisodeScrape(ctx, params); err != nil {
				slog.Warn("episode scrape write failed", "work", w.ID, "err", err)
				continue
			}
		}
		if ep.StillURL != "" {
			s.persistEpisodeStill(ctx, w.ID, ep.StillURL, owner)
		}
	}
}

// persistEpisodeStill replaces an episode's scraped still with the source's
// still image (images/work_<id>/still.<ext> + image row kind='still').
func (s *Service) persistEpisodeStill(ctx context.Context, workID int64, url, owner string) {
	path, width, height, err := s.downloadImage(ctx, workID, "still", url)
	if err != nil {
		slog.Warn("scrape still download failed", "work", workID, "err", err)
		return
	}
	if err := s.Q.DeleteWorkScrapeImages(ctx, model.DeleteWorkScrapeImagesParams{
		WorkID: sql.NullInt64{Int64: workID, Valid: true}, Kind: "still",
	}); err != nil {
		slog.Warn("scrape still delete failed", "work", workID, "err", err)
		return
	}
	if _, err := s.Q.InsertImage(ctx, model.InsertImageParams{
		Kind: "still", WorkID: sql.NullInt64{Int64: workID, Valid: true},
		Path: path, Width: sql.NullInt64{Int64: int64(width), Valid: width > 0},
		Height:    sql.NullInt64{Int64: int64(height), Valid: height > 0},
		SourceUrl: nsStr(url), Source: nsStr(owner),
		CreatedAt: s.nowStr(),
	}); err != nil {
		slog.Warn("scrape still insert failed", "work", workID, "err", err)
	}
}

func (s *Service) ensurePerson(ctx context.Context, name, gender string, kind Kind, category string) (int64, error) {
	nn := normalizeName(name)
	// Identity lookup covers aliases and merged performers: a name that was
	// merged away (or recorded as an alias of another performer) resolves to
	// the surviving person instead of creating a duplicate.
	row, err := s.Q.GetPersonByIdentity(ctx, nn)
	if err == nil {
		if row.Category == "" && category != "" {
			_ = s.Q.SetPersonCategory(ctx, model.SetPersonCategoryParams{
				Category: category, UpdatedAt: s.nowStr(), ID: row.ID,
			})
		}
		return row.ID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	pk := "person"
	if kind != KindMovie && kind != KindSeries {
		pk = "jav_performer"
	}
	res, err := s.Q.CreatePerson(ctx, model.CreatePersonParams{
		Name: name, NormalizedName: nn, Kind: pk, Category: category,
		Gender: nsStr(gender), UpdatedAt: s.nowStr(), CreatedAt: s.nowStr(),
	})
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Service) ensureTag(ctx context.Context, name, source string) (int64, error) {
	nn := normalizeName(name)
	if nn == "" {
		return 0, nil
	}
	row, err := s.Q.GetTagByNormalizedName(ctx, nn)
	if err == nil {
		return row.ID, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	res, err := s.Q.CreateTag(ctx, model.CreateTagParams{Name: strings.TrimSpace(name), NormalizedName: nn, Source: nsStr(source)})
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// downloadImage saves a scraped image under <dataDir>/images/work_<id>/<kind>.<ext>
// and returns the path relative to dataDir together with intrinsic dimensions.
func (s *Service) downloadImage(ctx context.Context, workID int64, kind, url string) (string, int, int, error) {
	if s.DataDir == "" || url == "" {
		return "", 0, 0, errors.New("no data dir or url")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", 0, 0, err
	}
	req.Header.Set("User-Agent", browserUA)
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return "", 0, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", 0, 0, fmt.Errorf("cover HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return "", 0, 0, err
	}
	if len(data) == 0 {
		return "", 0, 0, errors.New("empty cover")
	}
	width, height, _ := imageinfo.Dimensions(data)
	ext := ".jpg"
	if ct := resp.Header.Get("Content-Type"); strings.Contains(ct, "png") {
		ext = ".png"
	} else if strings.Contains(ct, "webp") {
		ext = ".webp"
	}
	rel := filepath.Join("images", fmt.Sprintf("work_%d", workID), kind+ext)
	full := filepath.Join(s.DataDir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", 0, 0, err
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		return "", 0, 0, err
	}
	return rel, width, height, nil
}

func jsonString(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func nsStr(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

const browserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0.0.0 Safari/537.36"
