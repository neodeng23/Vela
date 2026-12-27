package main

import (
	"net/http"
	"strconv"
	"testing"
)

// 批量忽略：只把池里的未匹配行置 ignored（离开未匹配列表，文件不动），
// 已匹配的行即使 id 被带上也不受影响。
func TestUnmatchedIgnoreBatch(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-27T12:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('J', 'jav', 'local', '/tmp/x', ?)`, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	workRes, err := db.Exec(`INSERT INTO work (kind, jav_number, title, created_at, updated_at) VALUES ('jav', 'ABC-123', 'ABC-123', ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	workID, _ := workRes.LastInsertId()
	insert := func(name string, wid any, status string) int64 {
		t.Helper()
		res, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at)
		                     VALUES (?, ?, 'video', 5, ?, ?, ?, 1, ?)`, libID, wid, name, name, status, now)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	u1 := insert("a.mp4", nil, "unmatched")
	u2 := insert("b.mp4", nil, "unmatched")
	matched := insert("ABC-123.mp4", workID, "matched")
	h := s.routes()

	rec := doRequest(h, http.MethodPost, "/api/unmatched/ignore", `{"ids":[`+
		strconv.FormatInt(u1, 10)+`,`+strconv.FormatInt(u2, 10)+`,`+strconv.FormatInt(matched, 10)+`,99999,`+strconv.FormatInt(u1, 10)+`]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch ignore = %d %s", rec.Code, rec.Body.String())
	}
	out := decodeMap(t, rec)
	if got := int(out["ignored"].(float64)); got != 2 {
		t.Fatalf("ignored = %d, want 2 (%s)", got, rec.Body.String())
	}
	var st string
	for _, id := range []int64{u1, u2} {
		if err := db.QueryRow(`SELECT match_status FROM media_file WHERE id = ?`, id).Scan(&st); err != nil || st != "ignored" {
			t.Fatalf("file %d status = %q err=%v", id, st, err)
		}
	}
	if err := db.QueryRow(`SELECT match_status FROM media_file WHERE id = ?`, matched).Scan(&st); err != nil || st != "matched" {
		t.Fatalf("matched file status = %q err=%v", st, err)
	}

	// 空 ids / 超限 → 400
	if rec := doRequest(h, http.MethodPost, "/api/unmatched/ignore", `{"ids":[]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty ids = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodPost, "/api/unmatched/ignore", `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("missing ids = %d", rec.Code)
	}
}
