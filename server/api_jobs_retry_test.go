package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"
)

func waitJobTerminal(t *testing.T, s *server, id int64) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		rec := doRequest(s.routes(), http.MethodGet, "/api/jobs/"+strconv.FormatInt(id, 10), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("get job %d = %d %s", id, rec.Code, rec.Body.String())
		}
		var out map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		st, _ := out["status"].(string)
		if st != "running" && st != "queued" {
			return out
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %d did not finish (status %s)", id, st)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestRetryFailedScrapePreservesParamsAndRetryScan(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	root := t.TempDir()
	now := "2026-12-30T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('Local','movie','local',?,?)`, root, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	h := s.routes()

	scrapeJob, _ := db.Exec(`INSERT INTO job (type, library_id, status, progress, detail, error, created_at, started_at, finished_at)
		VALUES ('scrape', ?, 'failed', 0.4, ?, 'boom', ?, ?, ?)`,
		libID, `{"phase":"failed","done":1,"total":3,"kind":"movie","limit":5,"all":true}`, now, now, now)
	scrapeID, _ := scrapeJob.LastInsertId()
	rec := doRequest(h, http.MethodPost, "/api/jobs/"+strconv.FormatInt(scrapeID, 10)+"/retry", "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("retry scrape = %d %s", rec.Code, rec.Body.String())
	}
	var accepted struct {
		JobID int64 `json:"job_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &accepted); err != nil {
		t.Fatal(err)
	}
	if accepted.JobID <= 0 || accepted.JobID == scrapeID {
		t.Fatalf("new scrape job id = %d", accepted.JobID)
	}
	job := waitJobTerminal(t, s, accepted.JobID)
	if job["type"] != "scrape" || job["status"] != "done" {
		t.Fatalf("new scrape job = %v", job)
	}
	detail, _ := job["detail"].(map[string]any)
	if detail["kind"] != "movie" || detail["limit"] != float64(5) || detail["all"] != true {
		t.Fatalf("scrape params not preserved: %v", detail)
	}
	var oldStatus string
	_ = db.QueryRow(`SELECT status FROM job WHERE id = ?`, scrapeID).Scan(&oldStatus)
	if oldStatus != "failed" {
		t.Fatalf("old job status changed to %q", oldStatus)
	}

	scanJob, _ := db.Exec(`INSERT INTO job (type, library_id, status, progress, detail, created_at, started_at, finished_at)
		VALUES ('scan', ?, 'interrupted', 0.2, '{"phase":"listing"}', ?, ?, ?)`, libID, now, now, now)
	scanID, _ := scanJob.LastInsertId()
	rec = doRequest(h, http.MethodPost, "/api/jobs/"+strconv.FormatInt(scanID, 10)+"/retry", "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("retry scan = %d %s", rec.Code, rec.Body.String())
	}
	accepted.JobID = 0
	_ = json.Unmarshal(rec.Body.Bytes(), &accepted)
	job = waitJobTerminal(t, s, accepted.JobID)
	if job["type"] != "scan" || job["status"] != "done" {
		t.Fatalf("new scan job = %v", job)
	}
}

func TestRetryJobValidation(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-30T00:00:00Z"
	root := t.TempDir()
	libRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('Local','movie','local',?,?)`, root, now)
	libID, _ := libRes.LastInsertId()
	h := s.routes()

	running, _ := db.Exec(`INSERT INTO job (type, library_id, status, created_at, started_at) VALUES ('scan', ?, 'running', ?, ?)`, libID, now, now)
	runningID, _ := running.LastInsertId()
	if rec := doRequest(h, http.MethodPost, "/api/jobs/"+strconv.FormatInt(runningID, 10)+"/retry", ""); rec.Code != http.StatusConflict {
		t.Fatalf("retry running = %d %s", rec.Code, rec.Body.String())
	}
	done, _ := db.Exec(`INSERT INTO job (type, library_id, status, created_at) VALUES ('scan', ?, 'done', ?)`, libID, now)
	doneID, _ := done.LastInsertId()
	if rec := doRequest(h, http.MethodPost, "/api/jobs/"+strconv.FormatInt(doneID, 10)+"/retry", ""); rec.Code != http.StatusConflict {
		t.Fatalf("retry done = %d %s", rec.Code, rec.Body.String())
	}
	noLib, _ := db.Exec(`INSERT INTO job (type, status, created_at) VALUES ('scan', 'failed', ?)`, now)
	noLibID, _ := noLib.LastInsertId()
	if rec := doRequest(h, http.MethodPost, "/api/jobs/"+strconv.FormatInt(noLibID, 10)+"/retry", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("retry no library = %d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(h, http.MethodPost, "/api/jobs/99999/retry", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("retry missing = %d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(h, http.MethodPost, "/api/jobs/abc/retry", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("retry bad id = %d %s", rec.Code, rec.Body.String())
	}
}
