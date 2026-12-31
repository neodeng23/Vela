package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/neodeng23/Vela/core/model"
)

func TestWorkScrapablePATCHAndScrapeExclusion(t *testing.T) {
	s, db := newTestServer(t)
	now := model.Now()
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('J','jav','115','root',?)`, now)
	work := mustInsert(t, db, `INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav','W','ABC-001',?,?)`, now, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','abc.mp4','a/abc.mp4',0,1,?)`, lib, work, now)
	h := s.routes()
	path := "/api/works/" + strconv.FormatInt(work, 10)

	rec := doRequest(h, http.MethodPatch, path, `{"scrapable":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch scrapable=false = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, path, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get work = %d %s", rec.Code, rec.Body.String())
	}
	var detail struct {
		Scrapable int `json:"scrapable"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Scrapable != 0 {
		t.Fatalf("scrapable after disable = %d, want 0", detail.Scrapable)
	}
	// A disabled work is skipped by library-level scrape (both incremental and all=true).
	for _, all := range []bool{false, true} {
		ids, err := scrapeLibraryWorkIDs(context.Background(), db, lib, "", !all, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(ids) != 0 {
			t.Fatalf("all=%v: scrape ids = %v, want none while scrapable=0", all, ids)
		}
	}

	rec = doRequest(h, http.MethodPatch, path, `{"scrapable":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch scrapable=true = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, path, "")
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.Scrapable != 1 {
		t.Fatalf("scrapable after enable = %d, want 1", detail.Scrapable)
	}
	ids, err := scrapeLibraryWorkIDs(context.Background(), db, lib, "", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != work {
		t.Fatalf("scrape ids after enable = %v, want [%d]", ids, work)
	}
}

func TestFolderScrapableBulk(t *testing.T) {
	s, db := newTestServer(t)
	now := model.Now()
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('影视','mixed','115','root',?)`, now)

	movieA := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','电影A',?,?)`, now, now)
	season := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('series','剧集',?,?)`, now, now)
	mustInsert(t, db, `INSERT INTO season (series_id, season_number) VALUES (?, 1)`, season)
	seasonID := mustInsert(t, db, `SELECT id FROM season WHERE series_id = ?`, season)
	ep := mustInsert(t, db, `INSERT INTO work (kind, title, series_id, season_id, episode_number, created_at, updated_at) VALUES ('episode','第1集',?,?,1,?,?)`, season, seasonID, now, now)
	movieB := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','电影B',?,?)`, now, now)

	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','电影A.mp4','A/电影A.mp4',0,1,?)`, lib, movieA, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','S01E01.mkv','A/剧集/S01E01.mkv',0,1,?)`, lib, ep, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','电影B.mp4','B/电影B.mp4',0,1,?)`, lib, movieB, now)

	h := s.routes()
	rec := doRequest(h, http.MethodPost, "/api/libraries/"+strconv.FormatInt(lib, 10)+"/folder-scrapable", `{"path":"A","scrapable":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("folder-scrapable disable = %d %s", rec.Code, rec.Body.String())
	}
	var res struct {
		OK    bool  `json:"ok"`
		Works int64 `json:"works"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	// A/ 电影 + 剧集（含其分集）+ 剧集本体 = 3 rows touched (movieA, ep, series).
	if !res.OK || res.Works != 3 {
		t.Fatalf("folder disable result = %+v, want works=3", res)
	}
	scrapableOf := func(id int64) int {
		var v int
		if err := db.QueryRow(`SELECT scrapable FROM work WHERE id = ?`, id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if scrapableOf(movieA) != 0 || scrapableOf(season) != 0 || scrapableOf(ep) != 0 || scrapableOf(movieB) != 1 {
		t.Fatalf("after disable: A=%d series=%d ep=%d B=%d", scrapableOf(movieA), scrapableOf(season), scrapableOf(ep), scrapableOf(movieB))
	}
	// Library scrape now excludes A's works (both movies and the series).
	ids, err := scrapeLibraryWorkIDs(context.Background(), db, lib, "", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != movieB {
		t.Fatalf("scrape ids after disable = %v, want [%d]", ids, movieB)
	}

	// Folder listing reports the unscrapable count per subfolder.
	rec = doRequest(h, http.MethodGet, "/api/libraries/"+strconv.FormatInt(lib, 10)+"/folders", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("folders = %d %s", rec.Code, rec.Body.String())
	}
	var listing struct {
		Dirs []struct {
			Name             string `json:"name"`
			WorkCount        int    `json:"work_count"`
			UnscrapableCount int    `json:"unscrapable_count"`
		} `json:"dirs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listing); err != nil {
		t.Fatal(err)
	}
	byName := map[string]int{}
	for _, d := range listing.Dirs {
		byName[d.Name] = d.UnscrapableCount
	}
	if len(listing.Dirs) != 2 || byName["A"] == 0 || byName["B"] != 0 {
		t.Fatalf("dirs unscrapable counts = %+v (%s)", byName, rec.Body.String())
	}

	// The bulk action is one-shot: the same call with scrapable=true turns all back on.
	rec = doRequest(h, http.MethodPost, "/api/libraries/"+strconv.FormatInt(lib, 10)+"/folder-scrapable", `{"path":"A","scrapable":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("folder-scrapable enable = %d %s", rec.Code, rec.Body.String())
	}
	if scrapableOf(movieA) != 1 || scrapableOf(season) != 1 || scrapableOf(ep) != 1 {
		t.Fatalf("after enable: A=%d series=%d ep=%d", scrapableOf(movieA), scrapableOf(season), scrapableOf(ep))
	}
	rec = doRequest(h, http.MethodPost, "/api/libraries/"+strconv.FormatInt(lib, 10)+"/folder-scrapable", `{"path":"A"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing scrapable = %d, want 400", rec.Code)
	}
}
