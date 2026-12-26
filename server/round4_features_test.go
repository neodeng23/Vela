package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestLibrariesOrderMixedFirst(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-26T00:00:00Z"
	if _, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('J','jav','local','/tmp/j',?)`, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('影视','mixed','local','/tmp/m',?)`, now); err != nil {
		t.Fatal(err)
	}
	rec := doRequest(s.routes(), http.MethodGet, "/api/libraries", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("libraries = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Items []struct {
			Name string `json:"name"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 2 || out.Items[0].Name != "影视" {
		t.Fatalf("library order = %+v", out.Items)
	}
}

func TestListWorksOrderAndRatingSource(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-26T00:00:00Z"
	libRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('J','jav','local',?,?)`, t.TempDir(), now)
	libID, _ := libRes.LastInsertId()
	for i, w := range []struct {
		title, num, created, owners string
		rating                      float64
	}{
		{"A", "AAA-001", "2026-12-01T00:00:00Z", `{"critic_rating":"scrape:javdb"}`, 4.2},
		{"B", "BBB-002", "2026-12-03T00:00:00Z", `{"critic_rating":"scrape:tmdb"}`, 8.5},
	} {
		res, err := db.Exec(`INSERT INTO work (kind, title, jav_number, created_at, updated_at, critic_rating, field_owners) VALUES ('jav',?,?,?,?,?,?)`,
			w.title, w.num, w.created, w.created, w.rating, w.owners)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		if _, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', ?, ?, ?, 'matched', 1, ?)`,
			libID, id, 100+i, w.num+".mp4", w.num+".mp4", w.created); err != nil {
			t.Fatal(err)
		}
	}
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/works?library="+strconv.FormatInt(libID, 10)+"&sort=added&order=asc", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d", rec.Code)
	}
	var out struct {
		Items []struct {
			Title        string  `json:"title"`
			Rating       float64 `json:"rating"`
			RatingSource string  `json:"rating_source"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 2 || out.Items[0].Title != "A" || out.Items[1].Title != "B" {
		t.Fatalf("order asc = %+v", out.Items)
	}
	if out.Items[0].RatingSource != "scrape:javdb" || out.Items[1].RatingSource != "scrape:tmdb" {
		t.Fatalf("rating sources = %+v", out.Items)
	}
	rec = doRequest(h, http.MethodGet, "/api/works?library="+strconv.FormatInt(libID, 10)+"&sort=added&order=desc", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Items[0].Title != "B" {
		t.Fatalf("order desc = %+v", out.Items)
	}
}

func TestWorkDuplicateGroupsAndResolve(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-26T00:00:00Z"
	libRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('J','jav','local',?,?)`, t.TempDir(), now)
	libID, _ := libRes.LastInsertId()
	wRes, _ := db.Exec(`INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav','T','ABC-001',?,?)`, now, now)
	workID, _ := wRes.LastInsertId()
	f1, _ := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, sha1, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 1000, 'aaa', 'a/1.mp4', '1.mp4', 'matched', 1, ?)`, libID, workID, now)
	f2, _ := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, sha1, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 900, 'bbb', 'b/2.mp4', '2.mp4', 'matched', 1, ?)`, libID, workID, now)
	id1, _ := f1.LastInsertId()
	id2, _ := f2.LastInsertId()
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/duplicates/works", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("dup works = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Items []struct {
			Key    string `json:"key"`
			Reason string `json:"reason"`
			Count  int    `json:"count"`
		} `json:"items"`
		TotalGroups int `json:"total_groups"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.TotalGroups != 1 || out.Items[0].Reason != "same_work" || out.Items[0].Count != 2 {
		t.Fatalf("dup groups = %+v", out)
	}
	// a delete id outside the group fails without touching the file
	rec = doRequest(h, http.MethodPost, "/api/duplicates/works/resolve", `{"keep_file_id":`+strconv.FormatInt(id1, 10)+`,"delete_file_ids":[999999]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"failed":1`) {
		t.Fatalf("resolve bad = %d %s", rec.Code, rec.Body.String())
	}
	body := `{"keep_file_id":` + strconv.FormatInt(id1, 10) + `,"delete_file_ids":[` + strconv.FormatInt(id2, 10) + `]}`
	rec = doRequest(h, http.MethodPost, "/api/duplicates/works/resolve", body)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"deleted":1`) {
		t.Fatalf("resolve = %d %s", rec.Code, rec.Body.String())
	}
	var valid int
	if err := db.QueryRow(`SELECT valid FROM media_file WHERE id = ?`, id2).Scan(&valid); err != nil || valid != 0 {
		t.Fatalf("deleted file valid = %d err=%v", valid, err)
	}
}

