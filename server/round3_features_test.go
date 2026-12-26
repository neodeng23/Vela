package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestWorkTagMutationAndTagLibraryFilter(t *testing.T) {
	s, db := newTestServer(t)
	root := t.TempDir()
	now := "2026-12-26T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('J','jav','local',?,?)`, root, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	wRes, _ := db.Exec(`INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav','T','ABC-001',?,?)`, now, now)
	workID, _ := wRes.LastInsertId()
	if _, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at)
	                      VALUES (?, ?, 'video', 5, 'ABC-001.mp4', 'ABC-001.mp4', 'matched', 1, ?)`, libID, workID, now); err != nil {
		t.Fatal(err)
	}
	h := s.routes()
	wid := strconv.FormatInt(workID, 10)

	// add creates the tag on first use
	rec := doRequest(h, http.MethodPost, "/api/works/"+wid+"/tags", `{"operation":"add","tag":"无码破解"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("add tag = %d %s", rec.Code, rec.Body.String())
	}
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM work_tag wt JOIN tag t ON t.id = wt.tag_id WHERE wt.work_id = ? AND t.name = '无码破解'`, workID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("work_tag after add = %d err=%v", n, err)
	}
	// idempotent
	rec = doRequest(h, http.MethodPost, "/api/works/"+wid+"/tags", `{"operation":"add","tag":"无码破解"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("add tag again = %d", rec.Code)
	}
	// tag list scoped to library includes it
	rec = doRequest(h, http.MethodGet, "/api/tags?library="+strconv.FormatInt(libID, 10), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "无码破解") {
		t.Fatalf("tags?library = %d %s", rec.Code, rec.Body.String())
	}
	// remove
	rec = doRequest(h, http.MethodPost, "/api/works/"+wid+"/tags", `{"operation":"remove","tag":"无码破解"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("remove tag = %d %s", rec.Code, rec.Body.String())
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM work_tag wt JOIN tag t ON t.id = wt.tag_id WHERE wt.work_id = ? AND t.name = '无码破解'`, workID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("work_tag after remove = %d err=%v", n, err)
	}
	// removing an unknown tag is a no-op; bad op rejected
	rec = doRequest(h, http.MethodPost, "/api/works/"+wid+"/tags", `{"operation":"remove","tag":"不存在"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("remove missing tag = %d", rec.Code)
	}
	rec = doRequest(h, http.MethodPost, "/api/works/"+wid+"/tags", `{"operation":"toggle","tag":"x"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad operation = %d", rec.Code)
	}
}

func TestListWorksSortsAndSeededRandom(t *testing.T) {
	s, db := newTestServer(t)
	root := t.TempDir()
	libRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('J','jav','local',?,'2026-12-26T00:00:00Z')`, root)
	libID, _ := libRes.LastInsertId()
	seed := []struct {
		title, num, created, release string
		dur, climax                  int64
	}{
		{"A", "AAA-001", "2026-12-01T00:00:00Z", "2020-01-01", 100, 3},
		{"B", "BBB-002", "2026-12-03T00:00:00Z", "2022-05-05", 300, 0},
		{"C", "CCC-003", "2026-12-02T00:00:00Z", "2021-03-03", 200, 5},
	}
	for _, w := range seed {
		res, err := db.Exec(`INSERT INTO work (kind, title, jav_number, created_at, updated_at, duration_sec, release_date, climax_count) VALUES ('jav',?,?,?,?,?,?,?)`,
			w.title, w.num, w.created, w.created, w.dur, w.release, w.climax)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		if _, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at)
		                      VALUES (?, ?, 'video', 5, ?, ?, 'matched', 1, ?)`, libID, id, w.num+".mp4", w.num+".mp4", w.created); err != nil {
			t.Fatal(err)
		}
	}
	h := s.routes()
	order := func(query string) []string {
		rec := doRequest(h, http.MethodGet, "/api/works?library="+strconv.FormatInt(libID, 10)+"&"+query, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("list %s = %d %s", query, rec.Code, rec.Body.String())
		}
		var out struct {
			Items []struct {
				Title string `json:"title"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		titles := make([]string, len(out.Items))
		for i, it := range out.Items {
			titles[i] = it.Title
		}
		return titles
	}
	if got := strings.Join(order("sort=added"), ""); got != "BCA" {
		t.Fatalf("sort=added = %s", got)
	}
	if got := strings.Join(order("sort=release"), ""); got != "BCA" {
		t.Fatalf("sort=release = %s", got)
	}
	if got := strings.Join(order("sort=duration"), ""); got != "BCA" {
		t.Fatalf("sort=duration = %s", got)
	}
	if got := strings.Join(order("sort=climax"), ""); got != "CAB" {
		t.Fatalf("sort=climax = %s", got)
	}
	r1 := strings.Join(order("sort=random&seed=7"), "")
	if r1 != strings.Join(order("sort=random&seed=7"), "") {
		t.Fatal("seeded random order must be stable")
	}
	if r1 != strings.Join(order("sort=random&seed=7&page=1"), "") {
		t.Fatal("seeded random order must be stable across identical requests")
	}
	diff := false
	for _, sd := range []string{"11", "13", "17", "19", "23"} {
		if strings.Join(order("sort=random&seed="+sd), "") != r1 {
			diff = true
			break
		}
	}
	if !diff {
		t.Fatalf("different seeds produced identical order: %s", r1)
	}
}

func TestWorkDetailLibraryKindAndSubtitleBurnInPlan(t *testing.T) {
	s, db := newTestServer(t)
	root := t.TempDir()
	now := "2026-12-26T00:00:00Z"
	libRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('影视','mixed','local',?,?)`, root, now)
	libID, _ := libRes.LastInsertId()
	wRes, _ := db.Exec(`INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','Prometheus',?,?)`, now, now)
	workID, _ := wRes.LastInsertId()
	fRes, _ := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, container, video_codec, audio_codec, width, height, duration_sec, valid, created_at)
	                    VALUES (?, ?, 'video', 5, 'p.mkv', 'p.mkv', 'matched', 'mkv', 'hevc', 'dts', 1920, 800, 600, 1, ?)`, libID, workID, now)
	fileID, _ := fRes.LastInsertId()
	if _, err := db.Exec(`INSERT INTO media_stream (media_file_id, "index", kind, codec, language, title) VALUES (?, 5, 'subtitle', 'hdmv_pgs_subtitle', 'chi', 'Chs/SUP')`, fileID); err != nil {
		t.Fatal(err)
	}
	h := s.routes()

	rec := doRequest(h, http.MethodGet, "/api/works/"+strconv.FormatInt(workID, 10), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"library_kind":"mixed"`) {
		t.Fatalf("work detail = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fileID, 10)+"/tracks", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"bitmap":true`) || !strings.Contains(rec.Body.String(), `"burnable":true`) {
		t.Fatalf("tracks = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fileID, 10)+"/plan?sub=5", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("plan sub = %d %s", rec.Code, rec.Body.String())
	}
	var plan struct {
		Protocol string `json:"protocol"`
		Src      string `json:"src"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &plan)
	if plan.Protocol != "hls" || !strings.Contains(plan.Src, "s=5") {
		t.Fatalf("plan sub = %+v", plan)
	}
	rec = doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fileID, 10)+"/plan?sub=99", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("plan invalid sub = %d", rec.Code)
	}
	// HLS playlist forwards s= into segment URLs
	rec = doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fileID, 10)+"/hls/index.m3u8?s=5", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "seg_00000.ts?s=5") {
		t.Fatalf("hls playlist = %d %s", rec.Code, rec.Body.String())
	}
}
