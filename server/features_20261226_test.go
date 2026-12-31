package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/scrape"
)

func TestDuplicateMediaListAndResolve(t *testing.T) {
	s, db := newTestServer(t)
	root := t.TempDir()
	now := model.Now()
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('D','jav','local',?,?)`, root, now)
	work := mustInsert(t, db, `INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav','W','ABC-001',?,?)`, now, now)
	paths := []string{"a/one.mp4", "b/two.mp4"}
	var ids []int64
	for _, rel := range paths {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("same bytes"), 0o644); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, sha1, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 'SAMESHA', 10, ?, ?, 'matched', 1, ?)`, lib, work, rel, filepath.Base(rel), now))
	}
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/duplicates/media", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list duplicates = %d %s", rec.Code, rec.Body.String())
	}
	var listing struct {
		TotalGroups int64 `json:"total_groups"`
		Items       []struct {
			Sha1  string `json:"sha1"`
			Count int    `json:"count"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listing); err != nil {
		t.Fatal(err)
	}
	if listing.TotalGroups != 1 || len(listing.Items) != 1 || listing.Items[0].Count != 2 || listing.Items[0].Sha1 != "SAMESHA" {
		t.Fatalf("unexpected duplicate listing: %s", rec.Body.String())
	}
	body := `{"keep_file_id":` + strconv.FormatInt(ids[0], 10) + `,"delete_file_ids":[` + strconv.FormatInt(ids[1], 10) + `]}`
	rec = doRequest(h, http.MethodPost, "/api/duplicates/media/resolve", body)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"deleted":1`) {
		t.Fatalf("resolve = %d %s", rec.Code, rec.Body.String())
	}
	var valid int
	if err := db.QueryRow(`SELECT valid FROM media_file WHERE id=?`, ids[1]).Scan(&valid); err != nil {
		t.Fatal(err)
	}
	if valid != 0 {
		t.Fatalf("deleted file valid = %d", valid)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(paths[1]))); !os.IsNotExist(err) {
		t.Fatalf("deleted file still exists: %v", err)
	}
	// rejecting a file with a different hash
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, sha1, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 'OTHER', 10, 'c/three.mp4', 'three.mp4', 'matched', 1, ?)`, lib, work, now)
	var other int64
	_ = db.QueryRow(`SELECT id FROM media_file WHERE sha1='OTHER'`).Scan(&other)
	rec = doRequest(h, http.MethodPost, "/api/duplicates/media/resolve", `{"keep_file_id":`+strconv.FormatInt(ids[0], 10)+`,"delete_file_ids":[`+strconv.FormatInt(other, 10)+`]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":false`) {
		t.Fatalf("mismatched resolve = %d %s", rec.Code, rec.Body.String())
	}
}

