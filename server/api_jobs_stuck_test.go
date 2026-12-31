package main

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/neodeng23/Vela/core/model"
)

// The tests below exercise the job machinery directly: register a job row,
// start a runner that never reports progress (a stand-in for a scan blocked
// in an uninterruptible open), and assert cancel / watchdog end it.

func insertRunningJob(t *testing.T, db *sql.DB, typ string, libID int64) int64 {
	t.Helper()
	now := model.Now()
	res, err := db.Exec(`INSERT INTO job (type, library_id, status, progress, detail, created_at, started_at)
		VALUES (?, ?, 'running', 0, '{"phase":"listing"}', ?, ?)`, typ, libID, now, now)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func jobStatus(t *testing.T, db *sql.DB, id int64) (string, string) {
	t.Helper()
	var st, errStr string
	if err := db.QueryRow(`SELECT status, COALESCE(error,'') FROM job WHERE id = ?`, id).Scan(&st, &errStr); err != nil {
		t.Fatal(err)
	}
	return st, errStr
}

// TestCancelJobEndsImmediatelyAndReleasesLock: a runner blocked in a syscall
// never returns; cancel must still move the row to canceled, detach the job,
// and free the library for a new scan — without waiting for the runner.
func TestCancelJobEndsImmediatelyAndReleasesLock(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	root := t.TempDir()
	now := "2026-12-31T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('L','movie','local',?,?)`, root, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()

	jobID := insertRunningJob(t, db, "scan", libID)
	// Stand in for runScan blocked in open(): registered, never touches
	// progress, never returns until the test says so.
	released := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		jr := s.startJob(jobID)
		_, done := jr.runner()
		defer done()
		<-released
	}()
	// Wait until the runner is registered.
	deadline := time.Now().Add(2 * time.Second)
	for {
		s.jobMu.Lock()
		n := len(s.jobCancel)
		s.jobMu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("runner never registered")
		}
		time.Sleep(5 * time.Millisecond)
	}

	h := s.routes()
	rec := doRequest(h, http.MethodPost, "/api/jobs/"+strconv.FormatInt(jobID, 10)+"/cancel", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel = %d %s", rec.Code, rec.Body.String())
	}
	// Row is terminal right away, while the runner is still blocked.
	if st, _ := jobStatus(t, db, jobID); st != "canceled" {
		t.Fatalf("status after cancel = %q, want canceled", st)
	}
	running, err := s.q.HasRunningJobForLibrary(context.Background(), model.HasRunningJobForLibraryParams{Type: "scan", LibraryID: sql.NullInt64{Int64: libID, Valid: true}})
	if err != nil {
		t.Fatal(err)
	}
	if running != 0 {
		t.Fatalf("library still locked: running=%d", running)
	}
	s.jobMu.Lock()
	bg, reg := s.bgJobs, len(s.jobCancel)
	s.jobMu.Unlock()
	if bg != 0 || reg != 0 {
		t.Fatalf("bookkeeping not released: bgJobs=%d registered=%d", bg, reg)
	}

	// The library accepts a new scan right away.
	rec = doRequest(h, http.MethodPost, "/api/libraries/"+strconv.FormatInt(libID, 10)+"/scan", "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("rescan after cancel = %d %s", rec.Code, rec.Body.String())
	}

	// Late runner: it finally returns and reports failure; the canceled row
	// must not be overwritten.
	close(released)
	wg.Wait()
	s.finishJob(jobID, context.Background(), nil, context.Canceled)
	if st, errStr := jobStatus(t, db, jobID); st != "canceled" || errStr != "" {
		t.Fatalf("late finish overwrote terminal row: status=%q error=%q", st, errStr)
	}
	// And a late progress write must not flip it back to running either.
	_, _ = s.q.UpdateJobProgress(context.Background(), model.UpdateJobProgressParams{Progress: 0.5, Detail: nsStr(`{"phase":"listing"}`), ID: jobID})
	if st, _ := jobStatus(t, db, jobID); st != "canceled" {
		t.Fatalf("late progress flipped row back to %q", st)
	}
}

