package main

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestWorksAndContinueLibraryCSVFilter(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-25T00:00:00Z"
	mkLib := func(name string) int64 {
		res, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES (?,?,?,?,?)`, name, "movie", "local", "/tmp/"+name, now)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	libA, libB := mkLib("A"), mkLib("B")
	mkWork := func(title string, progress int64) (int64, int64) {
		res, err := db.Exec(`INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie',?,?,?)`, title, now, now)
		if err != nil {
			t.Fatal(err)
		}
		wid, _ := res.LastInsertId()
		if _, err := db.Exec(`INSERT INTO play_progress (work_id, position_sec, duration_sec, finished, updated_at) VALUES (?,?,?,?,?)`, wid, progress, 100, 0, now); err != nil {
			t.Fatal(err)
		}
		return wid, wid
	}
	wA, _ := mkWork("Alpha", 30)
	wB, _ := mkWork("Beta", 30)
	for i, wid := range []int64{wA, wB} {
		lib := libA
		if i == 1 {
			lib = libB
		}
		if _, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?,?, 'video', 10, ?, ?, 'matched', 1, ?)`, lib, wid, strconv.FormatInt(wid, 10)+".mp4", strconv.FormatInt(wid, 10)+".mp4", now); err != nil {
			t.Fatal(err)
		}
	}
	h := s.routes()
	titles := func(q string) string {
		rec := doRequest(h, http.MethodGet, q, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s -> %d %s", q, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	if body := titles("/api/works?library=" + strconv.FormatInt(libA, 10)); !strings.Contains(body, "Alpha") || strings.Contains(body, "Beta") {
		t.Fatalf("single library works = %s", body)
	}
	if body := titles("/api/works?library=" + strconv.FormatInt(libA, 10) + "," + strconv.FormatInt(libB, 10)); !strings.Contains(body, "Alpha") || !strings.Contains(body, "Beta") {
		t.Fatalf("multi library works = %s", body)
	}
	if body := titles("/api/continue?library=" + strconv.FormatInt(libB, 10)); !strings.Contains(body, "Beta") || strings.Contains(body, "Alpha") {
		t.Fatalf("single library continue = %s", body)
	}
	if body := titles("/api/continue?library=" + strconv.FormatInt(libA, 10) + "," + strconv.FormatInt(libB, 10)); !strings.Contains(body, "Alpha") || !strings.Contains(body, "Beta") {
		t.Fatalf("multi library continue = %s", body)
	}
	if body := titles("/api/continue"); !strings.Contains(body, "Alpha") || !strings.Contains(body, "Beta") {
		t.Fatalf("all-library continue = %s", body)
	}
}
