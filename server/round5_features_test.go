package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/neodeng23/Vela/core/model"
)

func TestListWorksMultiTagOR(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-26T00:00:00Z"
	libRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('J','jav','local',?,?)`, t.TempDir(), now)
	libID, _ := libRes.LastInsertId()
	tagA := mustInsert(t, db, `INSERT INTO tag (name, normalized_name) VALUES ('A','a')`)
	tagB := mustInsert(t, db, `INSERT INTO tag (name, normalized_name) VALUES ('B','b')`)
	ids := []int64{}
	for i := 0; i < 3; i++ {
		w := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav', ?, ?, ?)`, "T"+strconv.Itoa(i), now, now)
		ids = append(ids, w)
		if _, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 10, ?, ?, 'matched', 1, ?)`, libID, w, "f"+strconv.Itoa(i)+".mp4", "f"+strconv.Itoa(i)+".mp4", now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO work_tag (work_id, tag_id, source) VALUES (?, ?, 'user')`, ids[0], tagA); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO work_tag (work_id, tag_id, source) VALUES (?, ?, 'user')`, ids[1], tagB); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO work_tag (work_id, tag_id, source) VALUES (?, ?, 'user')`, ids[2], tagA); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO work_tag (work_id, tag_id, source) VALUES (?, ?, 'user')`, ids[2], tagB); err != nil {
		t.Fatal(err)
	}
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/works?library="+strconv.FormatInt(libID, 10)+"&tag_ids="+strconv.FormatInt(tagA, 10)+","+strconv.FormatInt(tagB, 10), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("multi tag = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Total int `json:"total"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Total != 3 {
		t.Fatalf("OR total = %d, want 3", out.Total)
	}
	rec = doRequest(h, http.MethodGet, "/api/works?library="+strconv.FormatInt(libID, 10)+"&tag_ids="+strconv.FormatInt(tagA, 10), "")
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Total != 2 {
		t.Fatalf("single tag total = %d, want 2", out.Total)
	}
}

func TestMergeCandidatesTightenedAndDismiss(t *testing.T) {
	s, db := newTestServer(t)
	now := model.Now()
	me := mustInsert(t, db, `INSERT INTO person (name, normalized_name, kind, category, birthday, updated_at, created_at) VALUES ('山岸あや花','me','jav_performer','japanese_adult','1990-01-01',?,?)`, now, now)
	realCand := mustInsert(t, db, `INSERT INTO person (name, normalized_name, kind, category, birthday, updated_at, created_at) VALUES ('山岸あや花山岸逢花','cand','jav_performer','japanese_adult','1990-01-01',?,?)`, now, now)
	birthdayOnly := mustInsert(t, db, `INSERT INTO person (name, normalized_name, kind, category, birthday, updated_at, created_at) VALUES ('百々谷りあ','bday','jav_performer','japanese_adult','1990-01-01',?,?)`, now, now)
	crossCat := mustInsert(t, db, `INSERT INTO person (name, normalized_name, kind, category, updated_at, created_at) VALUES ('Julian Assange','julian','person','western',?,?)`, now, now)
	// me has a short latin-ish alias to exercise prefix matching across categories
	if _, err := db.Exec(`UPDATE person SET name='Julia', normalized_name='julia', category='japanese_adult' WHERE id=?`, birthdayOnly); err != nil {
		t.Fatal(err)
	}
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/persons/"+strconv.FormatInt(me, 10)+"/merge-candidates", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("candidates = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Items []struct {
			Person struct {
				ID int64 `json:"id"`
			} `json:"person"`
			Reasons []string `json:"reasons"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	got := map[int64][]string{}
	for _, it := range out.Items {
		got[it.Person.ID] = it.Reasons
	}
	if _, ok := got[realCand]; !ok {
		t.Fatalf("real candidate missing: %v", out.Items)
	}
	if _, ok := got[birthdayOnly]; ok {
		t.Fatalf("birthday-only candidate should not be listed: %v", got[birthdayOnly])
	}
	if _, ok := got[crossCat]; ok {
		t.Fatalf("cross-category prefix match should not be listed")
	}
	// dismissing removes it in both directions
	rec = doRequest(h, http.MethodPost, "/api/persons/"+strconv.FormatInt(me, 10)+"/merge-candidates/dismiss", `{"other_id":`+strconv.FormatInt(realCand, 10)+`}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("dismiss = %d %s", rec.Code, rec.Body.String())
	}
	for _, pid := range []int64{me, realCand} {
		rec = doRequest(h, http.MethodGet, "/api/persons/"+strconv.FormatInt(pid, 10)+"/merge-candidates", "")
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		if len(out.Items) != 0 {
			t.Fatalf("person %d still has candidates after dismiss: %v", pid, out.Items)
		}
	}
	if rec := doRequest(h, http.MethodPost, "/api/persons/"+strconv.FormatInt(me, 10)+"/merge-candidates/dismiss", `{"other_id":`+strconv.FormatInt(me, 10)+`}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("self dismiss = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodPost, "/api/persons/"+strconv.FormatInt(me, 10)+"/merge-candidates/dismiss", `{"other_id":999999}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown dismiss = %d", rec.Code)
	}
}
