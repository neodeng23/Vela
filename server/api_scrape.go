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
	names := svc.SourceNames()
	cooldowns := map[string]model.SourceCooldown{}
	if rows, err := s.q.ListSourceCooldowns(ctx); err == nil {
		for _, cd := range rows {
			cooldowns[cd.Source] = cd
		}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	items := make([]scrapeSourceJSON, 0, len(names))
	for _, name := range names {
		item := scrapeSourceJSON{Name: name, Policy: policyToJSON(svc.Source(name).Policy())}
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
	if s.scrapeService().Source(name) == nil {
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
}

type scrapeJobProgress struct {
	Phase     string `json:"phase"`
	Done      int    `json:"done"`
	Total     int    `json:"total"`
	OK        int    `json:"ok"`
	NotFound  int    `json:"not_found"`
	Skipped   int    `json:"skipped"`
	Errors    int    `json:"errors"`
	CurrentID int64  `json:"work_id,omitempty"`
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
	libID := sql.NullInt64{Int64: lib.ID, Valid: true}
	s.scanMu.Lock()
	running, err := s.q.HasRunningJobForLibrary(ctx, model.HasRunningJobForLibraryParams{Type: "scrape", LibraryID: libID})
	if err != nil {
		s.scanMu.Unlock()
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if running > 0 {
		s.scanMu.Unlock()
		writeError(w, http.StatusConflict, "a scrape job is already running for this library")
		return
	}
	now := model.Now()
	res, err := s.q.InsertJob(ctx, model.InsertJobParams{
		Type: "scrape", LibraryID: libID, Status: "running", Progress: 0,
		Detail: nsStr(`{"phase":"starting"}`), CreatedAt: now, StartedAt: nsStr(now),
	})
	if err != nil {
		s.scanMu.Unlock()
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	jobID, _ := res.LastInsertId()
	s.scanMu.Unlock()

	go s.runScrapeLibrary(jobID, lib.ID, req)
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": jobID})
}

func (s *server) runScrapeLibrary(jobID, libID int64, req scrapeLibraryRequest) {
	ctx := context.Background()
	qry := `SELECT DISTINCT w.id FROM work w JOIN media_file mf ON mf.work_id = w.id
	        WHERE mf.library_id = ? AND mf.valid = 1 AND w.kind IN ('movie', 'series', 'jav')`
	qargs := []any{libID}
	if req.Kind != "" {
		qry += " AND w.kind = ?"
		qargs = append(qargs, req.Kind)
	}
	if !req.All {
		qry += " AND NOT EXISTS (SELECT 1 FROM scrape_record sr WHERE sr.work_id = w.id AND sr.status = 'ok')"
	}
	qry += " ORDER BY w.id"
	if req.Limit > 0 {
		qry += " LIMIT ?"
		qargs = append(qargs, req.Limit)
	}
	rows, err := s.db.QueryContext(ctx, qry, qargs...)
	if err != nil {
		s.finishJobFailed(jobID, err)
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			s.finishJobFailed(jobID, err)
			return
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		s.finishJobFailed(jobID, err)
		return
	}

	svc := s.scrapeService()
	prog := scrapeJobProgress{Phase: "scraping", Total: len(ids)}
	for i, id := range ids {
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
		_ = s.q.UpdateJobProgress(ctx, model.UpdateJobProgressParams{Progress: pct, Detail: nsStr(string(detail)), ID: jobID})
	}
	prog.Phase = "done"
	prog.CurrentID = 0
	detail, _ := json.Marshal(prog)
	slog.Info("scrape job done", "library", libID, "job", jobID,
		"total", prog.Total, "ok", prog.OK, "not_found", prog.NotFound,
		"skipped", prog.Skipped, "errors", prog.Errors)
	_ = s.q.FinishJob(ctx, model.FinishJobParams{
		Status: "done", Progress: 1, Detail: nsStr(string(detail)), FinishedAt: nsStr(model.Now()), ID: jobID,
	})
}

func (s *server) finishJobFailed(jobID int64, err error) {
	slog.Warn("scrape job failed", "job", jobID, "err", err)
	_ = s.q.FinishJob(context.Background(), model.FinishJobParams{
		Status: "failed", Progress: 1, Detail: nsStr("{}"), Error: nsStr(err.Error()),
		FinishedAt: nsStr(model.Now()), ID: jobID,
	})
}
