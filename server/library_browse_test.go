package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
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
	if got := series.Seasons[0].Episodes[0].RelativePath; got != "国剧/国产剧集/E01.mp4" {
		t.Fatalf("episode relative_path = %q", got)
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
	if len(ep.Files) != 1 || ep.Files[0].LibraryName != "影视" || ep.Files[0].RelativePath != "国剧/国产剧集/E01.mp4" {
		t.Fatalf("episode file path = %+v", ep.Files)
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

func TestCloudEmbeddedSubtitlesChunkedAndThumbsDisabled(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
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
	if len(tr.Subtitles) != 1 || !tr.Subtitles[0].Convertible || !tr.Subtitles[0].Chunked || tr.Subtitles[0].URL == "" {
		t.Fatalf("115 embedded text subtitle should be chunk-convertible: %+v", tr.Subtitles)
	}
	if rec := doRequest(h, http.MethodGet, "/api/files/"+itoa(fid)+"/subtitles/emb-0.vtt", ""); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("whole-file embedded subtitle on 115 = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodGet, "/api/files/"+itoa(fid)+"/subtitles/emb-0.vtt?start=bad", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("chunk subtitle invalid start = %d %s", rec.Code, rec.Body.String())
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

func TestFolderCovers(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	now := "2026-12-26T00:00:00Z"
	libID := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('影视','mixed','115','root',?)`, now)
	movieID := mustInsert(t, db, `INSERT INTO work (kind, title, year, created_at, updated_at) VALUES ('movie','国产片',2024,?,?)`, now, now)
	otherID := mustInsert(t, db, `INSERT INTO work (kind, title, year, created_at, updated_at) VALUES ('movie','别的片',2024,?,?)`, now, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','国产片.mp4','国内电影/国产片.mp4',0,1,?)`, libID, movieID, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','别的片.mp4','欧美电影/别的片.mp4',0,1,?)`, libID, otherID, now)
	mustInsert(t, db, `INSERT INTO image (kind, work_id, path, width, height, created_at) VALUES ('poster', ?, 'posters/p1.jpg', 400, 600, ?)`, movieID, now)
	h := s.routes()
	base := "/api/libraries/" + itoa(libID)

	rec := doRequest(h, http.MethodGet, base+"/folders/media?path="+url.QueryEscape("国内电影"), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"work_id":`+itoa(movieID)) || !strings.Contains(rec.Body.String(), `/image/`) {
		t.Fatalf("candidates = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodPut, base+"/folder-cover", `{"path":"国内电影","work_id":`+itoa(movieID)+`}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("set work cover = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, base+"/folders", "")
	var folderRoot struct {
		Dirs []folderDirJSON `json:"dirs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &folderRoot); err != nil {
		t.Fatal(err)
	}
	var coverDir folderDirJSON
	for _, d := range folderRoot.Dirs {
		if d.Name == "国内电影" {
			coverDir = d
		}
	}
	if coverDir.CoverMode != "work" || !strings.HasPrefix(coverDir.Cover, "/image/") {
		t.Fatalf("work cover dir = %+v", coverDir)
	}
	// Work outside the folder is rejected.
	if rec := doRequest(h, http.MethodPut, base+"/folder-cover", `{"path":"国内电影","work_id":`+itoa(otherID)+`}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("work outside folder status = %d", rec.Code)
	}

	// Upload a custom PNG cover.
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("path", "国内电影")
	fw, _ := mw.CreateFormFile("file", "cover.png")
	_, _ = fw.Write(pngBuf.Bytes())
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, base+"/folder-cover", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("upload cover = %d %s", rr.Code, rr.Body.String())
	}
	rec = doRequest(h, http.MethodGet, base+"/folders", "")
	folderRoot.Dirs = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &folderRoot); err != nil {
		t.Fatal(err)
	}
	for _, d := range folderRoot.Dirs {
		if d.Name == "国内电影" {
			coverDir = d
		}
	}
	if coverDir.CoverMode != "custom" || !strings.Contains(coverDir.Cover, "/folder-cover/file?") {
		t.Fatalf("custom cover dir = %+v", coverDir)
	}
	imagePath := strings.TrimPrefix(coverDir.Cover, "http://")
	if !strings.HasPrefix(coverDir.Cover, "/") {
		t.Fatalf("cover url = %s", coverDir.Cover)
	}
	rec = doRequest(h, http.MethodGet, coverDir.Cover, "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || !bytes.Equal(rec.Body.Bytes(), pngBuf.Bytes()) {
		t.Fatalf("cover file = %d %s len=%d", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}
	_ = imagePath

	rec = doRequest(h, http.MethodDelete, base+"/folder-cover?path="+url.QueryEscape("国内电影"), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete cover = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, base+"/folders", "")
	folderRoot.Dirs = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &folderRoot)
	for _, d := range folderRoot.Dirs {
		if d.Name == "国内电影" && d.Cover != "" {
			t.Fatalf("cover not cleared: %+v", d)
		}
	}
	if rec := doRequest(h, http.MethodPut, base+"/folder-cover", `{"path":"../etc","work_id":`+itoa(movieID)+`}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("traversal status = %d", rec.Code)
	}
}

func TestParseWebVTTCues(t *testing.T) {
	raw := "WEBVTT\n\n00:00.166 --> 00:01.208\nline one\nline two\n\n00:04.291 --> 00:08.041\nsecond\n"
	cues := parseWebVTTCues(raw, 60)
	if len(cues) != 2 {
		t.Fatalf("cues = %+v", cues)
	}
	if cues[0].Start != 60.166 || cues[0].End != 61.208 || cues[0].Text != "line one\nline two" {
		t.Fatalf("cue0 = %+v", cues[0])
	}
	if cues[1].Start != 64.291 || cues[1].End != 68.041 || cues[1].Text != "second" {
		t.Fatalf("cue1 = %+v", cues[1])
	}
	if got := parseWebVTTCues("", 0); len(got) != 0 {
		t.Fatalf("empty = %+v", got)
	}
}
