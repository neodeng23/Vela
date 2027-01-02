package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/neodeng23/Vela/core/model"
)

func TestBatchTagWatchedAndScrape(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	// Keep the chained scrape offline.
	for _, name := range []string{"r18dev", "dmm", "javdb"} {
		s.scrapeService().SetSource(&schedFakeSource{name: name})
	}
	now := model.Now()
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('J','jav','115','root',?)`, now)
	w1 := mustInsert(t, db, `INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav','A','ABC-001',?,?)`, now, now)
	w2 := mustInsert(t, db, `INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav','B','ABC-002',?,?)`, now, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','a.mp4','a/a.mp4',0,1,?)`, lib, w1, now)
	h := s.routes()
	ids := `[` + itoa(w1) + `,` + itoa(w2) + `]`

	// tag add (creates the tag as a user tag, trimmed).
	rec := doRequest(h, http.MethodPost, "/api/works/batch", `{"action":"tag","tag_operation":"add","tag":"  测试 标签 ","work_ids":`+ids+`}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"failed":0`) {
		t.Fatalf("batch tag add = %d %s", rec.Code, rec.Body.String())
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM work_tag wt JOIN tag t ON t.id=wt.tag_id WHERE t.name='测试 标签' AND wt.source='user'`).Scan(&n)
	if n != 2 {
		t.Fatalf("work_tag rows after add = %d, want 2", n)
	}
	// tag remove on one work; the tag itself stays.
	rec = doRequest(h, http.MethodPost, "/api/works/batch", `{"action":"tag","tag_operation":"remove","tag":"测试 标签","work_ids":[`+itoa(w1)+`]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"failed":0`) {
		t.Fatalf("batch tag remove = %d %s", rec.Code, rec.Body.String())
	}
	_ = db.QueryRow(`SELECT COUNT(*) FROM work_tag wt JOIN tag t ON t.id=wt.tag_id WHERE t.name='测试 标签'`).Scan(&n)
	if n != 1 {
		t.Fatalf("work_tag rows after remove = %d, want 1", n)
	}
	if rec := doRequest(h, http.MethodPost, "/api/works/batch", `{"action":"tag","tag_operation":"merge","tag":"x","work_ids":`+ids+`}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad tag_operation = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodPost, "/api/works/batch", `{"action":"tag","tag_operation":"add","tag":" ","work_ids":`+ids+`}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty tag = %d", rec.Code)
	}

	// watched true then false.
	rec = doRequest(h, http.MethodPost, "/api/works/batch", `{"action":"watched","watched":true,"work_ids":`+ids+`}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"failed":0`) {
		t.Fatalf("batch watched true = %d %s", rec.Code, rec.Body.String())
	}
	_ = db.QueryRow(`SELECT COALESCE(SUM(is_watched),0) FROM work WHERE id IN (?,?)`, w1, w2).Scan(&n)
	if n != 2 {
		t.Fatalf("is_watched after true = %d, want 2", n)
	}
	rec = doRequest(h, http.MethodPost, "/api/works/batch", `{"action":"watched","watched":false,"work_ids":[`+itoa(w1)+`]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch watched false = %d %s", rec.Code, rec.Body.String())
	}
	_ = db.QueryRow(`SELECT COALESCE(SUM(is_watched),0) FROM work WHERE id IN (?,?)`, w1, w2).Scan(&n)
	if n != 1 {
		t.Fatalf("is_watched after false = %d, want 1", n)
	}
	if rec := doRequest(h, http.MethodPost, "/api/works/batch", `{"action":"watched","work_ids":`+ids+`}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("watched without value = %d", rec.Code)
	}

	// scrape: 202 + one job over the explicit works, no library.
	rec = doRequest(h, http.MethodPost, "/api/works/batch", `{"action":"scrape","work_ids":[`+itoa(w1)+`]}`)
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"job_id"`) {
		t.Fatalf("batch scrape = %d %s", rec.Code, rec.Body.String())
	}
	var jobID int64
	var libID *int64
	var detail string
	_ = db.QueryRow(`SELECT id, library_id, COALESCE(detail,'') FROM job WHERE type='scrape' ORDER BY id DESC LIMIT 1`).Scan(&jobID, &libID, &detail)
	if jobID == 0 || libID != nil || !strings.Contains(detail, itoa(w1)) {
		t.Fatalf("batch scrape job = id %d lib %v detail %.200s", jobID, libID, detail)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var status string
		_ = db.QueryRow(`SELECT status FROM job WHERE id=?`, jobID).Scan(&status)
		if status != "running" && status != "queued" {
			if status != "done" {
				t.Fatalf("batch scrape job status = %s", status)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("batch scrape job still %s", status)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestLibraryNextScheduledAtAndTrigger(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	root := t.TempDir()
	now := "2026-12-25T00:00:00Z"
	res, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('Local','movie','local',?,?)`, root, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := res.LastInsertId()
	h := s.routes()

	rec := doRequest(h, http.MethodPatch, "/api/libraries/"+itoa(libID), `{"scan_settings":{"scan_interval_minutes":60}}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"next_scheduled_at"`) {
		t.Fatalf("patch library = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/libraries", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"next_scheduled_at"`) {
		t.Fatalf("list libraries = %d %s", rec.Code, rec.Body.String())
	}

	// A scheduled run stamps trigger=schedule into the scan job detail.
	due := time.Now().Add(61 * time.Minute)
	s.schedulerTick(t.Context(), due)
	deadline := time.Now().Add(5 * time.Second)
	for {
		var detail string
		var status string
		_ = db.QueryRow(`SELECT status, COALESCE(detail,'') FROM job WHERE library_id=? AND type='scan' ORDER BY id DESC LIMIT 1`, libID).Scan(&status, &detail)
		if status == "done" {
			if !strings.Contains(detail, `"trigger":"schedule"`) {
				t.Fatalf("scheduled scan detail missing trigger: %.200s", detail)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("scheduled scan not done: %s", status)
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Manual scans carry no trigger.
	rec = doRequest(h, http.MethodPost, "/api/libraries/"+itoa(libID)+"/scan", "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("manual scan = %d %s", rec.Code, rec.Body.String())
	}
	deadline = time.Now().Add(5 * time.Second)
	for {
		var detail string
		var status string
		_ = db.QueryRow(`SELECT status, COALESCE(detail,'') FROM job WHERE library_id=? AND type='scan' ORDER BY id DESC LIMIT 1`, libID).Scan(&status, &detail)
		if status == "done" {
			if strings.Contains(detail, `"trigger"`) {
				t.Fatalf("manual scan detail has trigger: %.200s", detail)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("manual scan not done: %s", status)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
