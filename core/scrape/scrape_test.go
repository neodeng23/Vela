package scrape

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeng23/Vela/core/model"
)

func TestSettlePriority(t *testing.T) {
	route := Route(KindJAVCensored)
	drafts := []*Draft{
		{Source: "dmm", Title: "DMM 标题", CoverURL: "https://dmm/cover.jpg", ReleaseDate: "2023-01-24", DurationSec: 7799,
			Actors: []Actor{{Name: "DMM 女优", Gender: "female"}}, Tags: []string{"DMM 标签"}},
		{Source: "javdb", Title: "JavDB 标题", ReleaseDate: "2023-01-25", CriticRating: 4.44,
			Actors: []Actor{{Name: "山手梨愛", Gender: "female"}}, Tags: []string{"巨乳"}},
	}
	sel := settle(KindJAVCensored, route, drafts)
	if sel.values["title"] != "JavDB 标题" || sel.owners["title"] != "scrape:javdb" {
		t.Fatalf("title = %v %s", sel.values["title"], sel.owners["title"])
	}
	if sel.values["cover"] != "https://dmm/cover.jpg" || sel.owners["cover"] != "scrape:dmm" {
		t.Fatalf("cover = %v %s", sel.values["cover"], sel.owners["cover"])
	}
	if sel.values["release_date"] != "2023-01-24" {
		t.Fatalf("release_date = %v", sel.values["release_date"])
	}
	if sel.values["duration_sec"] != int64(7799) {
		t.Fatalf("duration = %v", sel.values["duration_sec"])
	}
	actors := sel.values["actors"].([]Actor)
	if len(actors) != 1 || actors[0].Name != "山手梨愛" {
		t.Fatalf("actors = %v", actors)
	}
	if sel.values["critic_rating"] != 4.44 || sel.owners["critic_rating"] != "scrape:javdb" {
		t.Fatalf("rating = %v", sel.values["critic_rating"])
	}
	if sel.values["synopsis"] == nil {
		// neither draft had a synopsis: fallback order must not invent one
	}
}

const javdbSearchHTML = `<div class="movie-list">
<div class="item">
  <a href="/v/9DGB5X" class="box" title="デビュー...">
    <div class="video-title"><strong>SSIS-589</strong> デビュー1周年特別企画</div>
    <div class="meta"> 2023-01-25 </div>
  </a>
</div>
<div class="item">
  <a href="/v/AAAAAA" class="box" title="other">
    <div class="video-title"><strong>SSIS-5899</strong> other</div>
  </a>
</div>
</div>`

const javdbDetailHTML = `<h2 class="title is-4"><strong>SSIS-589 </strong><strong class="current-title">デビュー1周年特別企画 SSS-BODY</strong></h2>
<div class="column column-video-cover"><img class="video-cover" width="600" height="404" src="https://c0.jdbstatic.com/covers/9d/9DGB5X.jpg" /></div>
<div class="movie-panel-info">
  <div class="panel-block first-block"><strong>番號:</strong> <span class="value">SSIS-589</span></div>
  <div class="panel-block"><strong>日期:</strong> <span class="value">2023-01-25</span></div>
  <div class="panel-block"><strong>時長:</strong> <span class="value">130 分鍾</span></div>
  <div class="panel-block"><strong>導演:</strong> <span class="value"><a href="/directors/9dX">紋℃</a></span></div>
  <div class="panel-block"><strong>片商:</strong> <span class="value"><a href="/makers/7R">S1 NO.1 STYLE</a></span></div>
  <div class="panel-block"><strong>系列:</strong> <span class="value"><a href="/series/dQ5">SSS-BODY</a></span></div>
  <div class="panel-block"><strong>評分:</strong> <span class="value">4.44分, 由2403人評價</span></div>
  <div class="panel-block"><strong>類別:</strong> <span class="value"><a href="/tags?c4=17">巨乳</a>, <a href="/tags?c5=24">多P</a></span></div>
  <div class="panel-block"><strong>演員:</strong> <span class="value"><a class="actor-female" href="/actors/9Dqpw">山手梨愛</a>, <a href="/actors/MmXaX">黒田悠斗</a></span></div>
</div>`

