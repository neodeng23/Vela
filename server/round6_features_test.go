package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestInvalidCleanupKeepsProgressWithNullFile(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-26T00:00:00Z"
	w := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav','T',?,?)`, now, now)
	libRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('J','jav','local',?,?)`, t.TempDir(), now)
	libID, _ := libRes.LastInsertId()
	mfRes, _ := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 10, 'gone.mp4', 'gone.mp4', 'matched', 0, ?)`, libID, w, now)
	mfID, _ := mfRes.LastInsertId()
	if _, err := db.Exec(`INSERT INTO play_progress (work_id, media_file_id, position_sec, duration_sec, finished, updated_at) VALUES (?, ?, 120, 3600, 0, ?)`, w, mfID, now); err != nil {
		t.Fatal(err)
	}
	h := s.routes()
	rec := doRequest(h, http.MethodPost, "/api/media/invalid/cleanup", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"deleted":1`) {
		t.Fatalf("cleanup = %d %s", rec.Code, rec.Body.String())
	}
	var pos int64
	var fileID *int64
	if err := db.QueryRow(`SELECT position_sec, media_file_id FROM play_progress WHERE work_id = ?`, w).Scan(&pos, &fileID); err != nil {
		t.Fatalf("progress row lost: %v", err)
	}
	if pos != 120 || fileID != nil {
		t.Fatalf("progress = pos %d file %v, want 120/nil", pos, fileID)
	}
}

func TestDuplicatesClassificationDismissAndRestore(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-26T00:00:00Z"
	libRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('J','jav','local',?,?)`, t.TempDir(), now)
	libID, _ := libRes.LastInsertId()
	// multi-disc work: two part files with different durations
	wMulti := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav','多碟',?,?)`, now, now)
	for _, f := range []struct {
		name string
		dur  int
		sha  string
	}{{"ABC-001-cd1.mp4", 3600, "s1"}, {"ABC-001-cd2.mp4", 3000, "s2"}} {
		if _, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, sha1, duration_sec, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 1000, ?, ?, ?, ?, 'matched', 1, ?)`, libID, wMulti, f.sha, f.dur, f.name, f.name, now); err != nil {
			t.Fatal(err)
		}
	}
	// same-work duplicate: two files with same duration, different names
	wDup := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav','重复',?,?)`, now, now)
	for _, f := range []struct {
		name string
		sha  string
	}{{"dupA.mp4", "a1"}, {"dupB.mp4", "a2"}} {
		if _, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, sha1, duration_sec, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 1000, ?, 3600, ?, ?, 'matched', 1, ?)`, libID, wDup, f.sha, f.name, f.name, now); err != nil {
			t.Fatal(err)
		}
	}
	h := s.routes()
	var out struct {
		Items []struct {
			Key    string `json:"key"`
			Reason string `json:"reason"`
		} `json:"items"`
		MultiDisc []struct {
			Key string `json:"key"`
		} `json:"multi_disc_items"`
		MultiDiscGroups int `json:"multi_disc_groups"`
		Ignored         int `json:"ignored_groups"`
	}
	rec := doRequest(h, http.MethodGet, "/api/duplicates/works", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("works dups = %d %s", rec.Code, rec.Body.String())
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Items) != 1 || out.Items[0].Reason != "same_work" || out.MultiDiscGroups != 1 {
		t.Fatalf("classification = %+v", out)
	}
	// resolving a multi-disc group is rejected
	var multiFileID int64
	_ = db.QueryRow(`SELECT id FROM media_file WHERE work_id = ? LIMIT 1`, wMulti).Scan(&multiFileID)
	var otherFileID int64
	_ = db.QueryRow(`SELECT id FROM media_file WHERE work_id = ? AND id != ? LIMIT 1`, wMulti, multiFileID).Scan(&otherFileID)
	rec = doRequest(h, http.MethodPost, "/api/duplicates/works/resolve", `{"keep_file_id":`+strconv.FormatInt(multiFileID, 10)+`,"delete_file_ids":[`+strconv.FormatInt(otherFileID, 10)+`]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("resolve multi-disc = %d %s", rec.Code, rec.Body.String())
	}
	// dismiss the duplicate group → gone, ignored count 1; restore → back
	key := out.Items[0].Key
	rec = doRequest(h, http.MethodPost, "/api/duplicates/dismiss", `{"kind":"works","key":"`+key+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("dismiss = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/duplicates/works", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Items) != 0 || out.Ignored != 1 {
		t.Fatalf("after dismiss = %+v", out)
	}
	rec = doRequest(h, http.MethodDelete, "/api/duplicates/dismiss?kind=works", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("restore = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/duplicates/works", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Items) != 1 {
		t.Fatalf("after restore = %+v", out)
	}
}

func TestWorkCategoryFilter(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-26T00:00:00Z"
	libRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('影视','mixed','local',?,?)`, t.TempDir(), now)
	libID, _ := libRes.LastInsertId()
	wMovie := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','国产片',?,?)`, now, now)
	wAnime := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','动画片',?,?)`, now, now)
	if _, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 10, '国内电影/a.mp4', 'a.mp4', 'matched', 1, ?)`, libID, wMovie, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 10, '动漫/b.mp4', 'b.mp4', 'matched', 1, ?)`, libID, wAnime, now); err != nil {
		t.Fatal(err)
	}
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/works?library="+strconv.FormatInt(libID, 10)+"&category=%E5%9B%BD%E5%86%85%E7%94%B5%E5%BD%B1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("category works = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Total int `json:"total"`
		Items []struct {
			Title string `json:"title"`
		} `json:"items"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Total != 1 || len(out.Items) != 1 || out.Items[0].Title != "国产片" {
		t.Fatalf("category filter = %+v", out)
	}
}

func TestPatchWorkCastAndCreatePerson(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-26T00:00:00Z"
	w := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav','T',?,?)`, now, now)
	other := mustInsert(t, db, `INSERT INTO person (name, normalized_name, kind, category, updated_at, created_at) VALUES ('旧演员','旧演员','jav_performer','japanese_adult',?,?)`, now, now)
	if _, err := db.Exec(`INSERT INTO work_person (work_id, person_id, role) VALUES (?, ?, 'actress')`, w, other); err != nil {
		t.Fatal(err)
	}
	// director role must survive cast replacement
	director := mustInsert(t, db, `INSERT INTO person (name, normalized_name, kind, updated_at, created_at) VALUES ('导演甲','导演甲','person',?,?)`, now, now)
	if _, err := db.Exec(`INSERT INTO work_person (work_id, person_id, role) VALUES (?, ?, 'director')`, w, director); err != nil {
		t.Fatal(err)
	}
	h := s.routes()
	rec := doRequest(h, http.MethodPost, "/api/persons", `{"name":"新演员","category":"japanese_adult"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"existing":false`) {
		t.Fatalf("create person = %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Person struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"person"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	// creating the same name again returns the existing person
	rec = doRequest(h, http.MethodPost, "/api/persons", `{"name":"新演员"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"existing":true`) {
		t.Fatalf("create duplicate person = %d %s", rec.Code, rec.Body.String())
	}
	// search finds it
	rec = doRequest(h, http.MethodGet, "/api/persons?q=%E6%96%B0%E6%BC%94%E5%91%98", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"新演员"`) {
		t.Fatalf("search persons = %d %s", rec.Code, rec.Body.String())
	}
	// patch cast
	rec = doRequest(h, http.MethodPatch, "/api/works/"+strconv.FormatInt(w, 10), `{"person_ids":[`+strconv.FormatInt(created.Person.ID, 10)+`]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"persons"`) {
		t.Fatalf("patch cast = %d %s", rec.Code, rec.Body.String())
	}
	var castCount, directorCount int
	_ = db.QueryRow(`SELECT COUNT(*) FROM work_person WHERE work_id = ? AND role IN ('actor','actress')`, w).Scan(&castCount)
	_ = db.QueryRow(`SELECT COUNT(*) FROM work_person WHERE work_id = ? AND role = 'director'`, w).Scan(&directorCount)
	if castCount != 1 || directorCount != 1 {
		t.Fatalf("cast=%d director=%d", castCount, directorCount)
	}
	var owners string
	_ = db.QueryRow(`SELECT field_owners FROM work WHERE id = ?`, w).Scan(&owners)
	if !strings.Contains(owners, `"persons":"user"`) {
		t.Fatalf("field owners = %s", owners)
	}
}

func TestUILibraryFilterPrefs(t *testing.T) {
	s, _ := newTestServer(t)
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/ui/library-filter", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"configured":false`) {
		t.Fatalf("get prefs = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodPut, "/api/ui/library-filter", `{"disabled":[2,3,3,-1]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `[2,3]`) {
		t.Fatalf("put prefs = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/ui/library-filter", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"configured":true`) || !strings.Contains(rec.Body.String(), `[2,3]`) {
		t.Fatalf("get saved prefs = %d %s", rec.Code, rec.Body.String())
	}
}

func TestStreamStatsLocalFile(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-26T00:00:00Z"
	libRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('J','jav','local',?,?)`, t.TempDir(), now)
	libID, _ := libRes.LastInsertId()
	mfRes, _ := db.Exec(`INSERT INTO media_file (library_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, 'video', 10, 'a.mp4', 'a.mp4', 'matched', 1, ?)`, libID, now)
	id, _ := mfRes.LastInsertId()
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(id, 10)+"/stream-stats", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"is_115":false`) {
		t.Fatalf("stream stats = %d %s", rec.Code, rec.Body.String())
	}
}
