package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
)

// TestWorkFavoriteWatchedFiltersAndTagFacets covers the tri-state favorite /
// watched filters on GET /api/works and the facet counts of GET /api/tags:
// counts follow the browse filters (library / favorite / person) and ignore
// the tag dimension itself (tag_ids is OR over tags).
func TestWorkFavoriteWatchedFiltersAndTagFacets(t *testing.T) {
	s, db := newTestServer(t)
	root := t.TempDir()
	now := "2026-12-28T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('J','jav','local',?,?)`, root, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()

	insertWork := func(title, num string, fav, watched int) int64 {
		res, err := db.Exec(`INSERT INTO work (kind, title, jav_number, is_favorite, is_watched, created_at, updated_at) VALUES ('jav',?,?,?,?,?,?)`,
			title, num, fav, watched, now, now)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		if _, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at)
		                      VALUES (?, ?, 'video', 5, ?, ?, 'matched', 1, ?)`, libID, id, num+".mp4", num+".mp4", now); err != nil {
			t.Fatal(err)
		}
		return id
	}
	a := insertWork("A", "AAA-001", 1, 1)
	b := insertWork("B", "BBB-002", 0, 0)
	c := insertWork("C", "CCC-003", 0, 0)

	tagIDs := map[string]int64{}
	for _, tg := range []struct {
		name string
		ids  []int64
	}{
		{"X", []int64{a, b}},
		{"Y", []int64{a, c}},
	} {
		tr, err := db.Exec(`INSERT INTO tag (name, normalized_name) VALUES (?,?)`, tg.name, tg.name)
		if err != nil {
			t.Fatal(err)
		}
		tid, _ := tr.LastInsertId()
		tagIDs[tg.name] = tid
		for _, wid := range tg.ids {
			if _, err := db.Exec(`INSERT INTO work_tag (work_id, tag_id) VALUES (?,?)`, wid, tid); err != nil {
				t.Fatal(err)
			}
		}
	}
	pr, err := db.Exec(`INSERT INTO person (name, normalized_name, updated_at, created_at) VALUES ('P1','p1',?,?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	p1, _ := pr.LastInsertId()
	for _, wid := range []int64{a, b} {
		if _, err := db.Exec(`INSERT INTO work_person (work_id, person_id) VALUES (?,?)`, wid, p1); err != nil {
			t.Fatal(err)
		}
	}

	h := s.routes()
	lib := strconv.FormatInt(libID, 10)
	total := func(path string) int64 {
		rec := doRequest(h, http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", path, rec.Code, rec.Body.String())
		}
		var out struct {
			Total int64 `json:"total"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Total
	}
	if n := total("/api/works?library=" + lib + "&favorite=1"); n != 1 {
		t.Fatalf("favorite=1 total = %d", n)
	}
	if n := total("/api/works?library=" + lib + "&favorite=0"); n != 2 {
		t.Fatalf("favorite=0 total = %d", n)
	}
	if n := total("/api/works?library=" + lib + "&watched=1"); n != 1 {
		t.Fatalf("watched=1 total = %d", n)
	}
	if n := total("/api/works?library=" + lib + "&watched=0"); n != 2 {
		t.Fatalf("watched=0 total = %d", n)
	}
	// /tag/{id} pages send the singular tag_id.
	if n := total("/api/works?library=" + lib + "&tag_id=" + strconv.FormatInt(tagIDs["X"], 10)); n != 2 {
		t.Fatalf("tag_id total = %d", n)
	}

	readTags := func(query string) map[string]int64 {
		rec := doRequest(h, http.MethodGet, "/api/tags?"+query, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("tags?%s = %d %s", query, rec.Code, rec.Body.String())
		}
		var out struct {
			Items []struct {
				Name      string `json:"name"`
				WorkCount int64  `json:"work_count"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		m := map[string]int64{}
		for _, it := range out.Items {
			m[it.Name] = it.WorkCount
		}
		return m
	}
	// unfiltered: X on A,B ; Y on A,C
	if m := readTags("library=" + lib); m["X"] != 2 || m["Y"] != 2 {
		t.Fatalf("library facet = %v", m)
	}
	// favorite=1 → only A has both tags
	if m := readTags("library=" + lib + "&favorite=1"); m["X"] != 1 || m["Y"] != 1 {
		t.Fatalf("favorite facet = %v", m)
	}
	// watched filtering has the same effect
	if m := readTags("library=" + lib + "&watched=1"); m["X"] != 1 || m["Y"] != 1 {
		t.Fatalf("watched facet = %v", m)
	}
	// person p1 (A,B): X=2, Y=1 — the person page scope
	if m := readTags("library=" + lib + "&person_id=" + strconv.FormatInt(p1, 10)); m["X"] != 2 || m["Y"] != 1 {
		t.Fatalf("person facet = %v", m)
	}
	// selected tags do not shrink the facet numbers (OR semantics, tag dim excluded)
	if m := readTags("library=" + lib + "&tag_ids=" + strconv.FormatInt(tagIDs["X"], 10)); m["X"] != 2 || m["Y"] != 2 {
		t.Fatalf("tag_ids facet = %v", m)
	}
}