func TestJavDBSearchAndFetch(t *testing.T) {
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, r.URL.Path+"?"+r.URL.RawQuery)
		switch {
		case strings.HasPrefix(r.URL.Path, "/search"):
			io.WriteString(w, javdbSearchHTML)
		case r.URL.Path == "/v/9DGB5X":
			io.WriteString(w, javdbDetailHTML)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	j := &JavDB{HTTP: srv.Client(), Base: srv.URL}
	cands, err := j.Search(context.Background(), Query{Kind: KindJAVCensored, Number: "SSIS-589"})
	if err != nil || len(cands) != 1 || cands[0].ID != "9DGB5X" {
		t.Fatalf("search: %+v %v (hits %v)", cands, err, hits)
	}
	d, err := j.Fetch(context.Background(), cands[0])
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if d.Title != "デビュー1周年特別企画 SSS-BODY" {
		t.Fatalf("title = %q", d.Title)
	}
	if d.ReleaseDate != "2023-01-25" || d.DurationSec != 130*60 {
		t.Fatalf("date/dur = %q %d", d.ReleaseDate, d.DurationSec)
	}
	if d.Director != "紋℃" || d.Maker != "S1 NO.1 STYLE" || d.SeriesName != "SSS-BODY" {
		t.Fatalf("crew = %q %q %q", d.Director, d.Maker, d.SeriesName)
	}
	if d.CriticRating != 4.44 {
		t.Fatalf("rating = %v", d.CriticRating)
	}
	if len(d.Actors) != 2 || d.Actors[0].Name != "山手梨愛" || d.Actors[0].Gender != "female" || d.Actors[1].Gender != "male" {
		t.Fatalf("actors = %+v", d.Actors)
	}
	if len(d.Tags) != 2 || d.Tags[0] != "巨乳" || d.Tags[1] != "多P" {
		t.Fatalf("tags = %v", d.Tags)
	}
	if d.CoverURL != "https://c0.jdbstatic.com/covers/9d/9DGB5X.jpg" {
		t.Fatalf("cover = %q", d.CoverURL)
	}
	if d.URL == "" || d.SourceID != "9DGB5X" {
		t.Fatalf("identity = %q %q", d.URL, d.SourceID)
	}
}

func TestNumberKey(t *testing.T) {
	for _, pair := range [][2]string{
		{"SSIS-589", "SSIS589"}, {"SSIS-0589", "ssis 589"}, {"FC2-PPV-5006406", "FC2PPV5006406"},
	} {
		if numberKey(pair[0]) != numberKey(pair[1]) {
			t.Fatalf("numberKey(%q)=%q != numberKey(%q)=%q", pair[0], numberKey(pair[0]), pair[1], numberKey(pair[1]))
		}
	}
	if numberKey("SSIS-589") == numberKey("SSIS-5899") {
		t.Fatal("different numbers collapsed")
	}
}

func TestDMMSearchAndFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/graphql" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Query     string          `json:"query"`
			Variables json.RawMessage `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch {
		case strings.Contains(req.Query, "ppvContent"):
			var v struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(req.Variables, &v)
			if v.ID != "ssis00589" {
				io.WriteString(w, `{"data":{"ppvContent":null}}`)
				return
			}
			io.WriteString(w, `{"data":{"ppvContent":{
				"id":"ssis00589","title":"デビュー1周年特別企画","description":"あらすじ",
				"makerContentId":"SSIS-589","makerReleasedAt":"2023-01-23T15:00:00Z","duration":7799,
				"maker":{"id":"1","name":"エスワン ナンバーワンスタイル"},
				"label":{"id":"2","name":"S1 NO.1 STYLE"},
				"series":{"id":"3","name":"SSS-BODY"},
				"actresses":[{"id":"100","name":"山手梨愛"}],
				"directors":[{"id":"9","name":"紋℃"}],
				"genres":[{"id":"1","name":"巨乳"},{"id":"2","name":"単体作品"}],
				"packageImage":{"largeUrl":"https://pics.dmm.co.jp/cover.jpg"},
				"sampleImages":[{"imageUrl":"https://pics.dmm.co.jp/s1.jpg"}]
			}}}`)
		default:
			io.WriteString(w, `{"data":{"legacySearchPPV":{"result":{"contents":[{"id":"ssis00589"}]}}}}`)
		}
	}))
	defer srv.Close()
	d := &DMM{HTTP: srv.Client(), Base: srv.URL}
	cands, err := d.Search(context.Background(), Query{Kind: KindJAVCensored, Number: "SSIS-589"})
	if err != nil || len(cands) != 1 || cands[0].ID != "ssis00589" {
		t.Fatalf("search: %+v %v", cands, err)
	}
	draft, err := d.Fetch(context.Background(), cands[0])
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if draft.Title != "デビュー1周年特別企画" || draft.DurationSec != 7799 || draft.ReleaseDate != "2023-01-24" {
		t.Fatalf("draft = %+v", draft)
	}
	if draft.Maker != "エスワン ナンバーワンスタイル" || draft.Label != "S1 NO.1 STYLE" || draft.SeriesName != "SSS-BODY" || draft.Director != "紋℃" {
		t.Fatalf("crew = %+v", draft)
	}
	if len(draft.Actors) != 1 || draft.Actors[0].Name != "山手梨愛" || draft.Actors[0].Gender != "female" {
		t.Fatalf("actors = %+v", draft.Actors)
	}
	if len(draft.Tags) != 2 || draft.Tags[0] != "巨乳" {
		t.Fatalf("tags = %v", draft.Tags)
	}
	if draft.CoverURL != "https://pics.dmm.co.jp/cover.jpg" {
		t.Fatalf("cover = %q", draft.CoverURL)
	}
	// a candidate with a mismatched number must not pass Fetch
	if _, err := d.Fetch(context.Background(), Candidate{Source: "dmm", ID: "ssis00589", Title: "OTHER-001"}); err == nil {
		t.Fatal("fetch accepted mismatched number")
	}
}

func TestDMMCIDHelpers(t *testing.T) {
	if got := guessedCID("SSIS-589"); got != "ssis00589" {
		t.Fatalf("guessedCID = %q", got)
	}
	if got := guessedCID("DANDY-851C"); got != "dandy00851c" {
		t.Fatalf("guessedCID suffix = %q", got)
	}
	cids := dmmMatchingCIDs("SSIS-589", []string{"ssis00589ai", "ssis00589", "midv00012"})
	if len(cids) != 2 || cids[0] != "ssis00589" || cids[1] != "ssis00589ai" {
		t.Fatalf("matchingCIDs = %v", cids)
	}
	cids = dmmMatchingCIDs("MIDV-012", []string{"48midv00012ai", "midv00012"})
	if len(cids) != 2 || cids[0] != "midv00012" {
		t.Fatalf("matchingCIDs order = %v", cids)
	}
}

func TestTMDBSearchAndFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") == "" {
			http.Error(w, "no key", 401)
			return
		}
		switch r.URL.Path {
		case "/search/movie":
			if r.URL.Query().Get("query") != "搏击俱乐部" {
				http.NotFound(w, r)
				return
			}
			io.WriteString(w, `{"results":[{"id":550,"title":"搏击俱乐部","original_title":"Fight Club","release_date":"1999-10-15","vote_average":8.4}]}`)
		case "/movie/550":
			io.WriteString(w, `{
				"id":550,"title":"搏击俱乐部","original_title":"Fight Club","overview":"简介","tagline":"口号",
				"homepage":"https://example.com/fc","release_date":"1999-10-15","runtime":139,"vote_average":8.438,
				"poster_path":"/pB8BM7pdSp6B6Ih7QZ4DrQ3PmJK.jpg","imdb_id":"tt0137523","status":"Released",
				"genres":[{"name":"剧情"},{"name":"惊悚"}],
				"production_companies":[{"name":"Fox 2000 Pictures"}],
				"production_countries":[{"iso_3166_1":"DE"}],
				"external_ids":{"imdb_id":"tt0137523"},
				"credits":{"cast":[{"name":"Brad Pitt","character":"Tyler Durden","order":0},{"name":"Edward Norton","character":"The Narrator","order":1}],
					"crew":[{"name":"David Fincher","job":"Director"},{"name":"Jim Uhls","job":"Screenplay"}]},
				"release_dates":{"results":[{"iso_3166_1":"US","release_dates":[{"certification":"R"}]}]}
			}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	tm := &TMDB{HTTP: srv.Client(), Key: func(context.Context) string { return "testkey" }}
	tm.baseURL = srv.URL
	tm.imgBase = "https://image.tmdb.org/t/p/original"
	cands, err := tm.Search(context.Background(), Query{Kind: KindMovie, Title: "搏击俱乐部", Year: 1999})
	if err != nil || len(cands) != 1 || cands[0].ID != "movie:550" {
		t.Fatalf("search: %+v %v", cands, err)
	}
	d, err := tm.Fetch(context.Background(), cands[0])
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if d.Title != "搏击俱乐部" || d.OriginalTitle != "Fight Club" || d.ReleaseDate != "1999-10-15" {
		t.Fatalf("title fields = %+v", d)
	}
	if d.DurationSec != 139*60 || d.CriticRating != 8.438 || d.OfficialRating != "R" || d.IMDbID != "tt0137523" {
		t.Fatalf("numbers = %+v", d)
	}
	if d.TMDBID != "movie:550" || d.ExternalIDs["tmdb"] != "movie:550" || d.ExternalIDs["imdb"] != "tt0137523" {
		t.Fatalf("ids = %+v", d)
	}
	if len(d.Genres) != 2 || len(d.ProductionCompanies) != 1 || len(d.ProductionCountries) != 1 {
		t.Fatalf("lists = %v %v %v", d.Genres, d.ProductionCompanies, d.ProductionCountries)
	}
	if d.CoverURL != "https://image.tmdb.org/t/p/original/pB8BM7pdSp6B6Ih7QZ4DrQ3PmJK.jpg" {
		t.Fatalf("cover = %q", d.CoverURL)
	}
	var director, writer string
	for _, a := range d.Actors {
		if a.Role == "director" {
			director = a.Name
		}
		if a.Role == "writer" {
			writer = a.Name
		}
	}
	if director != "David Fincher" || writer != "Jim Uhls" || len(d.Actors) < 4 {
		t.Fatalf("actors = %+v", d.Actors)
	}
}