func TestPersonCategoryAndAgentEndpoints(t *testing.T) {
	s, db := newTestServer(t)
	now := model.Now()
	p := mustInsert(t, db, `INSERT INTO person (name, normalized_name, kind, updated_at, created_at) VALUES ('P','p','jav_performer',?,?)`, now, now)
	s.backfillPersonCategories(t.Context())
	var cat string
	if err := db.QueryRow(`SELECT category FROM person WHERE id=?`, p).Scan(&cat); err != nil {
		t.Fatal(err)
	}
	if cat != "japanese_adult" {
		t.Fatalf("backfilled category = %q", cat)
	}
	h := s.routes()
	rec := doRequest(h, http.MethodPatch, "/api/persons/"+strconv.FormatInt(p, 10), `{"category":"western"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"category":"western"`) {
		t.Fatalf("patch person = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/persons?category=western", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"categories"`) || !strings.Contains(rec.Body.String(), `"western":1`) {
		t.Fatalf("list persons category = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/agent/v1/manifest", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"duplicates.media.resolve"`) || !strings.Contains(rec.Body.String(), `"works.batch"`) {
		t.Fatalf("agent manifest = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/agent/v1/state", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"counts"`) || !strings.Contains(rec.Body.String(), `"duplicate_groups"`) {
		t.Fatalf("agent state = %d %s", rec.Code, rec.Body.String())
	}
}

func TestBackfillImageDimensionsAndCoverShape(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	now := model.Now()
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('L','jav','local',?,?)`, t.TempDir(), now)
	work := mustInsert(t, db, `INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav','W','X-1',?,?)`, now, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 10, 'a.mp4', 'a.mp4', 'matched', 1, ?)`, lib, work, now)
	img := image.NewRGBA(image.Rect(0, 0, 300, 200))
	img.Set(0, 0, color.RGBA{R: 200, G: 10, B: 10, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	rel := "images/work_x/poster.jpg"
	full := filepath.Join(s.dataDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	imgID := mustInsert(t, db, `INSERT INTO image (kind, work_id, path, created_at) VALUES ('poster', ?, ?, ?)`, work, rel, now)
	s.backfillImageDimensions(t.Context())
	var w, h int64
	if err := db.QueryRow(`SELECT width, height FROM image WHERE id=?`, imgID).Scan(&w, &h); err != nil {
		t.Fatal(err)
	}
	if w != 300 || h != 200 {
		t.Fatalf("backfilled dims = %dx%d", w, h)
	}
	hrec := s.routes()
	rec := doRequest(hrec, http.MethodGet, "/api/works/"+strconv.FormatInt(work, 10), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"cover_shape":"landscape"`) {
		t.Fatalf("work cover shape = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(hrec, http.MethodGet, "/api/works?library="+strconv.FormatInt(lib, 10), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"cover_shape":"landscape"`) {
		t.Fatalf("list cover shape = %d %s", rec.Code, rec.Body.String())
	}
	// A portrait poster on a jav work wins over the kind fallback (e.g. FC2).
	work2 := mustInsert(t, db, `INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav','W2','X-2',?,?)`, now, now)
	img2 := image.NewRGBA(image.Rect(0, 0, 150, 200))
	var buf2 bytes.Buffer
	if err := jpeg.Encode(&buf2, img2, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	rel2 := "images/work_x/poster2.jpg"
	full2 := filepath.Join(s.dataDir, filepath.FromSlash(rel2))
	if err := os.MkdirAll(filepath.Dir(full2), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full2, buf2.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	imgID2 := mustInsert(t, db, `INSERT INTO image (kind, work_id, path, created_at) VALUES ('poster', ?, ?, ?)`, work2, rel2, now)
	s.backfillImageDimensions(t.Context())
	var w2, h2 int64
	if err := db.QueryRow(`SELECT width, height FROM image WHERE id=?`, imgID2).Scan(&w2, &h2); err != nil || w2 != 150 || h2 != 200 {
		t.Fatalf("portrait dims = %dx%d err=%v", w2, h2, err)
	}
	rec = doRequest(hrec, http.MethodGet, "/api/works/"+strconv.FormatInt(work2, 10), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"cover_shape":"portrait"`) {
		t.Fatalf("detail portrait shape = %d %s", rec.Code, rec.Body.String())
	}
}

func TestAvatarUploadMultipart(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	now := model.Now()
	p := mustInsert(t, db, `INSERT INTO person (name, normalized_name, kind, updated_at, created_at) VALUES ('Up','up','person',?,?)`, now, now)
	img := image.NewRGBA(image.Rect(0, 0, 120, 160))
	img.Set(0, 0, color.RGBA{R: 20, G: 120, B: 220, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "custom.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(buf.Bytes()); err != nil {
		t.Fatal(err)
	}
	_ = mw.WriteField("crop", `{"x":0,"y":0,"w":1,"h":1}`)
	_ = mw.WriteField("source", "upload")
	mw.Close()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/persons/%d/avatar", p), &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"source":"upload"`) {
		t.Fatalf("multipart avatar = %d %s", rec.Code, rec.Body.String())
	}
	var imgID, overrideID, iw, ih int64
	if err := db.QueryRow(`SELECT image_id, image_override_id FROM person WHERE id=?`, p).Scan(&imgID, &overrideID); err != nil || imgID == 0 || overrideID != imgID {
		t.Fatalf("avatar refs: %d %d err=%v", imgID, overrideID, err)
	}
	if err := db.QueryRow(`SELECT width, height FROM image WHERE id=?`, imgID).Scan(&iw, &ih); err != nil || iw != 512 || ih != 512 {
		t.Fatalf("uploaded dims = %dx%d err=%v", iw, ih, err)
	}
}

func TestParseLibraryCSVNoneSentinel(t *testing.T) {
	if got := parseLibraryCSV("0"); len(got) != 1 || got[0] != 0 {
		t.Fatalf("none sentinel = %v", got)
	}
	if got := parseLibraryCSV("1,2"); len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Fatalf("csv = %v", got)
	}
	if got := parseLibraryCSV(""); len(got) != 0 {
		t.Fatalf("empty = %v", got)
	}
}

func TestScrapeLibraryWorkIDsIncludesSeries(t *testing.T) {
	_, db := newTestServer(t)
	now := model.Now()
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('影视','mixed','115','root',?)`, now)
	otherLib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('J','jav','115','root2',?)`, now)

	// A movie owns a media_file directly.
	movie := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','电影',?,?)`, now, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','电影.mp4','欧美电影/电影.mp4',0,1,?)`, lib, movie, now)
	// A series carries no media_file of its own; its episodes do.
	series := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('series','剧集',?,?)`, now, now)
	season := mustInsert(t, db, `INSERT INTO season (series_id, season_number) VALUES (?, 1)`, series)
	ep := mustInsert(t, db, `INSERT INTO work (kind, title, series_id, season_id, episode_number, created_at, updated_at) VALUES ('episode','第1集',?,?,1,?,?)`, series, season, now, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','S01E01.mkv','欧美剧集/剧集/S01E01.mkv',0,1,?)`, lib, ep, now)
	// A series in another library must not leak into this library's scrape.
	otherSeries := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('series','别的剧',?,?)`, now, now)
	otherSeason := mustInsert(t, db, `INSERT INTO season (series_id, season_number) VALUES (?, 1)`, otherSeries)
	otherEp := mustInsert(t, db, `INSERT INTO work (kind, title, series_id, season_id, episode_number, created_at, updated_at) VALUES ('episode','第1集',?,?,1,?,?)`, otherSeries, otherSeason, now, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','x.mkv','x/x.mkv',0,1,?)`, otherLib, otherEp, now)

	ids, err := scrapeLibraryWorkIDs(context.Background(), db, lib, "", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != movie || ids[1] != series {
		t.Fatalf("all ids = %v (movie=%d series=%d)", ids, movie, series)
	}
	ids, err = scrapeLibraryWorkIDs(context.Background(), db, lib, "series", false, 0)
	if err != nil || len(ids) != 1 || ids[0] != series {
		t.Fatalf("series kind ids = %v err=%v", ids, err)
	}
	// unchanged series with an ok scrape record are skipped unless all=true.
	mustInsert(t, db, `INSERT INTO scrape_record (work_id, source, status, scraped_at) VALUES (?,'tmdb','ok',?)`, series, now)
	ids, err = scrapeLibraryWorkIDs(context.Background(), db, lib, "", true, 0)
	if err != nil || len(ids) != 1 || ids[0] != movie {
		t.Fatalf("unscraped ids = %v err=%v", ids, err)
	}
	ids, err = scrapeLibraryWorkIDs(context.Background(), db, lib, "", false, 1)
	if err != nil || len(ids) != 1 || ids[0] != movie {
		t.Fatalf("limited ids = %v err=%v", ids, err)
	}
}

type manualFakeTMDB struct{ lastQuery scrape.Query }

func (f *manualFakeTMDB) Name() string          { return "tmdb" }
func (f *manualFakeTMDB) Policy() scrape.Policy { return scrape.Policy{MaxRequests: 8} }
func (f *manualFakeTMDB) Search(_ context.Context, q scrape.Query) ([]scrape.Candidate, error) {
	f.lastQuery = q
	return []scrape.Candidate{{
		Source: "tmdb", ID: "tv:70523", Title: "暗黑", Year: 2017,
		Overview: "剧集简介", PosterURL: "https://image.tmdb.org/t/p/w342/x.jpg",
	}}, nil
}
func (f *manualFakeTMDB) Fetch(_ context.Context, c scrape.Candidate) (*scrape.Draft, error) {
	return &scrape.Draft{Source: "tmdb", SourceID: c.ID, TMDBID: c.ID, Title: "暗黑", ReleaseDate: "2017-12-01"}, nil
}

func TestScrapeManualSearchAndCandidate(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	now := model.Now()
	workID := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('series','E',?,?)`, now, now)
	src := &manualFakeTMDB{}
	s.scrapeService().SetSource(src)
	h := s.routes()

	rec := doRequest(h, http.MethodPost, "/api/works/"+itoa(workID)+"/scrape/search", `{"query":" 暗黑 "}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("search http = %d %s", rec.Code, rec.Body.String())
	}
	if src.lastQuery.Title != "暗黑" || src.lastQuery.Year != 0 || src.lastQuery.Kind != scrape.KindSeries {
		t.Fatalf("search query = %+v", src.lastQuery)
	}
	var out struct {
		Items []struct {
			Source    string `json:"source"`
			ID        string `json:"id"`
			Title     string `json:"title"`
			Year      int    `json:"year"`
			Overview  string `json:"overview"`
			PosterURL string `json:"poster_url"`
		} `json:"items"`
		Sources []struct {
			Source string `json:"source"`
			Status string `json:"status"`
		} `json:"sources"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 1 || out.Items[0].Source != "tmdb" || out.Items[0].ID != "tv:70523" ||
		out.Items[0].Title != "暗黑" || out.Items[0].Year != 2017 || out.Items[0].PosterURL == "" {
		t.Fatalf("search items = %+v", out.Items)
	}
	if len(out.Sources) != 1 || out.Sources[0].Source != "tmdb" || out.Sources[0].Status != "ok" {
		t.Fatalf("search sources = %+v", out.Sources)
	}

	rec = doRequest(h, http.MethodPost, "/api/works/"+itoa(workID)+"/scrape/candidate", `{"source":"tmdb","id":"tv:70523"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("candidate http = %d %s", rec.Code, rec.Body.String())
	}
	var title, tmdbID string
	_ = db.QueryRow(`SELECT title, COALESCE(tmdb_id,'') FROM work WHERE id=?`, workID).Scan(&title, &tmdbID)
	if title != "暗黑" || tmdbID != "tv:70523" {
		t.Fatalf("work after candidate = title %q tmdb %q", title, tmdbID)
	}

	if rec = doRequest(h, http.MethodPost, "/api/works/"+itoa(workID)+"/scrape/search", `{"query":" "}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty query = %d", rec.Code)
	}
	if rec = doRequest(h, http.MethodPost, "/api/works/"+itoa(workID)+"/scrape/candidate", `{"source":"nope","id":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown source = %d", rec.Code)
	}
	if rec = doRequest(h, http.MethodPost, "/api/works/"+itoa(workID)+"/scrape/candidate", `{"source":"tmdb","id":""}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty candidate = %d", rec.Code)
	}
	javID := mustInsert(t, db, `INSERT INTO work (kind, title, release_family, jav_number, created_at, updated_at) VALUES ('jav','W','western','ABC-001',?,?)`, now, now)
	if rec = doRequest(h, http.MethodPost, "/api/works/"+itoa(javID)+"/scrape/search", `{"query":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("unsupported jav search = %d", rec.Code)
	}
	if rec = doRequest(h, http.MethodPost, "/api/works/999999/scrape/search", `{"query":"x"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown work = %d", rec.Code)
	}
}