// TestJobWatchdogFailsStalledJob: no progress for jobStallTimeout → failed
// with a watchdog error, library released, runner abandoned.
func TestJobWatchdogFailsStalledJob(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	s.jobStallTimeout = 80 * time.Millisecond
	root := t.TempDir()
	now := "2026-12-31T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('L','movie','local',?,?)`, root, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	jobID := insertRunningJob(t, db, "scan", libID)

	released := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		jr := s.startJob(jobID)
		_, done := jr.runner()
		defer done()
		<-released // blocked forever as far as the watchdog is concerned
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		s.jobMu.Lock()
		n := len(s.jobCancel)
		s.jobMu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("runner never registered")
		}
		time.Sleep(5 * time.Millisecond)
	}

	deadline = time.Now().Add(2 * time.Second)
	var st, errStr string
	for {
		st, errStr = jobStatus(t, db, jobID)
		if st != "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("watchdog did not fire within 2s (timeout 80ms)")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st != "failed" {
		t.Fatalf("status = %q, want failed", st)
	}
	if !strings.Contains(errStr, "stalled") {
		t.Fatalf("error should name the watchdog; got %q", errStr)
	}
	running, err := s.q.HasRunningJobForLibrary(context.Background(), model.HasRunningJobForLibraryParams{Type: "scan", LibraryID: sql.NullInt64{Int64: libID, Valid: true}})
	if err != nil {
		t.Fatal(err)
	}
	if running != 0 {
		t.Fatalf("library still locked after watchdog: running=%d", running)
	}
	s.jobMu.Lock()
	bg := s.bgJobs
	s.jobMu.Unlock()
	if bg != 0 {
		t.Fatalf("stalled runner still counted in bgJobs=%d; shutdown would wait on it", bg)
	}
	close(released)
	wg.Wait()
}

// TestJobWatchdogSeesProgress: a runner that keeps reporting progress is not
// killed even when each step takes longer than the stall timeout.
func TestJobWatchdogSeesProgress(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	s.jobStallTimeout = 60 * time.Millisecond
	now := "2026-12-31T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('L','movie','local','','` + now + `')`)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	jobID := insertRunningJob(t, db, "scan", libID)

	done := make(chan struct{})
	go func() {
		defer close(done)
		jr := s.startJob(jobID)
		ctx, rel := jr.runner()
		defer rel()
		for i := 0; i < 6; i++ {
			jr.touch()
			time.Sleep(40 * time.Millisecond) // < stall timeout between touches
		}
		jr.finish("done", map[string]any{"phase": "done"}, nil)
		_ = ctx
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("runner did not finish")
	}
	if st, errStr := jobStatus(t, db, jobID); st != "done" || errStr != "" {
		t.Fatalf("job = %q %q, want done with no error", st, errStr)
	}
}

// TestCancelThenServerShutdownDoesNotDoubleCount: after a job is canceled and
// detached, a shutdown that calls cancelAllJobs must not touch it again or
// drive bgJobs negative.
func TestCancelThenServerShutdownDoesNotDoubleCount(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	now := "2026-12-31T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('L','movie','local','','` + now + `')`)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	jobID := insertRunningJob(t, db, "scan", libID)

	released := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		jr := s.startJob(jobID)
		_, done := jr.runner()
		defer done()
		<-released
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		s.jobMu.Lock()
		n := len(s.jobCancel)
		s.jobMu.Unlock()
		if n == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("runner never registered")
		}
		time.Sleep(5 * time.Millisecond)
	}
	s.cancelAllJobs() // shutdown path
	if st, _ := jobStatus(t, db, jobID); st != "interrupted" {
		t.Fatalf("status after shutdown = %q, want interrupted", st)
	}
	close(released)
	wg.Wait()
	s.jobMu.Lock()
	bg := s.bgJobs
	s.jobMu.Unlock()
	if bg != 0 {
		t.Fatalf("bgJobs = %d after detach+release, want 0 (release must not double-decrement)", bg)
	}
}
