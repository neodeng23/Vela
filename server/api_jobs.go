package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/scan"
)

type jobJSON struct {
	ID         int64           `json:"id"`
	Type       string          `json:"type"`
	LibraryID  *int64          `json:"library_id,omitempty"`
	Status     string          `json:"status"`
	Progress   float64         `json:"progress"`
	Detail     json.RawMessage `json:"detail,omitempty"`
	Error      string          `json:"error,omitempty"`
	CreatedAt  string          `json:"created_at"`
	StartedAt  string          `json:"started_at,omitempty"`
	FinishedAt string          `json:"finished_at,omitempty"`
}

func jobToJSON(j model.Job) jobJSON {
	out := jobJSON{
		ID: j.ID, Type: j.Type, Status: j.Status, Progress: j.Progress,
		Error: j.Error.String, CreatedAt: j.CreatedAt,
		StartedAt: j.StartedAt.String, FinishedAt: j.FinishedAt.String,
	}
	if j.LibraryID.Valid {
		v := j.LibraryID.Int64
		out.LibraryID = &v
	}
	if j.Detail.Valid && j.Detail.String != "" {
		if json.Valid([]byte(j.Detail.String)) {
			out.Detail = json.RawMessage(j.Detail.String)
		} else {
			b, _ := json.Marshal(j.Detail.String)
			out.Detail = b
		}
	}
	return out
}

func (s *server) enqueueScan(ctx context.Context, lib model.Library, skipProbe bool) (int64, error) {
	var full scan.C115
	if lib.Source == "115" {
		cli := s.current115()
		if cli == nil {
			return 0, errScanNo115
		}
		var ok bool
		full, ok = cli.(scan.C115)
		if !ok {
			return 0, errScanType115
		}
	}
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	libID := sql.NullInt64{Int64: lib.ID, Valid: true}
	running, err := s.q.HasRunningJobForLibrary(ctx, model.HasRunningJobForLibraryParams{Type: "scan", LibraryID: libID})
	if err != nil {
		return 0, err
	}
	if running > 0 {
		return 0, errScanRunning
	}
	now := model.Now()
	res, err := s.q.InsertJob(ctx, model.InsertJobParams{
		Type: "scan", LibraryID: libID, Status: "running", Progress: 0,
		Detail: nsStr(`{"phase":"starting"}`), CreatedAt: now, StartedAt: nsStr(now),
	})
	if err != nil {
		return 0, err
	}
	jobID, _ := res.LastInsertId()
	go s.runScan(jobID, lib, full, skipProbe)
	return jobID, nil
}

func (s *server) handleScanLibrary(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid library id")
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
	var opts struct {
		SkipProbe bool `json:"skip_probe"`
	}
	if r.Body != nil {
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&opts); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
	}
	jobID, err := s.enqueueScan(ctx, lib, opts.SkipProbe)
	if err != nil {
		switch {
		case errors.Is(err, errScanRunning):
			writeError(w, http.StatusConflict, err.Error())
		case errors.Is(err, errScanNo115), errors.Is(err, errScanType115):
			writeError(w, http.StatusBadRequest, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": jobID})
}

// handleRetryJob starts a new job from a failed/interrupted scan or scrape
// job, preserving the original scrape scope (kind / limit / all).
func (s *server) handleRetryJob(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid job id")
		return
	}
	ctx := r.Context()
	job, err := s.q.GetJob(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if job.Status != "failed" && job.Status != "interrupted" {
		writeError(w, http.StatusConflict, "only failed or interrupted jobs can be retried")
		return
	}
	if !job.LibraryID.Valid || job.LibraryID.Int64 <= 0 {
		writeError(w, http.StatusBadRequest, "job has no library")
		return
	}
	lib, err := s.q.GetLibrary(ctx, job.LibraryID.Int64)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	switch job.Type {
	case "scan":
		newID, err := s.enqueueScan(ctx, lib, false)
		if err != nil {
			switch {
			case errors.Is(err, errScanRunning):
				writeError(w, http.StatusConflict, err.Error())
			case errors.Is(err, errScanNo115), errors.Is(err, errScanType115):
				writeError(w, http.StatusBadRequest, err.Error())
			default:
				writeError(w, http.StatusInternalServerError, err.Error())
			}
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"job_id": newID})
	case "scrape":
		var old scrapeJobProgress
		if job.Detail.Valid && job.Detail.String != "" {
			_ = json.Unmarshal([]byte(job.Detail.String), &old)
		}
		req := scrapeLibraryRequest{Kind: old.Kind, Limit: old.Limit, All: old.All}
		if req.Kind != "" && req.Kind != "jav" && req.Kind != "movie" && req.Kind != "series" {
			req.Kind = ""
		}
		if req.Limit < 0 {
			req.Limit = 0
		}
		newID, err := s.enqueueScrape(ctx, lib, req)
		if err != nil {
			if errors.Is(err, errScrapeRunning) {
				writeError(w, http.StatusConflict, err.Error())
			} else {
				writeError(w, http.StatusInternalServerError, err.Error())
			}
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"job_id": newID})
	default:
		writeError(w, http.StatusBadRequest, "unsupported job type")
	}
}

