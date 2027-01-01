package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"testing"
)

// Search (GET /api/works?q=) covers 标题 / 番号 / 演员名（含别名）/ 标签名 —
// the placeholder text in both clients promises 演员, so an actress name must
// find her works even when the title is Japanese and the name is simplified.
func TestWorksSearchMatchesPersonAliasAndTag(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-24T00:00:00Z"
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('new','jav','local',?,?)`, t.TempDir(), now)
	w1 := mustInsert(t, db, `INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav','無題のタイトル','ABC-001',?,?)`, now, now)
	w2 := mustInsert(t, db, `INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav','Other Title','ABC-002',?,?)`, now, now)
	for _, wid := range []int64{w1, w2} {
		rel := fmt.Sprintf("f%d.mp4", wid)
		mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 100, ?, ?, 'matched', 1, ?)`, lib, wid, rel, rel, now)
	}
	person := mustInsert(t, db, `INSERT INTO person (name, normalized_name, kind, updated_at, created_at) VALUES ('佐山爱','佐山爱','jav_performer',?,?)`, now, now)
	mustInsert(t, db, `INSERT INTO work_person (work_id, person_id) VALUES (?, ?)`, w1, person)
	mustInsert(t, db, `INSERT INTO person_alias (person_id, alias, normalized_alias, source) VALUES (?, '佐山愛', '佐山愛', 'merge:1')`, person)
	tag := mustInsert(t, db, `INSERT INTO tag (name, normalized_name) VALUES ('巨乳','巨乳')`)
	mustInsert(t, db, `INSERT INTO work_tag (work_id, tag_id) VALUES (?, ?)`, w2, tag)

	h := s.routes()
	listIDs := func(q string) []int64 {
		rec := doRequest(h, http.MethodGet, "/api/works?q="+url.QueryEscape(q)+"&limit=50", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("search %q = %d %s", q, rec.Code, rec.Body.String())
		}
		var out struct {
			Total int64 `json:"total"`
			Items []struct {
				ID int64 `json:"id"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("search %q json: %v", q, err)
		}
		if int(out.Total) != len(out.Items) {
			t.Fatalf("search %q total=%d items=%d", q, out.Total, len(out.Items))
		}
		ids := make([]int64, 0, len(out.Items))
		for _, it := range out.Items {
			ids = append(ids, it.ID)
		}
		return ids
	}
	// person name (simplified, as saved on the person row)
	if ids := listIDs("佐山爱"); len(ids) != 1 || ids[0] != w1 {
		t.Fatalf("search by person name = %v, want [%d]", ids, w1)
	}
	// alias (traditional chars)
	if ids := listIDs("佐山愛"); len(ids) != 1 || ids[0] != w1 {
		t.Fatalf("search by person alias = %v, want [%d]", ids, w1)
	}
	// tag name
	if ids := listIDs("巨乳"); len(ids) != 1 || ids[0] != w2 {
		t.Fatalf("search by tag = %v, want [%d]", ids, w2)
	}
	// title and jav_number still work
	if ids := listIDs("無題の"); len(ids) != 1 || ids[0] != w1 {
		t.Fatalf("search by title = %v, want [%d]", ids, w1)
	}
	if ids := listIDs("ABC-002"); len(ids) != 1 || ids[0] != w2 {
		t.Fatalf("search by jav_number = %v, want [%d]", ids, w2)
	}
	if ids := listIDs("查无此项"); len(ids) != 0 {
		t.Fatalf("search miss = %v, want empty", ids)
	}
}
