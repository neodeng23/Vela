package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/scrape"
)

const settingScrapeRouting = "scrape.routing"

type policyJSON struct {
	HostIntervalSec   float64 `json:"host_interval_sec"`
	SearchIntervalSec float64 `json:"search_interval_sec,omitempty"`
	RefusePauseSec    float64 `json:"refuse_pause_sec"`
	RefuseCapSec      float64 `json:"refuse_cap_sec"`
	RateLimitPauseSec float64 `json:"rate_limit_pause_sec"`
	MaxRequests       int     `json:"max_requests"`
}

func policyToJSON(p scrape.Policy) policyJSON {
	return policyJSON{
		HostIntervalSec:   p.HostInterval.Seconds(),
		SearchIntervalSec: p.SearchInterval.Seconds(),
		RefusePauseSec:    p.RefusePause.Seconds(),
		RefuseCapSec:      p.RefuseCap.Seconds(),
		RateLimitPauseSec: p.RateLimitPause.Seconds(),
		MaxRequests:       p.MaxRequests,
	}
}

type cooldownJSON struct {
	Source    string `json:"source"`
	Active    bool   `json:"active"`
	Until     string `json:"until"`
	Strikes   int64  `json:"strikes"`
	Reason    string `json:"reason,omitempty"`
	UpdatedAt string `json:"updated_at"`
}

type scrapeSourceJSON struct {
	Name     string        `json:"name"`
	Policy   policyJSON    `json:"policy"`
	Cooldown *cooldownJSON `json:"cooldown"`
}

