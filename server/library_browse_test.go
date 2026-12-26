package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"testing"
)

func TestLibraryCategoriesAndSeries(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-26T00:00:00Z"
	libID := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('影视','mixed','115','root',?)`, now)
	movieID := mustInsert(t, db, `INSERT INTO work (kind, title, year, created_at, updated_at) VALUES ('movie','国产片',2024,?,?)`, now, now)
	seriesID := mustInsert(t, db, `INSERT INTO work (kind, title, year, created_at, updated_at) VALUES ('series','国产剧集',2023,?,?)`, now, now)
	season1 := mustInsert(t, db, `INSERT INTO season (series_id, season_number) VALUES (?, 1)`, seriesID)
	season2 := mustInsert(t, db, `INSERT INTO season (series_id, season_number) VALUES (?, 2)`, seriesID)
	ep1 := mustInsert(t, db, `INSERT INTO work (kind, title, series_id, season_id, episode_number, created_at, updated_at) VALUES ('episode','第1集',?,?,1,?,?)`, seriesID, season1, now, now)
	ep2 := mustInsert(t, db, `INSERT INTO work (kind, title, series_id, season_id, episode_number, created_at, updated_at) VALUES ('episode','第2集',?,?,2,?,?)`, seriesID, season1, now, now)
	ep3 := mustInsert(t, db, `INSERT INTO work (kind, title, series_id, season_id, episode_number, created_at, updated_at) VALUES ('episode','第1集',?,?,1,?,?)`, seriesID, season2, now, now)
	mfMovie := mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','国产片.mp4','国内电影/国产片.mp4',0,1,?)`, libID, movieID, now)
	_ = mfMovie
	epFile := mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','E01.mp4','国剧/国产剧集/E01.mp4',0,1,?)`, libID, ep1, now)
	_ = epFile
	_ = ep2
	_ = ep3

	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/libraries/"+itoa(libID)+"/categories", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("categories status=%d body=%s", rec.Code, rec.Body.String())
	}
	var cats struct {
		Items []categoryJSON `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cats); err != nil {
		t.Fatalf("categories json: %v", err)
	}
	if len(cats.Items) != 2 {
		t.Fatalf("categories = %+v", cats.Items)
	}
	byPath := map[string]categoryJSON{}
	for _, c := range cats.Items {
		byPath[c.Path] = c
	}
	if c := byPath["国内电影"]; c.Label != "国产电影" || c.Kind != "movie" || c.WorkCount != 1 {
		t.Fatalf("movie category = %+v", c)
	}
	if c := byPath["国剧"]; c.Label != "国产电视剧" || c.Kind != "series" || c.WorkCount != 1 || c.EpisodeCount != 1 || c.SeriesCount != 1 {
		t.Fatalf("series category = %+v", c)
	}

	rec = doRequest(h, http.MethodGet, "/api/libraries/"+itoa(libID)+"/category?path="+url.QueryEscape("国剧"), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("category items status=%d body=%s", rec.Code, rec.Body.String())
	}
	var catItems struct {
		Category map[string]any    `json:"category"`
		Items    []json.RawMessage `json:"items"`
		Total    int               `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &catItems); err != nil {
		t.Fatalf("category items json: %v", err)
	}
	if catItems.Total != 1 || catItems.Category["label"] != "国产电视剧" {
		t.Fatalf("category items = %+v", catItems)
	}
	var seriesCard seriesCardJSON
	if err := json.Unmarshal(catItems.Items[0], &seriesCard); err != nil || seriesCard.ID != seriesID || seriesCard.Type != "series" {
		t.Fatalf("series card = %s err=%v", catItems.Items[0], err)
	}

	rec = doRequest(h, http.MethodGet, "/api/libraries/"+itoa(libID)+"/category?path="+url.QueryEscape("国内电影"), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("movie category status=%d body=%s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &catItems); err != nil {
		t.Fatalf("movie category json: %v", err)
	}
	if catItems.Total != 1 || catItems.Category["kind"] != "movie" {
		t.Fatalf("movie category items = %+v", catItems)
	}

	rec = doRequest(h, http.MethodGet, "/api/series/"+itoa(seriesID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("series status=%d body=%s", rec.Code, rec.Body.String())
	}
	var series seriesDetailJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &series); err != nil {
		t.Fatalf("series json: %v", err)
	}
	if series.Title != "国产剧集" || series.CategoryLabel != "国产电视剧" || series.EpisodeCount != 3 || len(series.Seasons) != 2 {
		t.Fatalf("series = %+v", series)
	}
	if series.Seasons[0].SeasonNumber != 1 || len(series.Seasons[0].Episodes) != 2 || series.Seasons[0].Episodes[0].FileID != epFile {
		t.Fatalf("series seasons = %+v", series.Seasons)
	}

	rec = doRequest(h, http.MethodGet, "/api/works/"+itoa(ep1), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("episode work status=%d", rec.Code)
	}
	var ep workDetailJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &ep); err != nil {
		t.Fatalf("episode json: %v", err)
	}
	if ep.SeriesID == nil || *ep.SeriesID != seriesID || ep.SeriesTitle != "国产剧集" || ep.SeasonNumber == nil || *ep.SeasonNumber != 1 || ep.EpisodeNumber == nil || *ep.EpisodeNumber != 1 {
		t.Fatalf("episode context = %+v", ep)
	}
	if ep.CategoryPath != "国剧" || ep.CategoryLabel != "国产电视剧" || ep.LibraryID != libID || ep.LibraryName != "影视" {
		t.Fatalf("episode category context = %+v", ep)
	}

	rec = doRequest(h, http.MethodGet, "/api/libraries/"+itoa(libID)+"/folders", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("folders status=%d body=%s", rec.Code, rec.Body.String())
	}
	var root struct {
		Dirs []folderDirJSON `json:"dirs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &root); err != nil || len(root.Dirs) != 2 {
		t.Fatalf("root folders = %s err=%v", rec.Body.String(), err)
	}
	rec = doRequest(h, http.MethodGet, "/api/libraries/"+itoa(libID)+"/folders?path="+url.QueryEscape("国剧"), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("folder sub status=%d", rec.Code)
	}
	var sub struct {
		Segments []folderSegmentJSON `json:"segments"`
		Dirs     []folderDirJSON     `json:"dirs"`
		Files    []folderFileJSON    `json:"files"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sub); err != nil || len(sub.Dirs) != 1 || sub.Dirs[0].Name != "国产剧集" || len(sub.Segments) != 1 {
		t.Fatalf("sub folder = %s err=%v", rec.Body.String(), err)
	}
	rec = doRequest(h, http.MethodGet, "/api/libraries/"+itoa(libID)+"/folders?path="+url.QueryEscape("国剧/国产剧集"), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("folder files status=%d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &sub); err != nil || len(sub.Files) != 1 || sub.Files[0].WorkID != ep1 || sub.Files[0].FileName != "E01.mp4" {
		t.Fatalf("folder files = %s err=%v", rec.Body.String(), err)
	}
	rec = doRequest(h, http.MethodGet, "/api/libraries/"+itoa(libID)+"/folders?path="+url.QueryEscape("../etc"), "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("traversal status=%d", rec.Code)
	}

	rec = doRequest(h, http.MethodGet, "/api/works?sort=random&limit=1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("random works status=%d", rec.Code)
	}
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

func TestCloudEmbeddedSubtitlesAndThumbsDisabled(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-26T00:00:00Z"
	libID := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('J','jav','115','root',?)`, now)
	wid := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','X',?,?)`, now, now)
	fid := mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, duration_sec, created_at)