func TestEmptyFolderCheckAndDeleteLocal(t *testing.T) {
	s, db := newTestServer(t)
	root := t.TempDir()
	now := "2026-12-26T00:00:00Z"
	if err := os.MkdirAll(filepath.Join(root, "a", "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "c"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "c", "f.mp4"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	libRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('J','jav','local',?,?)`, root, now)
	libID, _ := libRes.LastInsertId()
	h := s.routes()
	rec := doRequest(h, http.MethodPost, "/api/libraries/"+strconv.FormatInt(libID, 10)+"/empty-folders/check", "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("check = %d %s", rec.Code, rec.Body.String())
	}
	var acc struct {
		JobID int64 `json:"job_id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &acc)
	var jobRec *httptest.ResponseRecorder
	for i := 0; i < 100; i++ {
		jobRec = doRequest(h, http.MethodGet, "/api/jobs/"+strconv.FormatInt(acc.JobID, 10), "")
		if strings.Contains(jobRec.Body.String(), `"status":"done"`) {
			break
		}
		if strings.Contains(jobRec.Body.String(), `"status":"failed"`) {
			t.Fatalf("job failed: %s", jobRec.Body.String())
		}
	}
	var job struct {
		Detail struct {
			EmptyFolders []struct {
				Path  string `json:"path"`
				Depth int    `json:"depth"`
			} `json:"empty_folders"`
		} `json:"detail"`
	}
	if err := json.Unmarshal(jobRec.Body.Bytes(), &job); err != nil {
		t.Fatalf("job detail: %v (%s)", err, jobRec.Body.String())
	}
	if len(job.Detail.EmptyFolders) != 2 || job.Detail.EmptyFolders[0].Path != "a/b" || job.Detail.EmptyFolders[1].Path != "a" {
		t.Fatalf("empty folders = %+v", job.Detail.EmptyFolders)
	}
	rec = doRequest(h, http.MethodPost, "/api/libraries/"+strconv.FormatInt(libID, 10)+"/empty-folders/delete", `{"items":[{"path":"a/b"},{"path":"a"}]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"deleted"`) && !strings.Contains(rec.Body.String(), `"failed":0`) {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "a")); !os.IsNotExist(err) {
		t.Fatalf("empty dir still exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "c", "f.mp4")); err != nil {
		t.Fatalf("non-empty dir was touched: %v", err)
	}
}

func TestNativePlanSkipsTranscode(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-26T00:00:00Z"
	libRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('J','jav','local',?,?)`, t.TempDir(), now)
	libID, _ := libRes.LastInsertId()
	wRes, _ := db.Exec(`INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav','T',?,?)`, now, now)
	workID, _ := wRes.LastInsertId()
	fRes, _ := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, container, video_codec, audio_codec, pixel_format, width, height, has_bframes_no_ctts, duration_sec, valid, created_at)
	                    VALUES (?, ?, 'video', 5, 'p.mkv', 'p.mkv', 'matched', 'mkv', 'hevc', 'dts', 'yuv420p10le', 1920, 1080, 1, 600, 1, ?)`, libID, workID, now)
	fileID, _ := fRes.LastInsertId()
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fileID, 10)+"/plan?decode=hevc,hevc10", "")
	var p struct {
		Level    int    `json:"level"`
		Protocol string `json:"protocol"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if p.Protocol == "range" {
		t.Fatalf("web plan should not be direct: %+v", p)
	}
	rec = doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fileID, 10)+"/plan?native=1", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if p.Level != 1 || p.Protocol != "range" {
		t.Fatalf("native plan = %+v", p)
	}
}

func TestUserRatingFiveStars(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-26T00:00:00Z"
	wRes, _ := db.Exec(`INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','T',?,?)`, now, now)
	workID, _ := wRes.LastInsertId()
	h := s.routes()
	rec := doRequest(h, http.MethodPatch, "/api/works/"+strconv.FormatInt(workID, 10), `{"user_rating":6}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("rating 6 = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodPatch, "/api/works/"+strconv.FormatInt(workID, 10), `{"user_rating":4}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("rating 4 = %d %s", rec.Code, rec.Body.String())
	}
	var got int
	if err := db.QueryRow(`SELECT user_rating FROM work WHERE id = ?`, workID).Scan(&got); err != nil || got != 4 {
		t.Fatalf("stored rating = %d err=%v", got, err)
	}
}

func TestPersonAliasIdentityAfterMerge(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-26T00:00:00Z"
	aRes, _ := db.Exec(`INSERT INTO person (name, normalized_name, kind, category, updated_at, created_at) VALUES ('Main Name','mainname','person','japanese_adult',?,?)`, now, now)
	aID, _ := aRes.LastInsertId()
	bRes, _ := db.Exec(`INSERT INTO person (name, normalized_name, kind, category, updated_at, created_at) VALUES ('Old Name','oldname','person','japanese_adult',?,?)`, now, now)
	bID, _ := bRes.LastInsertId()
	h := s.routes()
	rec := doRequest(h, http.MethodPost, "/api/persons/merge", `{"source_id":`+strconv.FormatInt(bID, 10)+`,"target_id":`+strconv.FormatInt(aID, 10)+`}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("merge = %d %s", rec.Code, rec.Body.String())
	}
	// source name becomes an alias of the target; identity lookup resolves it
	got, err := s.q.GetPersonByIdentity(t.Context(), "oldname")
	if err != nil || got.ID != aID {
		t.Fatalf("identity lookup = %+v err=%v", got, err)
	}
	var aliasCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM person_alias WHERE person_id = ? AND normalized_alias = 'oldname'`, aID).Scan(&aliasCount); err != nil || aliasCount != 1 {
		t.Fatalf("alias rows = %d err=%v", aliasCount, err)
	}
}