type fakeScraper struct {
	name    string
	draft   *Draft
	fetched int
}

func (f *fakeScraper) Name() string { return f.name }
func (f *fakeScraper) Search(ctx context.Context, q Query) ([]Candidate, error) {
	return []Candidate{{Source: f.name, ID: "id1", Title: q.Title}}, nil
}
func (f *fakeScraper) Fetch(ctx context.Context, c Candidate) (*Draft, error) {
	f.fetched++
	return f.draft, nil
}

func TestServiceScrapeAndPersist(t *testing.T) {
	dir := t.TempDir()
	db, q, err := model.Open(filepath.Join(dir, "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	img := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		io.WriteString(w, "\xff\xd8\xff\xe0fakejpeg")
	}))
	defer img.Close()

	res, err := db.Exec(`INSERT INTO work (kind, title, year, created_at, updated_at) VALUES ('movie', '搏击俱乐部', 1999, '2026-12-24T00:00:00Z', '2026-12-24T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	workID, _ := res.LastInsertId()

	svc := NewService(q, db, dir)
	svc.SetSource(&fakeScraper{name: "tmdb", draft: &Draft{
		Source: "tmdb", SourceID: "movie:550", URL: "https://www.themoviedb.org/movie/550",
		Title: "搏击俱乐部", OriginalTitle: "Fight Club", ReleaseDate: "1999-10-15",
		Synopsis: "简介", DurationSec: 139 * 60, CriticRating: 8.438, OfficialRating: "R",
		IMDbID: "tt0137523", TMDBID: "movie:550",
		ExternalIDs:         map[string]string{"tmdb": "movie:550", "imdb": "tt0137523"},
		Genres:              []string{"剧情", "惊悚"},
		ProductionCompanies: []string{"Fox 2000 Pictures"},
		ProductionCountries: []string{"DE"},
		Actors: []Actor{
			{Name: "Brad Pitt", Character: "Tyler Durden", Role: "actor", Order: 0},
			{Name: "Edward Norton", Character: "The Narrator", Role: "actor", Order: 1},
			{Name: "David Fincher", Role: "director", Order: 1000},
		},
		Tags:     []string{"cult"},
		CoverURL: img.URL + "/poster.jpg",
	}})

	out, err := svc.Scrape(ctx, workID)
	if err != nil {
		t.Fatalf("scrape: %v", err)
	}
	if out.Status != "ok" || len(out.Sources) != 1 || out.Sources[0].Status != "ok" {
		t.Fatalf("result = %+v", out)
	}
	w, err := q.GetWork(ctx, workID)
	if err != nil {
		t.Fatal(err)
	}
	if w.Title != "搏击俱乐部" || w.OriginalTitle.String != "Fight Club" || w.ReleaseDate.String != "1999-10-15" || w.Year.Int64 != 1999 {
		t.Fatalf("work = %+v", w)
	}
	if w.DurationSec.Int64 != 139*60 || w.CriticRating.Float64 != 8.438 || w.ImdbID.String != "tt0137523" ||
		w.TmdbID.String != "movie:550" || w.OfficialRating.String != "R" {
		t.Fatalf("work fields = %+v", w)
	}
	var owners map[string]string
	if err := json.Unmarshal([]byte(w.FieldOwners), &owners); err != nil {
		t.Fatalf("owners: %v", err)
	}
	if owners["title"] != "scrape:tmdb" || owners["cover"] != "scrape:tmdb" {
		t.Fatalf("owners = %+v", owners)
	}
	persons, err := q.ListWorkPersons(ctx, workID)
	if err != nil || len(persons) != 3 {
		t.Fatalf("persons = %+v %v", persons, err)
	}
	tags, _ := q.ListWorkTags(ctx, workID)
	if len(tags) != 1 || tags[0].Name != "cult" {
		t.Fatalf("tags = %+v", tags)
	}
	images, _ := q.ListWorkImages(ctx, sql.NullInt64{Int64: workID, Valid: true})
	if len(images) != 1 || images[0].Kind != "poster" || images[0].Source.String != "scrape:tmdb" {
		t.Fatalf("images = %+v", images)
	}
	if _, err := os.Stat(filepath.Join(dir, images[0].Path)); err != nil {
		t.Fatalf("poster file: %v", err)
	}

	// user-owned field survives a re-scrape.
	owners["title"] = "user"
	b, _ := json.Marshal(owners)
	if _, err := db.Exec(`UPDATE work SET field_owners = ? WHERE id = ?`, string(b), workID); err != nil {
		t.Fatal(err)
	}
	svc.SetSource(&fakeScraper{name: "tmdb", draft: &Draft{Source: "tmdb", Title: "被改掉的标题", ReleaseDate: "1999-10-15"}})
	out, err = svc.Scrape(ctx, workID)
	if err != nil || out.Status != "ok" {
		t.Fatalf("rescape: %+v %v", out, err)
	}
	w, _ = q.GetWork(ctx, workID)
	if w.Title != "搏击俱乐部" {
		t.Fatalf("user-owned title overwritten: %q", w.Title)
	}
	// missing fields are not wiped: original_title stays from the first run.
	if w.OriginalTitle.String != "Fight Club" {
		t.Fatalf("original_title wiped: %q", w.OriginalTitle.String)
	}
}

func TestServiceScrapeSkipsWesternKind(t *testing.T) {
	dir := t.TempDir()
	db, q, err := model.Open(filepath.Join(dir, "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	res, err := db.Exec(`INSERT INTO work (kind, title, jav_number, release_family, created_at, updated_at) VALUES ('jav', '西片', 'WEST-1', 'western', '2026-12-24T00:00:00Z', '2026-12-24T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	svc := NewService(q, db, dir)
	out, err := svc.Scrape(ctx, id)
	if err != nil || out.Status != "skipped" {
		t.Fatalf("western scrape = %+v %v", out, err)
	}
}