// handleScrapeSources lists every registered scrape source with its own
// Policy and current cooldown state (the UI shows a cooled-down source here).
func (s *server) handleScrapeSources(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	svc := s.scrapeService()
	seen := map[string]bool{}
	var names []string
	for _, name := range append(svc.SourceNames(), svc.PersonSourceNames()...) {
		if seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	sort.Strings(names)
	cooldowns := map[string]model.SourceCooldown{}
	if rows, err := s.q.ListSourceCooldowns(ctx); err == nil {
		for _, cd := range rows {
			cooldowns[cd.Source] = cd
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	items := make([]scrapeSourceJSON, 0, len(names))
	for _, name := range names {
		pol := scrape.Policy{}
		if sc := svc.Source(name); sc != nil {
			pol = sc.Policy()
		} else if ps := svc.PersonSource(name); ps != nil {
			pol = ps.Policy()
		}
		item := scrapeSourceJSON{Name: name, Policy: policyToJSON(pol)}
		if cd, ok := cooldowns[name]; ok {
			item.Cooldown = &cooldownJSON{
				Source: cd.Source, Active: cd.Until > now, Until: cd.Until,
				Strikes: cd.Strikes, Reason: cd.Reason.String, UpdatedAt: cd.UpdatedAt,
			}
		}
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) handleClearScrapeCooldown(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("source")
	if s.scrapeService().Source(name) == nil && s.scrapeService().PersonSource(name) == nil {
		writeError(w, http.StatusNotFound, "unknown scrape source")
		return
	}
	if err := s.q.DeleteSourceCooldown(r.Context(), name); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type routingKindJSON struct {
	Kind            string              `json:"kind"`
	Route           []string            `json:"route"`
	Priority        map[string][]string `json:"priority"`
	DefaultRoute    []string            `json:"default_route"`
	DefaultPriority map[string][]string `json:"default_priority"`
}

func (s *server) routingPayload(ctx context.Context) (map[string]any, error) {
	svc := s.scrapeService()
	items := make([]routingKindJSON, 0, len(scrape.AllKinds()))
	emptyRoute := []string{}
	for _, kind := range scrape.AllKinds() {
		route := svc.Route(kind)
		if route == nil {
			route = emptyRoute
		}
		prio := svc.Priority(kind)
		if prio == nil {
			prio = map[string][]string{}
		}
		items = append(items, routingKindJSON{
			Kind: string(kind), Route: route, Priority: prio,
			DefaultRoute: scrape.Route(kind), DefaultPriority: scrape.DefaultPriority(kind),
		})
	}
	overrides := json.RawMessage("{}")
	if raw, err := s.q.GetSetting(ctx, settingScrapeRouting); err == nil && raw != "" && json.Valid([]byte(raw)) {
		overrides = json.RawMessage(raw)
	}
	sources := svc.SourceNames()
	sort.Strings(sources)
	return map[string]any{"items": items, "overrides": overrides, "sources": sources}, nil
}

func (s *server) handleGetScrapeRouting(w http.ResponseWriter, r *http.Request) {
	out, err := s.routingPayload(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type routingRequest struct {
	Routes     map[string][]string            `json:"routes"`
	Priorities map[string]map[string][]string `json:"priorities"`
}

// handlePutScrapeRouting replaces the routing overrides (empty object resets
// to defaults). Unknown kinds or source names are rejected before saving.
func (s *server) handlePutScrapeRouting(w http.ResponseWriter, r *http.Request) {
	var req routingRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	svc := s.scrapeService()
	kinds := map[string]bool{}
	for _, k := range scrape.AllKinds() {
		kinds[string(k)] = true
	}
	sources := map[string]bool{}
	for _, name := range svc.SourceNames() {
		sources[name] = true
	}
	for kind, route := range req.Routes {
		if !kinds[kind] {
			writeError(w, http.StatusBadRequest, "unknown kind: "+kind)
			return
		}
		for _, src := range route {
			if !sources[src] {
				writeError(w, http.StatusBadRequest, "unknown source: "+src)
				return
			}
		}
	}
	for kind, prio := range req.Priorities {
		if !kinds[kind] {
			writeError(w, http.StatusBadRequest, "unknown kind: "+kind)
			return
		}
		for _, order := range prio {
			for _, src := range order {
				if !sources[src] {
					writeError(w, http.StatusBadRequest, "unknown source: "+src)
					return
				}
			}
		}
	}
	body, err := json.Marshal(req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := s.q.SetSetting(r.Context(), model.SetSettingParams{Key: settingScrapeRouting, Value: string(body), UpdatedAt: model.Now()}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := svc.ReloadRouting(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out, err := s.routingPayload(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type scrapeLibraryRequest struct {
	Kind  string `json:"kind"`
	Limit int    `json:"limit"`
	All   bool   `json:"all"`
	// WorkIDs, when set, restricts the job to these works instead of the
	// library query (batch scrape from the content page selection).
	WorkIDs []int64 `json:"work_ids,omitempty"`
}

var errScrapeRunning = errors.New("a scrape job is already running for this library")

type scrapeJobProgress struct {
	Phase     string `json:"phase"`
	Done      int    `json:"done"`
	Total     int    `json:"total"`
	OK        int    `json:"ok"`
	NotFound  int    `json:"not_found"`
	Skipped   int    `json:"skipped"`
	Errors    int    `json:"errors"`
	CurrentID int64  `json:"work_id,omitempty"`
	// Original request parameters, kept in job.detail so a failed/interrupted
	// scrape can be retried with the same scope.
	Kind  string `json:"kind,omitempty"`
	Limit int    `json:"limit,omitempty"`
	All   bool   `json:"all,omitempty"`
	// Trigger is "schedule" for a scrape chained off a scheduled scan.
	Trigger string  `json:"trigger,omitempty"`
	WorkIDs []int64 `json:"work_ids,omitempty"`
}

// handleScrapeLibrary starts a background batch scrape job over a library's
// works. By default it only visits works that have no successful scrape
// record yet (all=true re-scrapes everything).
func (s *server) handleScrapeLibrary(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid library id")
		return
	}
	var req scrapeLibraryRequest
	if r.Body != nil {
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
	}
	if req.Kind != "" && req.Kind != "jav" && req.Kind != "movie" && req.Kind != "series" {
		writeError(w, http.StatusBadRequest, "kind must be jav, movie or series")
		return
	}
	if req.Limit < 0 {
		writeError(w, http.StatusBadRequest, "limit must be >= 0")
		return
	}
	ctx := r.Context()
	lib, err := s.q.GetLibrary(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	jobID, err := s.enqueueScrape(ctx, lib, req, "")
	if err != nil {
		switch {
		case errors.Is(err, errScrapeRunning):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": jobID})
}

// insertScrapeJobLocked writes the job row and starts its runner. The caller
// holds scanMu.
func (s *server) insertScrapeJobLocked(ctx context.Context, libID sql.NullInt64, req scrapeLibraryRequest, trigger string) (int64, error) {
	now := model.Now()
	prog := scrapeJobProgress{Phase: "starting", Kind: req.Kind, Limit: req.Limit, All: req.All, Trigger: trigger, WorkIDs: req.WorkIDs}
	detail, _ := json.Marshal(prog)
	res, err := s.q.InsertJob(ctx, model.InsertJobParams{
		Type: "scrape", LibraryID: libID, Status: "running", Progress: 0,
		Detail: nsStr(string(detail)), CreatedAt: now, StartedAt: nsStr(now),
	})
	if err != nil {
		return 0, err
	}
	jobID, _ := res.LastInsertId()
	go s.runScrapeLibrary(jobID, libID, req, trigger)
	return jobID, nil
}

// enqueueScrape creates and starts one library-level scrape job, holding
// scanMu so two scrape jobs for the same library cannot overlap.
func (s *server) enqueueScrape(ctx context.Context, lib model.Library, req scrapeLibraryRequest, trigger string) (int64, error) {
	libID := sql.NullInt64{Int64: lib.ID, Valid: true}
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	running, err := s.q.HasRunningJobForLibrary(ctx, model.HasRunningJobForLibraryParams{Type: "scrape", LibraryID: libID})
	if err != nil {
		return 0, err
	}
	if running > 0 {
		return 0, errScrapeRunning
	}
	return s.insertScrapeJobLocked(ctx, libID, req, trigger)
}

// enqueueScrapeWorks starts one scrape job over explicit work ids (batch
// scrape from the content page). The selection can span libraries so the job
// has no library: library_id stays NULL.
func (s *server) enqueueScrapeWorks(ctx context.Context, workIDs []int64, trigger string) (int64, error) {
	req := scrapeLibraryRequest{WorkIDs: uniquePositiveIDs(workIDs)}
	if len(req.WorkIDs) == 0 {
		return 0, errNoWorkIDs
	}
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	return s.insertScrapeJobLocked(ctx, sql.NullInt64{}, req, trigger)
}

var errNoWorkIDs = errors.New("work_ids must contain 1-200 ids")

func uniquePositiveIDs(ids []int64) []int64 {
	seen := make(map[int64]bool, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// scrapeLibraryWorkIDs selects the works a library-level scrape visits: works
// that own a valid media file in the library, plus series works whose episodes
// have valid media files there (a series work carries no media_file row of its
// own). onlyUnscraped drops works that already have an ok scrape_record; a
// limit <= 0 means no limit.
func scrapeLibraryWorkIDs(ctx context.Context, db *sql.DB, libID int64, kind string, onlyUnscraped bool, limit int) ([]int64, error) {
	qry := `SELECT DISTINCT w.id FROM work w
	        WHERE w.kind IN ('movie', 'series', 'jav')
	          AND w.scrapable = 1
	          AND (EXISTS (SELECT 1 FROM media_file mf WHERE mf.work_id = w.id AND mf.library_id = ? AND mf.valid = 1)
	               OR EXISTS (SELECT 1 FROM work ew JOIN media_file mf ON mf.work_id = ew.id
	                          WHERE ew.series_id = w.id AND ew.kind = 'episode' AND mf.library_id = ? AND mf.valid = 1))`
	qargs := []any{libID, libID}
	if kind != "" {
		qry += " AND w.kind = ?"
		qargs = append(qargs, kind)
	}
	if onlyUnscraped {
		qry += " AND NOT EXISTS (SELECT 1 FROM scrape_record sr WHERE sr.work_id = w.id AND sr.status = 'ok')"
	}
	qry += " ORDER BY w.id"
	if limit > 0 {
		qry += " LIMIT ?"
		qargs = append(qargs, limit)
	}
	rows, err := db.QueryContext(ctx, qry, qargs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *server) runScrapeLibrary(jobID int64, libID sql.NullInt64, req scrapeLibraryRequest, trigger string) {
	jr := s.startJob(jobID)
	ctx, done := jr.runner()
	defer done()
	var (
		ids []int64
		err error
	)
	if len(req.WorkIDs) > 0 {
		ids = uniquePositiveIDs(req.WorkIDs)
	} else {
		ids, err = scrapeLibraryWorkIDs(ctx, s.db, libID.Int64, req.Kind, !req.All, req.Limit)
	}
	if err != nil {
		slog.Warn("scrape job failed", "job", jobID, "err", err)
		s.finishJob(jobID, ctx, nil, err)
		return
	}

	svc := s.scrapeService()
	prog := scrapeJobProgress{Phase: "scraping", Total: len(ids), Kind: req.Kind, Limit: req.Limit, All: req.All, Trigger: trigger, WorkIDs: req.WorkIDs}
	// Publish the 0/N baseline immediately so task center and the floating
	// task dock show the total before the first (possibly slow) work finishes.
	if detail, merr := json.Marshal(prog); merr == nil {
		jr.touch()
		_, _ = s.q.UpdateJobProgress(ctx, model.UpdateJobProgressParams{
			Progress: 0, Detail: nsStr(string(detail)), ID: jobID,
		})
	}
	for i, id := range ids {
		if ctx.Err() != nil {
			prog.Phase = "canceled"
			prog.CurrentID = 0
			s.finishJob(jobID, ctx, prog, context.Canceled)
			return
		}
		res, err := svc.Scrape(ctx, id)
		switch {
		case err != nil:
			prog.Errors++
		case res.Status == "ok":
			prog.OK++
		case res.Status == "not_found":
			prog.NotFound++
		default:
			prog.Skipped++
		}
		prog.Done = i + 1
		prog.CurrentID = id
		detail, _ := json.Marshal(prog)
		pct := 0.0
		if prog.Total > 0 {
			pct = float64(prog.Done) / float64(prog.Total)
		}
		jr.touch()
		_, _ = s.q.UpdateJobProgress(ctx, model.UpdateJobProgressParams{Progress: pct, Detail: nsStr(string(detail)), ID: jobID})
	}
	prog.Phase = "done"
	prog.CurrentID = 0
	slog.Info("scrape job done", "library", libID, "job", jobID,
		"total", prog.Total, "ok", prog.OK, "not_found", prog.NotFound,
		"skipped", prog.Skipped, "errors", prog.Errors)
	s.finishJob(jobID, ctx, prog, nil)
}
