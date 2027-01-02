package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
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

// jobTriggerSchedule marks a job started by the interval scheduler (as
// opposed to a manual click). Stored inside job.detail as "trigger" so the
// task center and task dock can badge it.
const jobTriggerSchedule = "schedule"

// scanDoneDetail is a finished scan job's detail payload: the scan stat plus
// the trigger that started the run.
type scanDoneDetail struct {
	scan.Stat
	Trigger string `json:"trigger,omitempty"`
}

func (s *server) enqueueScan(ctx context.Context, lib model.Library, skipProbe bool, trigger string) (int64, error) {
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
	start := map[string]any{"phase": "starting"}
	if trigger != "" {
		start["trigger"] = trigger
	}
	startJSON, _ := json.Marshal(start)
	res, err := s.q.InsertJob(ctx, model.InsertJobParams{
		Type: "scan", LibraryID: libID, Status: "running", Progress: 0,
		Detail: nsStr(string(startJSON)), CreatedAt: now, StartedAt: nsStr(now),
	})
	if err != nil {
		return 0, err
	}
	jobID, _ := res.LastInsertId()
	go s.runScan(jobID, lib, full, skipProbe, trigger)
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
	jobID, err := s.enqueueScan(ctx, lib, opts.SkipProbe, "")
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
	var lib model.Library
	if job.LibraryID.Valid && job.LibraryID.Int64 > 0 {
		lib, err = s.q.GetLibrary(ctx, job.LibraryID.Int64)
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "library not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	switch job.Type {
	case "scan":
		if lib.ID == 0 {
			writeError(w, http.StatusBadRequest, "job has no library")
			return
		}
		newID, err := s.enqueueScan(ctx, lib, false, "")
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
		// Batch scrape (explicit work ids) carries no library.
		if len(old.WorkIDs) > 0 {
			newID, err := s.enqueueScrapeWorks(ctx, old.WorkIDs, "")
			if err != nil {
				if errors.Is(err, errNoWorkIDs) {
					writeError(w, http.StatusBadRequest, err.Error())
				} else {
					writeError(w, http.StatusInternalServerError, err.Error())
				}
				return
			}
			writeJSON(w, http.StatusAccepted, map[string]any{"job_id": newID})
			return
		}
		if lib.ID == 0 {
			writeError(w, http.StatusBadRequest, "job has no library")
			return
		}
		req := scrapeLibraryRequest{Kind: old.Kind, Limit: old.Limit, All: old.All}
		if req.Kind != "" && req.Kind != "jav" && req.Kind != "movie" && req.Kind != "series" {
			req.Kind = ""
		}
		if req.Limit < 0 {
			req.Limit = 0
		}
		newID, err := s.enqueueScrape(ctx, lib, req, "")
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

// jobRunner is the server's bookkeeping for one in-flight background job.
// Three parties may end a job — the runner itself returning, an explicit
// cancel, or the stall watchdog — and whichever comes first writes the
// terminal state; later ones are no-ops. A runner blocked in an
// uninterruptible syscall never returns, so its job must be allowed to
// reach a terminal state and release the library lock without it.
type jobRunner struct {
	srv    *server
	jobID  int64
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	last    time.Time
	ended   bool
	stopDog chan struct{}
}

// registerJobCancel registers a running job so POST /api/jobs/{id}/cancel can
// stop it and the watchdog can declare it stuck. The returned done func must
// be deferred by the runner; it unregisters the job and releases the context.
func (s *server) registerJobCancel(jobID int64) (context.Context, func()) {
	return s.startJob(jobID).runner()
}

func (s *server) startJob(jobID int64) *jobRunner {
	parent := s.serveCtx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	r := &jobRunner{srv: s, jobID: jobID, ctx: ctx, cancel: cancel, last: time.Now(), stopDog: make(chan struct{})}
	s.jobMu.Lock()
	if s.jobCancel == nil {
		s.jobCancel = map[int64]*jobRunner{}
	}
	if s.bgJobsChanged == nil {
		s.bgJobsChanged = make(chan struct{}, 1)
	}
	s.jobCancel[jobID] = r
	s.bgJobs++
	s.jobMu.Unlock()
	if s.jobStallTimeout > 0 {
		go r.watch()
	}
	return r
}

// runner adapts jobRunner to the (ctx, done) shape every job runner already
// uses.
func (r *jobRunner) runner() (context.Context, func()) {
	return r.ctx, r.release
}

// touch marks forward progress. Progress callbacks call it on every write so
// the watchdog sees the job as alive.
func (r *jobRunner) touch() {
	r.mu.Lock()
	r.last = time.Now()
	r.mu.Unlock()
}

func (r *jobRunner) stopped() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ended
}

// watch declares the job stuck after jobStallTimeout without a touch. It
// writes the terminal state itself because the runner it is watching is, by
// definition, not coming back on its own.
func (r *jobRunner) watch() {
	t := time.NewTimer(r.srv.jobStallTimeout)
	defer t.Stop()
	for {
		r.mu.Lock()
		wait := r.srv.jobStallTimeout - time.Since(r.last)
		ended := r.ended
		r.mu.Unlock()
		if ended {
			return
		}
		if wait <= 0 {
			err := fmt.Errorf("job stalled: no progress for %s (runner blocked in an uninterruptible syscall; abandoned)", r.srv.jobStallTimeout)
			r.srv.slogJob("job watchdog", r.jobID, "warn", err)
			r.finish("failed", nil, err)
			return
		}
		if !t.Stop() {
			select {
			case <-t.C:
			default:
			}
		}
		t.Reset(wait)
		select {
		case <-t.C:
		case <-r.stopDog:
			return
		}
	}
}

// finish writes the job's terminal state exactly once and detaches the job
// from the server's bookkeeping (cancel map, bgJobs count, drain signal).
func (r *jobRunner) finish(status string, detail any, err error) {
	r.mu.Lock()
	if r.ended {
		r.mu.Unlock()
		return
	}
	r.ended = true
	close(r.stopDog)
	r.mu.Unlock()

	r.srv.writeJobTerminal(r.jobID, status, detail, err)
	r.cancel()
	r.detach()
}

// release is the runner's deferred cleanup: a normal return. If the job was
// already ended by cancel or the watchdog it only detaches; otherwise the
// caller has already called finish and this detaches.
func (r *jobRunner) release() {
	r.mu.Lock()
	ended := r.ended
	if !ended {
		r.ended = true
		close(r.stopDog)
	}
	r.mu.Unlock()
	r.cancel()
	r.detach()
	if !ended {
		// A runner that returned without finishing its job (bug) must not
		// leave the row running forever.
		r.srv.writeJobTerminal(r.jobID, "failed", nil, errors.New("job runner exited without reporting a result"))
	}
}

func (r *jobRunner) detach() {
	s := r.srv
	s.jobMu.Lock()
	if s.jobCancel[r.jobID] == r {
		delete(s.jobCancel, r.jobID)
	} else {
		// Already detached by an earlier finish/cancel; the bgJobs count
		// went with it.
		s.jobMu.Unlock()
		return
	}
	s.bgJobs--
	ch := s.bgJobsChanged
	s.jobMu.Unlock()
	if ch != nil {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (s *server) slogJob(msg string, jobID int64, level string, err error) {
	if err == nil {
		slog.Info(msg, "job", jobID)
		return
	}
	if level == "warn" {
		slog.Warn(msg, "job", jobID, "err", err)
		return
	}
	slog.Error(msg, "job", jobID, "err", err)
}

// writeJobTerminal is the single place a job's terminal row is written. It
// uses context.Background() because the job ctx may already be canceled. A
// user-requested or shutdown-requested end is not an error and leaves the
// error column empty.
func (s *server) writeJobTerminal(jobID int64, status string, detail any, err error) {
	errStr := ""
	if err != nil && status == "failed" {
		errStr = err.Error()
	}
	detailJSON := "{}"
	if detail != nil {
		if b, merr := json.Marshal(detail); merr == nil {
			detailJSON = string(b)
		}
	}
	_, _ = s.q.FinishJob(context.Background(), model.FinishJobParams{
		Status: status, Progress: 1, Detail: nsStr(detailJSON), Error: nsStr(errStr),
		FinishedAt: nsStr(model.Now()), ID: jobID,
	})
}

// finishJob is the runner-facing convenience over jobRunner.finish for code
// paths that still hold (ctx, done) rather than the jobRunner. err != nil
// finishes the job as failed — or canceled when the job context was canceled.
func (s *server) finishJob(jobID int64, ctx context.Context, detail any, err error) {
	status := "done"
	if err != nil {
		status = "failed"
		if ctx != nil && ctx.Err() != nil {
			status = "canceled"
		}
	}
	s.jobMu.Lock()
	r := s.jobCancel[jobID]
	s.jobMu.Unlock()
	if r != nil {
		r.finish(status, detail, err)
		return
	}
	// Already detached by cancel/watchdog: FinishJob's running-guard makes
	// this a no-op, which is exactly the wanted semantics.
	s.writeJobTerminal(jobID, status, detail, err)
}

// handleCancelJob cancels a running scan/scrape job started by this server
// process. Jobs run by another process (or already finished) answer 409.
//
// Cancel is honest: the job row goes to `canceled` right here and the
// library lock is released immediately. A runner blocked in an uninterruptible
// syscall cannot actually be stopped, so waiting for it to return would
// leave the job "running" forever — the exact failure this handles.
func (s *server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid job id")
		return
	}
	s.jobMu.Lock()
	jr := s.jobCancel[id]
	s.jobMu.Unlock()
	if jr == nil {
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
	jr.finish("canceled", nil, context.Canceled)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "job_id": id})
}

func (s *server) runScan(jobID int64, lib model.Library, full scan.C115, skipProbe bool, trigger string) {
	jr := s.startJob(jobID)
	ctx, done := jr.runner()
	defer done()
	sc := &scan.Scanner{Q: s.q, C115: full, SkipProbe: skipProbe}
	var lastWrite time.Time
	var lastPhase string
	progress := func(p scan.Progress) {
		jr.touch()
		if !lastWrite.IsZero() && time.Since(lastWrite) < 400*time.Millisecond && p.Done != p.Total && p.Phase == lastPhase {
			return
		}
		lastWrite = time.Now()
		lastPhase = p.Phase
		detailMap := map[string]any{"phase": p.Phase, "done": p.Done, "total": p.Total}
		if trigger != "" {
			detailMap["trigger"] = trigger
		}
		detail, _ := json.Marshal(detailMap)
		prog := 0.0
		if p.Total > 0 {
			prog = float64(p.Done) / float64(p.Total)
			if prog > 1 {
				prog = 1
			}
		}
		_, _ = s.q.UpdateJobProgress(ctx, model.UpdateJobProgressParams{Progress: prog, Detail: nsStr(string(detail)), ID: jobID})
	}
	stat, err := sc.Scan(ctx, lib, progress)
	if err != nil {
		slog.Warn("scan job ended", "library", lib.Name, "job", jobID, "err", err)
		// After a cancel the row is already terminal; finish is a no-op then.
		jr.finish("failed", nil, err)
		return
	}
	slog.Info("scan done", "library", lib.Name, "job", jobID,
		"new", stat.New, "changed", stat.Changed, "vanished", stat.Vanished, "moved", stat.Moved,
		"matched", stat.Matched, "unmatched", stat.Unmatched,
		"probe_failed", stat.ProbeFailed, "probe_risk", stat.ProbeRisk,
		"ms_listing", stat.MsListing, "ms_confirm", stat.MsConfirm, "ms_process", stat.MsProcess)
	// A scheduled run is scan + auto scrape: when the scan added works, chain
	// the library's default scrape (works still without an ok scrape_record).
	if trigger == jobTriggerSchedule && ctx.Err() == nil && stat.New > 0 {
		if _, serr := s.enqueueScrape(context.WithoutCancel(ctx), lib, scrapeLibraryRequest{}, jobTriggerSchedule); serr != nil {
			if errors.Is(serr, errScrapeRunning) {
				slog.Info("scheduled scrape skipped: a scrape is already running", "library", lib.Name)
			} else {
				slog.Warn("scheduled scrape failed to start", "library", lib.Name, "err", serr)
			}
		} else {
			slog.Info("scheduled scrape started", "library", lib.Name)
		}
	}
	jr.finish("done", scanDoneDetail{Stat: stat, Trigger: trigger}, nil)
}

// cancelAllJobs ends every registered job as interrupted (server shutdown).
// Runners that are merely slow observe ctx and return; runners stuck in a
// syscall are abandoned with their row already terminal.
func (s *server) cancelAllJobs() {
	s.jobMu.Lock()
	runners := make([]*jobRunner, 0, len(s.jobCancel))
	for _, r := range s.jobCancel {
		runners = append(runners, r)
	}
	s.jobMu.Unlock()
	for _, r := range runners {
		r.finish("interrupted", nil, context.Canceled)
	}
}

// waitJobsDrained waits event-driven (bounded by d) until every registered
// job has reached a terminal state and been detached from bookkeeping. A
// runner abandoned inside a syscall is already detached when its job is
// ended, so it does not hold shutdown open.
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