// registerJobCancel registers a cancel func for a running job so
// POST /api/jobs/{id}/cancel can stop it. The returned done func must be
// deferred by the runner (it unregisters and releases the context).
func (s *server) registerJobCancel(jobID int64) (context.Context, func()) {
	parent := s.serveCtx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	s.jobMu.Lock()
	if s.jobCancel == nil {
		s.jobCancel = map[int64]context.CancelFunc{}
	}
	if s.bgJobsChanged == nil {
		s.bgJobsChanged = make(chan struct{}, 1)
	}
	s.jobCancel[jobID] = cancel
	s.bgJobs++
	s.jobMu.Unlock()
	return ctx, func() {
		s.jobMu.Lock()
		delete(s.jobCancel, jobID)
		s.bgJobs--
		ch := s.bgJobsChanged
		s.jobMu.Unlock()
		if ch != nil {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
		cancel()
	}
}

// cancelAllJobs cancels every background job runner currently registered.
func (s *server) cancelAllJobs() {
	s.jobMu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.jobCancel))
	for _, cancel := range s.jobCancel {
		cancels = append(cancels, cancel)
	}
	s.jobMu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

// waitJobsDrained waits event-driven (bounded by d) until registered job
// runners have returned from runScan/runScrape and finished cleanup.
func (s *server) waitJobsDrained(d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		s.jobMu.Lock()
		n, ch := s.bgJobs, s.bgJobsChanged
		s.jobMu.Unlock()
		if n == 0 || ch == nil {
			return
		}
		select {
		case <-timer.C:
			return
		case <-ch:
		}
	}
}

// finishJob is the single place that writes a job's terminal state. err != nil
// finishes the job as failed — or canceled when the job context was canceled.
// detail is JSON-encoded into job.detail (nil -> "{}"); it always writes with
// context.Background() because the job ctx may already be canceled.
func (s *server) finishJob(jobID int64, ctx context.Context, detail any, err error) {
	status := "done"
	errStr := ""
	if err != nil {
		status = "failed"
		errStr = err.Error()
		if ctx != nil && ctx.Err() != nil {
			status = "canceled"
		}
	}
	detailJSON := "{}"
	if detail != nil {
		if b, merr := json.Marshal(detail); merr == nil {
			detailJSON = string(b)
		}
	}
	_ = s.q.FinishJob(context.Background(), model.FinishJobParams{
		Status: status, Progress: 1, Detail: nsStr(detailJSON), Error: nsStr(errStr),
		FinishedAt: nsStr(model.Now()), ID: jobID,
	})
}

// handleCancelJob cancels a running scan/scrape job started by this server
// process. Jobs run by another process (or already finished) answer 409.
func (s *server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid job id")
		return
	}
	s.jobMu.Lock()
	cancel := s.jobCancel[id]
	s.jobMu.Unlock()
	if cancel == nil {
		j, err := s.q.GetJob(r.Context(), id)
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "job not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if j.Status != "running" {
			writeError(w, http.StatusConflict, "job is not running")
			return
		}
		writeError(w, http.StatusConflict, "job is not cancellable from this process")
		return
	}
	cancel()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "job_id": id})
}

func (s *server) runScan(jobID int64, lib model.Library, full scan.C115, skipProbe bool) {
	ctx, done := s.registerJobCancel(jobID)
	defer done()
	sc := &scan.Scanner{Q: s.q, C115: full, SkipProbe: skipProbe}
	var lastWrite time.Time
	var lastPhase string
	progress := func(p scan.Progress) {
		if !lastWrite.IsZero() && time.Since(lastWrite) < 400*time.Millisecond && p.Done != p.Total && p.Phase == lastPhase {
			return
		}
		lastWrite = time.Now()
		lastPhase = p.Phase
		detail, _ := json.Marshal(map[string]any{"phase": p.Phase, "done": p.Done, "total": p.Total})
		prog := 0.0
		if p.Total > 0 {
			prog = float64(p.Done) / float64(p.Total)
			if prog > 1 {
				prog = 1
			}
		}
		_ = s.q.UpdateJobProgress(ctx, model.UpdateJobProgressParams{Progress: prog, Detail: nsStr(string(detail)), ID: jobID})
	}
	stat, err := sc.Scan(ctx, lib, progress)
	if err != nil {
		slog.Warn("scan job ended", "library", lib.Name, "job", jobID, "err", err)
		s.finishJob(jobID, ctx, nil, err)
		return
	}
	slog.Info("scan done", "library", lib.Name, "job", jobID,
		"new", stat.New, "changed", stat.Changed, "vanished", stat.Vanished, "moved", stat.Moved,
		"matched", stat.Matched, "unmatched", stat.Unmatched,
		"probe_failed", stat.ProbeFailed, "probe_risk", stat.ProbeRisk,
		"ms_listing", stat.MsListing, "ms_confirm", stat.MsConfirm, "ms_process", stat.MsProcess)
	s.finishJob(jobID, ctx, stat, nil)
}

func (s *server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 100 {
		limit = v
	}
	jobs, err := s.q.ListJobs(r.Context(), int64(limit))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]jobJSON, 0, len(jobs))
	for _, j := range jobs {
		out = append(out, jobToJSON(j))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid job id")
		return
	}
	j, err := s.q.GetJob(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "job not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, jobToJSON(j))
}
