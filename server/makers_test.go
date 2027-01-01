package main

import (
	"encoding/json"
	"net/http"
	"sort"
	"testing"
)

func TestMakersFacetList(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-24T00:00:00Z"
	w1 := mustInsert(t, db, `INSERT INTO work (kind, title, maker, created_at, updated_at) VALUES ('jav', '甲', 'S1', ?, ?)`, now, now)
	w2 := mustInsert(t, db, `INSERT INTO work (kind, title, maker, created_at, updated_at) VALUES ('jav', '乙', 'S1', ?, ?)`, now, now)
	w3 := mustInsert(t, db, `INSERT INTO work (kind, title, maker, created_at, updated_at) VALUES ('jav', '丙', 'MOODYZ', ?, ?)`, now, now)
	mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav', '没片商', ?, ?)`, now, now)
	tagID := mustInsert(t, db, `INSERT INTO tag (name, normalized_name) VALUES ('无码破解', '无码破解')`)
	mustInsert(t, db, `INSERT INTO work_tag (work_id, tag_id) VALUES (?, ?)`, w1, tagID)

	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/makers", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/makers = %d %s", rec.Code, rec.Body.String())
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
	got := map[string]int64{}
	names := make([]string, 0, len(out.Items))
	for _, it := range out.Items {
		got[it.Name] = it.WorkCount
		names = append(names, it.Name)
	}
	if len(got) != 2 || got["S1"] != 2 || got["MOODYZ"] != 1 {
		t.Fatalf("makers = %v, want S1:2 MOODYZ:1", got)
	}
	if !sort.SliceIsSorted(out.Items, func(i, j int) bool { return out.Items[i].WorkCount > out.Items[j].WorkCount }) {
		t.Fatalf("makers not sorted by count desc: %v", names)
	}

	// Tag filter narrows the counts (facet follows the same scope as the list).
	rec = doRequest(h, http.MethodGet, "/api/makers?tag_ids=1", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	got = map[string]int64{}
	for _, it := range out.Items {
		got[it.Name] = it.WorkCount
	}
	if len(got) != 1 || got["S1"] != 1 {
		t.Fatalf("makers with tag = %v, want only S1:1", got)
	}

	// A selected maker must not hide the other makers from its own facet.
	rec = doRequest(h, http.MethodGet, "/api/makers?maker=MOODYZ", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 2 {
		t.Fatalf("makers?maker=MOODYZ = %+v, want both makers", out.Items)
	}

	// And the works list honours the maker filter itself.
	rec = doRequest(h, http.MethodGet, "/api/works?kind=jav&maker=MOODYZ", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("works?maker = %d %s", rec.Code, rec.Body.String())
	}
	var wk struct {
		Items []struct {
			ID    int64  `json:"id"`
			Title string `json:"title"`
		} `json:"items"`
		Total int64 `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &wk); err != nil {
		t.Fatal(err)
	}
	if wk.Total != 1 || len(wk.Items) != 1 || wk.Items[0].ID != w3 {
		t.Fatalf("works?maker=MOODYZ = %+v, want only work %d", wk, w3)
	}
	_ = w2
}
