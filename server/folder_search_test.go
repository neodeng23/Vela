package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/neodeng23/Vela/core/c115"
)

// The move dialog's folder search covers the whole library (not just the
// current folder) and returns the folder cid for 115 libraries.
func TestLibraryFolderSearchAnd115CategoryPath(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-24T00:00:00Z"
	lib115 := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('J','jav','115','rootJ',?)`, now)
	files := []struct {
		rel, cid, parent string
	}{
		{"山岸琴音/JUY-300.mp4", "f1", "cid-yamagishi"},
		{"山岸琴音/JUY-400.mp4", "f2", "cid-yamagishi"},
		{"山岸琴音/合集/sub.mp4", "f3", "cid-sub"},
		{"其他演员/ABC-001.mp4", "f4", "cid-other"},
		{"顶层文件.mp4", "f5", "rootJ"},
	}
	for _, f := range files {
		mustInsert(t, db, `INSERT INTO media_file (library_id, file_kind, cid, parent_cid, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, 'video', ?, ?, 100, ?, ?, 'matched', 1, ?)`,
			lib115, f.cid, f.parent, f.rel, filepathBase(f.rel), now)
	}
	h := s.routes()
	search := func(q string) []folderSearchHitJSON {
		rec := doRequest(h, http.MethodGet, "/api/libraries/"+itoa64(lib115)+"/folders/search?q="+url.QueryEscape(q), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("search %q = %d %s", q, rec.Code, rec.Body.String())
		}
		var out struct {
			Items []folderSearchHitJSON `json:"items"`
			Total int                   `json:"total"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out.Items
	}
	// whole-library: matches a nested folder, not only a top-level one
	hits := search("合集")
	if len(hits) != 1 || hits[0].Path != "山岸琴音/合集" || hits[0].CID != "cid-sub" || hits[0].Count != 1 {
		t.Fatalf("search nested = %+v", hits)
	}
	// a top-level folder: its cid comes from its files' parent_cid; hits
	// match the folder name (not the full path), so nested 合集 is not a hit.
	hits = search("山岸")
	if len(hits) != 1 || hits[0].Path != "山岸琴音" || hits[0].CID != "cid-yamagishi" || hits[0].Count != 2 {
		t.Fatalf("search 山岸 = %+v", hits)
	}
	// exact name match ranks first
	hits = search("其他演员")
	if len(hits) != 1 || hits[0].Path != "其他演员" || hits[0].CID != "cid-other" {
		t.Fatalf("search exact = %+v", hits)
	}
	if hits := search("不存在"); len(hits) != 0 {
		t.Fatalf("search miss = %+v", hits)
	}
	if rec := doRequest(h, http.MethodGet, "/api/libraries/"+itoa64(lib115)+"/folders/search?q=", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty q = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodGet, "/api/libraries/999999/folders/search?q=a", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing library = %d", rec.Code)
	}

	// 115 category path (breadcrumb chain for a jumped-to folder)
	s.fs = &fakeFiles115{chains: map[string]struct {
		name      string
		ancestors []c115.PathNode
	}{
		"cid-sub": {name: "合集", ancestors: []c115.PathNode{{ID: "rootJ", Name: "J"}, {ID: "cid-yamagishi", Name: "山岸琴音"}}},
	}}
	rec := doRequest(h, http.MethodGet, "/api/115/category-path?cid=cid-sub", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("category-path = %d %s", rec.Code, rec.Body.String())
	}
	var cp struct {
		CID   string `json:"cid"`
		Name  string `json:"name"`
		Chain []struct {
			CID  string `json:"cid"`
			Name string `json:"name"`
		} `json:"ancestors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cp); err != nil {
		t.Fatal(err)
	}
	if cp.Name != "合集" || len(cp.Chain) != 2 || cp.Chain[0].CID != "rootJ" || cp.Chain[1].Name != "山岸琴音" {
		t.Fatalf("category-path body = %s", rec.Body.String())
	}
	if rec := doRequest(h, http.MethodGet, "/api/115/category-path?cid=", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty cid = %d", rec.Code)
	}
}

func filepathBase(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return p[i+1:]
		}
	}
	return p
}