VALUES (?, ?, 'video', 'x.mkv', 'a/x.mkv', 1000, 1, 60, ?)`, libID, wid, now)
	if _, err := db.Exec(`INSERT INTO media_stream (media_file_id, "index", kind, codec, language, is_default) VALUES (?, 0, 'subtitle', 'subrip', 'chi', 0)`, fid); err != nil {
		t.Fatal(err)
	}
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/files/"+itoa(fid)+"/tracks", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("tracks = %d %s", rec.Code, rec.Body.String())
	}
	var tr tracksJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &tr); err != nil {
		t.Fatal(err)
	}
	if len(tr.Subtitles) != 1 || tr.Subtitles[0].Convertible || tr.Subtitles[0].URL != "" {
		t.Fatalf("115 embedded subtitle should not be convertible: %+v", tr.Subtitles)
	}
	if rec := doRequest(h, http.MethodGet, "/api/files/"+itoa(fid)+"/subtitles/emb-0.vtt", ""); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("embedded subtitle on 115 = %d", rec.Code)
	}
	rec = doRequest(h, http.MethodGet, "/api/files/"+itoa(fid)+"/thumbs?generate=1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("thumbs = %d %s", rec.Code, rec.Body.String())
	}
	var tj struct {
		Generating bool `json:"generating"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tj); err != nil {
		t.Fatal(err)
	}
	if tj.Generating {
		t.Fatal("115 thumbs generation must not start")
	}
}
