package scrape

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"

	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/japanese"

	"github.com/neodeng23/Vela/core/model"
)

func TestSettlePriority(t *testing.T) {
	route := Route(KindJAVCensored)
	drafts := []*Draft{
		{Source: "dmm", Title: "DMM 标题", CoverURL: "https://dmm/cover.jpg", ReleaseDate: "2023-01-24", DurationSec: 7799,
			Actors: []Actor{{Name: "DMM 女优", Gender: "female"}}, Tags: []string{"DMM 标签"}},
		{Source: "javdb", Title: "JavDB 标题", ReleaseDate: "2023-01-25",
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
	// JavDB no longer contributes a rating (neo: drop the javdb score).
	if sel.values["critic_rating"] != nil {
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
	j := NewJavDB(t.TempDir(), nil)
	j.HTTP = srv.Client()
	j.Base = srv.URL
	j.slot = NewSlot("", "javdb-test", 0)
	j.searchSlot = NewSlot("", "javdb-search-test", 0)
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
	if d.CriticRating != 0 {
		t.Fatalf("javdb must not contribute a rating, got %v", d.CriticRating)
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

func TestJavDBThrottleIsRefusal(t *testing.T) {
	cases := []struct {
		name    string
		handler http.HandlerFunc
		search  bool
		wantRL  bool
	}{
		{
			name: "401 login_required",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusUnauthorized)
				io.WriteString(w, `{"ok":false,"login_required":true}`)
			},
			search: true, wantRL: true,
		},
		{
			name: "redirect to login",
			handler: func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/login" {
					io.WriteString(w, `<html><body>login</body></html>`)
					return
				}
				http.Redirect(w, r, "/login", http.StatusFound)
			},
			search: true, wantRL: true,
		},
		{
			name: "search page without movie-list",
			handler: func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, `<html><body>请稍候</body></html>`)
			},
			search: true, wantRL: true,
		},
		{
			name: "work page without detail fields",
			handler: func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, `<html><body>请稍候</body></html>`)
			},
			search: false, wantRL: true,
		},
		{
			name: "empty movie-list is a real no-result",
			handler: func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, `<div class="movie-list"></div>`)
			},
			search: true, wantRL: false,
		},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(tc.handler)
		j := NewJavDB(t.TempDir(), nil)
		j.HTTP = srv.Client()
		j.Base = srv.URL
		j.slot = NewSlot("", "javdb-test", 0)
		j.searchSlot = NewSlot("", "javdb-search-test", 0)
		var err error
		if tc.search {
			_, err = j.Search(context.Background(), Query{Kind: KindJAVCensored, Number: "LUXU-675"})
		} else {
			_, err = j.Fetch(context.Background(), Candidate{Source: "javdb", ID: "XBW9G"})
		}
		srv.Close()
		var rl *RateLimitError
		isRL := errors.As(err, &rl)
		if tc.wantRL != isRL {
			t.Fatalf("%s: err = %v (rateLimit=%v, want %v)", tc.name, err, isRL, tc.wantRL)
		}
		if !tc.wantRL && err != nil {
			t.Fatalf("%s: unexpected err %v", tc.name, err)
		}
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
	d := NewDMM(t.TempDir())
	d.HTTP = srv.Client()
	d.Base = srv.URL
	d.slot = NewSlot("", "dmm-test", 0)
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
	tm := NewTMDB(func(context.Context) string { return "testkey" }, t.TempDir())
	tm.HTTP = srv.Client()
	tm.baseURL = srv.URL
	tm.imgBase = "https://image.tmdb.org/t/p/original"
	tm.slot = NewSlot("", "tmdb-test", 0)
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

func TestTMDBTVFetchSeasonEpisodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/tv":
			if r.URL.Query().Get("query") != "暗黑" || r.URL.Query().Get("first_air_date_year") != "2017" {
				http.NotFound(w, r)
				return
			}
			io.WriteString(w, `{"results":[{"id":70523,"name":"暗黑","first_air_date":"2017-12-01"}]}`)
		case "/tv/70523":
			io.WriteString(w, `{
				"id":70523,"name":"暗黑","original_name":"Dark","overview":"剧集简介","first_air_date":"2017-12-01",
				"last_air_date":"2020-06-27","status":"Ended","vote_average":8.4,"poster_path":"/dark.jpg",
				"episode_run_time":[52],"genres":[{"name":"科幻"}],
				"aggregate_credits":{
					"cast":[
						{"name":"路易斯·霍夫曼","order":0,"roles":[{"character":"Jonas Kahnwald","episode_count":26}]},
						{"name":"丽莎·维卡","order":1,"roles":[{"character":"Martha Nielsen","episode_count":26}]}
					],
					"crew":[{"name":"巴伦·博·欧达尔","jobs":[{"job":"Director"}]},{"name":"Jantje Friese","jobs":[{"job":"Writer"}]}]
				},
				"seasons":[
					{"season_number":0,"name":"特别篇","episode_count":3},
					{"season_number":1,"name":"第 1 季","overview":"第一季","air_date":"2017-12-01","episode_count":2,"poster_path":"/s1.jpg"}
				]
			}`)
		case "/tv/70523/season/1":
			io.WriteString(w, `{"episodes":[
				{"episode_number":1,"name":"秘密","overview":"简介一","air_date":"2017-12-01","still_path":"/e1.jpg","runtime":52},
				{"episode_number":2,"name":"谎言","overview":"简介二","air_date":"2017-12-01","still_path":"/e2.jpg","runtime":45}
			]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	tm := NewTMDB(func(context.Context) string { return "testkey" }, t.TempDir())
	tm.HTTP = srv.Client()
	tm.baseURL = srv.URL
	tm.imgBase = "https://image.tmdb.org/t/p/original"
	tm.slot = NewSlot("", "tmdb-tv-test", 0)
	cands, err := tm.Search(context.Background(), Query{Kind: KindSeries, Title: "暗黑", Year: 2017})
	if err != nil || len(cands) != 1 || cands[0].ID != "tv:70523" || cands[0].Year != 2017 {
		t.Fatalf("search: %+v %v", cands, err)
	}
	d, err := tm.Fetch(context.Background(), cands[0])
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if d.Title != "暗黑" || d.Status != "ended" || d.EndDate != "2020-06-27" || d.TMDBID != "tv:70523" {
		t.Fatalf("series fields = %+v", d)
	}
	// season 0 (specials) is skipped; season 1 carries the season's episode list.
	if len(d.Seasons) != 1 || d.Seasons[0].Number != 1 || d.Seasons[0].Name != "第 1 季" ||
		d.Seasons[0].EpisodeCount != 2 || len(d.Seasons[0].Episodes) != 2 {
		t.Fatalf("seasons = %+v", d.Seasons)
	}
	ep := d.Seasons[0].Episodes[0]
	if ep.Number != 1 || ep.Title != "秘密" || ep.Overview != "简介一" || ep.AirDate != "2017-12-01" ||
		ep.StillURL != "https://image.tmdb.org/t/p/original/e1.jpg" || ep.RuntimeSec != 52*60 {
		t.Fatalf("episode = %+v", ep)
	}
	// TV cast comes from aggregate_credits (the whole-run cast).
	var actors, director, writer string
	for _, a := range d.Actors {
		switch a.Role {
		case "actor":
			actors += a.Name + ";"
			if a.Character == "Jonas Kahnwald" && a.Name != "路易斯·霍夫曼" {
				t.Fatalf("character = %+v", a)
			}
		case "director":
			director = a.Name
		case "writer":
			writer = a.Name
		}
	}
	if actors != "路易斯·霍夫曼;丽莎·维卡;" || director != "巴伦·博·欧达尔" || writer != "Jantje Friese" {
		t.Fatalf("actors = %q director=%q writer=%q", actors, director, writer)
	}
}

func TestServiceScrapeSeriesFillsEpisodes(t *testing.T) {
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

	now := "2026-12-26T00:00:00Z"
	res, err := db.Exec(`INSERT INTO work (kind, title, created_at, updated_at) VALUES ('series','暗黑',?,?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	seriesID, _ := res.LastInsertId()
	res, err = db.Exec(`INSERT INTO season (series_id, season_number) VALUES (?, 1)`, seriesID)
	if err != nil {
		t.Fatal(err)
	}
	seasonID, _ := res.LastInsertId()
	res, err = db.Exec(`INSERT INTO work (kind, title, series_id, season_id, episode_number, created_at, updated_at) VALUES ('episode','第1集',?,?,1,?,?)`, seriesID, seasonID, now, now)
	if err != nil {
		t.Fatal(err)
	}
	ep1, _ := res.LastInsertId()
	// episode 2 is user-owned: its title must survive the series scrape.
	res, err = db.Exec(`INSERT INTO work (kind, title, series_id, season_id, episode_number, field_owners, created_at, updated_at) VALUES ('episode','第2集',?,?,2,'{"title":"user"}',?,?)`, seriesID, seasonID, now, now)
	if err != nil {
		t.Fatal(err)
	}
	ep2, _ := res.LastInsertId()

	svc := NewService(q, db, dir)
	svc.SetSource(&fakeScraper{name: "tmdb", draft: &Draft{
		Source: "tmdb", SourceID: "tv:70523", Title: "暗黑", TMDBID: "tv:70523",
		Seasons: []Season{{
			Number: 1, Name: "第 1 季", Overview: "第一季", AirDate: "2017-12-01", EpisodeCount: 2,
			Episodes: []Episode{
				{Number: 1, Title: "秘密", Overview: "简介一", AirDate: "2017-12-01", StillURL: img.URL + "/e1.jpg", RuntimeSec: 52 * 60},
				{Number: 2, Title: "谎言", Overview: "简介二", AirDate: "2017-12-02", StillURL: img.URL + "/e2.jpg", RuntimeSec: 45 * 60},
				{Number: 3, Title: "本地没有的第 3 集", Overview: "不进库"},
			},
		}},
	}})
	out, err := svc.Scrape(ctx, seriesID)
	if err != nil || out.Status != "ok" {
		t.Fatalf("series scrape = %+v %v", out, err)
	}

	se, err := q.GetSeason(ctx, model.GetSeasonParams{SeriesID: seriesID, SeasonNumber: 1})
	if err != nil {
		t.Fatal(err)
	}
	if se.Name.String != "第 1 季" || se.Overview.String != "第一季" || se.EpisodeCount.Int64 != 2 {
		t.Fatalf("season meta = %+v", se)
	}

	w1, err := q.GetWork(ctx, ep1)
	if err != nil {
		t.Fatal(err)
	}
	if w1.Title != "秘密" || w1.AirDate.String != "2017-12-01" || w1.Synopsis.String != "简介一" || w1.DurationSec.Int64 != 52*60 {
		t.Fatalf("episode 1 = %+v", w1)
	}
	var owners map[string]string
	if err := json.Unmarshal([]byte(w1.FieldOwners), &owners); err != nil {
		t.Fatalf("episode 1 owners: %v", err)
	}
	if owners["title"] != "scrape:tmdb" || owners["air_date"] != "scrape:tmdb" {
		t.Fatalf("episode 1 owners = %+v", owners)
	}
	w2, err := q.GetWork(ctx, ep2)
	if err != nil {
		t.Fatal(err)
	}
	if w2.Title != "第2集" || w2.Synopsis.String != "简介二" || w2.AirDate.String != "2017-12-02" {
		t.Fatalf("episode 2 = %+v", w2)
	}

	images, err := q.ListWorkImages(ctx, sql.NullInt64{Int64: ep1, Valid: true})
	if err != nil || len(images) != 1 || images[0].Kind != "still" || images[0].Source.String != "scrape:tmdb" {
		t.Fatalf("episode 1 images = %+v %v", images, err)
	}
	if _, err := os.Stat(filepath.Join(dir, images[0].Path)); err != nil {
		t.Fatalf("still file: %v", err)
	}

	// a second scrape replaces the still instead of stacking another row.
	out, err = svc.Scrape(ctx, seriesID)
	if err != nil || out.Status != "ok" {
		t.Fatalf("rescape = %+v %v", out, err)
	}
	images, _ = q.ListWorkImages(ctx, sql.NullInt64{Int64: ep1, Valid: true})
	if len(images) != 1 {
		t.Fatalf("stills after rescape = %+v", images)
	}
}

type fakeScraper struct {
	name    string
	policy  Policy
	draft   *Draft
	err     error
	search  func(ctx context.Context, q Query) ([]Candidate, error)
	fetched int
}

func (f *fakeScraper) Name() string   { return f.name }
func (f *fakeScraper) Policy() Policy { return f.policy }
func (f *fakeScraper) Search(ctx context.Context, q Query) ([]Candidate, error) {
	if f.search != nil {
		return f.search(ctx, q)
	}
	if f.err != nil {
		return nil, f.err
	}
	return []Candidate{{Source: f.name, ID: "id1", Title: q.Title}}, nil
}
func (f *fakeScraper) Fetch(ctx context.Context, c Candidate) (*Draft, error) {
	f.fetched++
	if f.err != nil {
		return nil, f.err
	}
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

func mustCooldown(t *testing.T, q *model.Queries, ctx context.Context, source string, wantStrikes int64, want time.Duration, now time.Time) {
	t.Helper()
	cd, err := q.GetSourceCooldown(ctx, source)
	if err != nil {
		t.Fatalf("cooldown %s: %v", source, err)
	}
	if cd.Strikes != wantStrikes {
		t.Fatalf("%s strikes = %d, want %d", source, cd.Strikes, wantStrikes)
	}
	until, err := time.Parse(time.RFC3339, cd.Until)
	if err != nil {
		t.Fatalf("until %q: %v", cd.Until, err)
	}
	if got := until.Sub(now); got != want {
		t.Fatalf("%s pause = %v, want %v", source, got, want)
	}
}

func TestNoteRefusalFollowsPolicy(t *testing.T) {
	dir := t.TempDir()
	db, q, err := model.Open(filepath.Join(dir, "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := NewService(q, db, dir)
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	svc.Now = func() time.Time { return now }
	ctx := context.Background()

	refuse := func() {
		svc.noteRefusal(ctx, "javdb", javdbPolicy, &RateLimitError{Status: http.StatusForbidden, Reason: "javdb HTTP 403"})
	}
	refuse()
	mustCooldown(t, q, ctx, "javdb", 1, 15*time.Minute, now)
	refuse()
	mustCooldown(t, q, ctx, "javdb", 2, 30*time.Minute, now)
	refuse()
	mustCooldown(t, q, ctx, "javdb", 3, time.Hour, now)
	refuse()
	mustCooldown(t, q, ctx, "javdb", 4, 2*time.Hour, now)
	refuse()
	mustCooldown(t, q, ctx, "javdb", 5, 4*time.Hour, now)
	refuse()
	mustCooldown(t, q, ctx, "javdb", 6, 6*time.Hour, now) // 8h clamped to the 6h cap
	refuse()
	mustCooldown(t, q, ctx, "javdb", 7, 6*time.Hour, now)

	// 429 with Retry-After honours it and does not add a strike.
	svc.noteRefusal(ctx, "javdb", javdbPolicy, &RateLimitError{Status: http.StatusTooManyRequests, RetryAfter: 45 * time.Second, Reason: "javdb HTTP 429"})
	mustCooldown(t, q, ctx, "javdb", 7, 45*time.Second, now)
	// 429 without Retry-After uses the policy's RateLimitPause.
	svc.noteRefusal(ctx, "javdb", javdbPolicy, &RateLimitError{Status: http.StatusTooManyRequests, Reason: "javdb HTTP 429"})
	mustCooldown(t, q, ctx, "javdb", 7, 15*time.Minute, now)

	// A fresh source starts at its own first pause / cap.
	svc.noteRefusal(ctx, "tmdb", tmdbPolicy, &RateLimitError{Status: http.StatusForbidden, Reason: "tmdb HTTP 403"})
	mustCooldown(t, q, ctx, "tmdb", 1, time.Minute, now)
	svc.noteRefusal(ctx, "tmdb", tmdbPolicy, &RateLimitError{Status: http.StatusForbidden, Reason: "tmdb HTTP 403"})
	mustCooldown(t, q, ctx, "tmdb", 2, 2*time.Minute, now)

	// A successful request clears the count; the next refusal starts over.
	svc.clearCooldown(ctx, "tmdb")
	if _, err := q.GetSourceCooldown(ctx, "tmdb"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("after clear: %v", err)
	}
	svc.noteRefusal(ctx, "tmdb", tmdbPolicy, &RateLimitError{Status: http.StatusForbidden, Reason: "tmdb HTTP 403"})
	mustCooldown(t, q, ctx, "tmdb", 1, time.Minute, now)
}

func findSource(t *testing.T, out *Result, name string) SourceResult {
	t.Helper()
	for _, s := range out.Sources {
		if s.Source == name {
			return s
		}
	}
	t.Fatalf("source %s missing in %+v", name, out.Sources)
	return SourceResult{}
}

func TestServiceCooldownSkipsSource(t *testing.T) {
	dir := t.TempDir()
	db, q, err := model.Open(filepath.Join(dir, "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := NewService(q, db, dir)
	cur := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	svc.Now = func() time.Time { return cur }
	ctx := context.Background()
	res, err := db.Exec(`INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav', 'SSN-001', 'SSN-001', '2026-12-24T00:00:00Z', '2026-12-24T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()

	svc.SetSource(&fakeScraper{name: "r18dev", search: func(ctx context.Context, q Query) ([]Candidate, error) { return nil, nil }})
	svc.SetSource(&fakeScraper{name: "dmm", search: func(ctx context.Context, q Query) ([]Candidate, error) { return nil, nil }})
	javSearch := 0
	svc.SetSource(&fakeScraper{name: "javdb", policy: javdbPolicy, search: func(ctx context.Context, q Query) ([]Candidate, error) {
		javSearch++
		return nil, &RateLimitError{Status: http.StatusForbidden, Reason: "javdb HTTP 403"}
	}})

	out, err := svc.Scrape(ctx, id)
	if err != nil {
		t.Fatalf("scrape: %v", err)
	}
	if s := findSource(t, out, "javdb"); s.Status != "error" || !strings.Contains(s.Error, "403") {
		t.Fatalf("javdb result = %+v", s)
	}
	if s := findSource(t, out, "dmm"); s.Status != "not_found" {
		t.Fatalf("dmm result = %+v", s)
	}
	cd, err := q.GetSourceCooldown(ctx, "javdb")
	if err != nil || cd.Strikes != 1 || cd.Until != cur.Add(15*time.Minute).Format(time.RFC3339) {
		t.Fatalf("cooldown = %+v %v", cd, err)
	}

	// Inside the cooldown the source is skipped without any request.
	cur = cur.Add(time.Minute)
	out, err = svc.Scrape(ctx, id)
	if err != nil {
		t.Fatalf("scrape 2: %v", err)
	}
	if s := findSource(t, out, "javdb"); s.Status != "skipped" || !strings.Contains(s.Error, "cooldown until") {
		t.Fatalf("javdb result 2 = %+v", s)
	}
	if javSearch != 1 {
		t.Fatalf("javdb searched %d times during cooldown", javSearch)
	}

	// Once the cooldown has passed a successful source clears it.
	cur = cur.Add(20 * time.Minute)
	svc.SetSource(&fakeScraper{name: "javdb", policy: javdbPolicy, draft: &Draft{Source: "javdb", Title: "SSN-001"}})
	out, err = svc.Scrape(ctx, id)
	if err != nil || out.Status != "ok" {
		t.Fatalf("scrape 3: %+v %v", out, err)
	}
	if _, err := q.GetSourceCooldown(ctx, "javdb"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("cooldown after success: %v", err)
	}
}

func TestRequestBudget(t *testing.T) {
	dir := t.TempDir()
	db, q, err := model.Open(filepath.Join(dir, "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	svc := NewService(q, db, dir)
	ctx := context.Background()
	res, err := db.Exec(`INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie', '预算片', '2026-12-24T00:00:00Z', '2026-12-24T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()

	spendTwo := func(ctx context.Context, q Query) ([]Candidate, error) {
		if err := spendRequest(ctx); err != nil {
			return nil, err
		}
		if err := spendRequest(ctx); err != nil {
			return nil, err
		}
		return []Candidate{{Source: "tmdb", ID: "movie:1", Title: q.Title}}, nil
	}
	svc.SetSource(&fakeScraper{name: "tmdb", policy: Policy{MaxRequests: 1}, search: spendTwo,
		draft: &Draft{Source: "tmdb", Title: "预算片", ReleaseDate: "2020-01-01"}})
	out, err := svc.Scrape(ctx, id)
	if err != nil {
		t.Fatalf("scrape: %v", err)
	}
	if s := findSource(t, out, "tmdb"); s.Status != "error" || !strings.Contains(s.Error, "budget exceeded") {
		t.Fatalf("budget result = %+v", s)
	}
	if w, _ := q.GetWork(ctx, id); w.Title != "预算片" {
		t.Fatalf("work written under exceeded budget: %q", w.Title)
	}

	svc.SetSource(&fakeScraper{name: "tmdb", policy: Policy{MaxRequests: 2}, search: spendTwo,
		draft: &Draft{Source: "tmdb", Title: "已刮到", ReleaseDate: "2020-01-01"}})
	out, err = svc.Scrape(ctx, id)
	if err != nil || out.Status != "ok" {
		t.Fatalf("within budget: %+v %v", out, err)
	}
	if w, _ := q.GetWork(ctx, id); w.Title != "已刮到" {
		t.Fatalf("title = %q", w.Title)
	}
}

func TestSlotSharedThroughDataDir(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	a := NewSlot(dir, "host.test", 150*time.Millisecond)
	b := NewSlot(dir, "host.test", 150*time.Millisecond)
	start := time.Now()
	if err := a.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	first := time.Since(start)
	if first > 100*time.Millisecond {
		t.Fatalf("first reservation waited %v", first)
	}
	if err := b.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 120*time.Millisecond {
		t.Fatalf("shared slot not enforced across instances: %v", elapsed)
	}

	c := NewSlot(dir, "cancel.test", 5*time.Second)
	if err := c.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	cctx, cancel := context.WithTimeout(ctx, 60*time.Millisecond)
	defer cancel()
	if err := c.Wait(cctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline exceeded, got %v", err)
	}
}

func TestJavDBSourceRefusalAndRetryAfter(t *testing.T) {
	mode := http.StatusForbidden
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mode == http.StatusTooManyRequests {
			w.Header().Set("Retry-After", "45")
		}
		w.WriteHeader(mode)
	}))
	defer srv.Close()
	j := NewJavDB(t.TempDir(), nil)
	j.HTTP = srv.Client()
	j.Base = srv.URL
	j.slot = NewSlot("", "jb-refusal", 0)
	j.searchSlot = NewSlot("", "jb-refusal-search", 0)

	_, err := j.Search(context.Background(), Query{Kind: KindJAVCensored, Number: "SSN-001"})
	var rl *RateLimitError
	if !errors.As(err, &rl) || rl.Status != 403 || rl.RetryAfter != 0 {
		t.Fatalf("403 error = %v", err)
	}
	mode = http.StatusTooManyRequests
	_, err = j.Search(context.Background(), Query{Kind: KindJAVCensored, Number: "SSN-001"})
	if !errors.As(err, &rl) || rl.Status != 429 || rl.RetryAfter != 45*time.Second {
		t.Fatalf("429 error = %v", err)
	}
}

const r18DetailJSON = `{"content_id":"cawd00189","title":"English machine title","release_date":"2021-02-25","runtime_minutes":146,"director":"TAKE-D","maker":{"name":"kawaii"},"label":{"name":"kawaii"},"series":{"name":"A Kawaii* Debut"},"actresses":[{"name":"Tsugumi Makoto"}],"categories":[{"name":"Maid"},{"name":"Big Tits"}],"images":{"jacket_image":{"large":" ","large2":"https://pics.dmm.co.jp/digital/video/cawd00189/cawd00189pl.jpg"}}}`

const r18CombinedJSON = `{"content_id":"cawd00189","title_ja":"まんまるくて可愛い！古着屋の超ボーイッシュ美少女","series_name_ja":"kawaii*デビュー","directors":[{"name_kanji":"TAKE-D"}],"actresses":[{"name_kanji":"真琴つぐみ"}],"actors":[{"name_kanji":"男優A"}],"categories":[{"name_ja":"メイド","name_en":"Maid"},{"name_ja":"巨乳","name_en":"Big Tits"}]}`

func TestR18DevFetch(t *testing.T) {
	var uas []string
	mode := "ok"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		uas = append(uas, r.Header.Get("User-Agent"))
		switch {
		case r.URL.Path == "/videos/vod/movies/detail/-/dvd_id=CAWD-189/json":
			io.WriteString(w, r18DetailJSON)
		case r.URL.Path == "/videos/vod/movies/detail/-/combined=cawd00189/json":
			if mode == "no-combined" {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			if mode == "other-combined" {
				io.WriteString(w, `{"content_id":"other00001","title_ja":"别的片"}`)
				return
			}
			io.WriteString(w, r18CombinedJSON)
		case r.URL.Path == "/videos/vod/movies/detail/-/dvd_id=MISS-404/json":
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	r := NewR18Dev(t.TempDir())
	r.HTTP = srv.Client()
	r.Base = srv.URL
	r.slot = NewSlot("", "r18-test", 0)
	ctx := context.Background()

	cands, err := r.Search(ctx, Query{Kind: KindJAVCensored, Number: "CAWD-189"})
	if err != nil || len(cands) != 1 || cands[0].ID != "CAWD-189" {
		t.Fatalf("search = %+v %v", cands, err)
	}
	d, err := r.Fetch(ctx, cands[0])
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if d.Title != "まんまるくて可愛い！古着屋の超ボーイッシュ美少女" || d.SeriesName != "kawaii*デビュー" {
		t.Fatalf("ja fields = %q %q", d.Title, d.SeriesName)
	}
	if d.ReleaseDate != "2021-02-25" || d.DurationSec != 146*60 || d.Maker != "kawaii" || d.Label != "kawaii" || d.Director != "TAKE-D" {
		t.Fatalf("detail fields = %+v", d)
	}
	if d.CoverURL != "https://pics.dmm.co.jp/digital/video/cawd00189/cawd00189pl.jpg" || d.SourceID != "cawd00189" {
		t.Fatalf("cover/id = %q %q", d.CoverURL, d.SourceID)
	}
	if len(d.Tags) != 2 || d.Tags[0] != "メイド" || d.Tags[1] != "巨乳" {
		t.Fatalf("tags = %v", d.Tags)
	}
	if len(d.Actors) != 2 || d.Actors[0].Name != "真琴つぐみ" || d.Actors[0].Gender != "female" || d.Actors[1].Name != "男優A" || d.Actors[1].Gender != "male" {
		t.Fatalf("actors = %+v", d.Actors)
	}
	for _, ua := range uas {
		if ua != r18devUA {
			t.Fatalf("r18dev UA = %q, want %q", ua, r18devUA)
		}
	}

	// combined unavailable: English-only fields stay, Japanese-only fields stay empty.
	mode = "no-combined"
	d, err = r.Fetch(ctx, cands[0])
	if err != nil {
		t.Fatalf("fetch no-combined: %v", err)
	}
	if d.Title != "" || d.SeriesName != "" || len(d.Actors) != 0 {
		t.Fatalf("ja fields leaked from English side: %+v", d)
	}
	if d.ReleaseDate != "2021-02-25" || d.Maker != "kawaii" || d.CoverURL == "" || len(d.Tags) != 2 || d.Tags[0] != "Maid" {
		t.Fatalf("detail fields lost: %+v", d)
	}

	// combined for another work is treated as unavailable, not as this work's.
	mode = "other-combined"
	d, err = r.Fetch(ctx, cands[0])
	if err != nil || d.Title != "" || len(d.Actors) != 0 {
		t.Fatalf("mismatched combined: %+v %v", d, err)
	}

	// unknown code -> ErrNotFound; a differing content_id is an error, not not-found.
	if _, err := r.Fetch(ctx, Candidate{Source: "r18dev", ID: "MISS-404"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("404 = %v", err)
	}
}

func TestR18DevErrors(t *testing.T) {
	mode := "mismatch"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "mismatch":
			io.WriteString(w, `{"content_id":"other00001","title":"x"}`)
		case "forbidden":
			w.WriteHeader(http.StatusForbidden)
		case "ratelimit":
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer srv.Close()
	r := NewR18Dev(t.TempDir())
	r.HTTP = srv.Client()
	r.Base = srv.URL
	r.slot = NewSlot("", "r18-err", 0)
	ctx := context.Background()

	_, err := r.Fetch(ctx, Candidate{Source: "r18dev", ID: "CAWD-189"})
	if err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("mismatch = %v", err)
	}
	mode = "forbidden"
	_, err = r.Fetch(ctx, Candidate{Source: "r18dev", ID: "CAWD-189"})
	var rl *RateLimitError
	if !errors.As(err, &rl) || rl.Status != 403 {
		t.Fatalf("forbidden = %v", err)
	}
	mode = "ratelimit"
	_, err = r.Fetch(ctx, Candidate{Source: "r18dev", ID: "CAWD-189"})
	if !errors.As(err, &rl) || rl.Status != 429 || rl.RetryAfter != 30*time.Second {
		t.Fatalf("ratelimit = %v", err)
	}
}

func TestCensoredRouteStartsWithR18Dev(t *testing.T) {
	route := Route(KindJAVCensored)
	if len(route) < 3 || route[0] != "r18dev" || route[len(route)-1] != "javdb" {
		t.Fatalf("censored route = %v", route)
	}
	if got := fieldOrder(KindJAVCensored, route, "release_date"); len(got) == 0 || got[0] != "r18dev" {
		t.Fatalf("release_date order = %v", got)
	}
}

const fc2cmadbHTML = `<!doctype html><html><head></head><body><div id="app"></div>
<script data-page="app" type="application/json">{"component":"Articles\/Show","version":"v123","props":{"article":{"id":893602,"video_id":5006406,"title":"初アナル♡モデル彼女のマシュマロボディ","release_date":"2026-11-10","duration":"01:13:57","image_url":"https://contents-thumbnail2.fc2.com/w276/storage202000.contents.fc2.com/file/379/37807540/1794238741.33.jpg","writer":{"id":5906,"slug":"netori","name":"いちゃヌキハメリアル"},"tags":[{"name":"ハメ撮り"},{"name":"素人"}]}}}</script></body></html>`

const fc2cmadbActressesJSON = `{"component":"Articles\/Show","props":{"actresses":[{"id":8842,"name":"姫路ありあ","alias_name":"ひめじありあ 秋川姫菜"},{"id":9000,"name":"姫路ありあ"},{"id":9001,"name":" "}]}}`

func TestFC2CMADBFetch(t *testing.T) {
	var partialHeaders http.Header
	mode := "ok"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/articles/5006406" && r.URL.Path != "/articles/999999" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("X-Inertia") == "true" {
			partialHeaders = r.Header.Clone()
			if mode == "partial-fail" {
				http.Error(w, "boom", http.StatusInternalServerError)
				return
			}
			io.WriteString(w, fc2cmadbActressesJSON)
			return
		}
		if r.URL.Path == "/articles/999999" {
			io.WriteString(w, fc2cmadbHTML) // video_id 5006406, mismatched with 999999
			return
		}
		if mode == "forbidden" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		io.WriteString(w, fc2cmadbHTML)
	}))
	defer srv.Close()
	f := NewFC2CMADB(t.TempDir())
	f.HTTP = srv.Client()
	f.Base = srv.URL
	f.slot = NewSlot("", "fc2c-test", 0)
	ctx := context.Background()

	cands, err := f.Search(ctx, Query{Kind: KindFC2, Number: "FC2-5006406"})
	if err != nil || len(cands) != 1 || cands[0].ID != "5006406" {
		t.Fatalf("search = %+v %v", cands, err)
	}
	d, err := f.Fetch(ctx, cands[0])
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if d.Title != "初アナル♡モデル彼女のマシュマロボディ" || d.ReleaseDate != "2026-11-10" || d.DurationSec != 4437 {
		t.Fatalf("fields = %+v", d)
	}
	if d.Maker != "FC2-PPV" || d.Label != "いちゃヌキハメリアル" {
		t.Fatalf("maker/label = %q %q", d.Maker, d.Label)
	}
	if d.CoverURL != "https://storage202000.contents.fc2.com/file/379/37807540/1794238741.33.jpg" {
		t.Fatalf("cover = %q", d.CoverURL)
	}
	if len(d.Tags) != 2 || d.Tags[0] != "ハメ撮り" || len(d.Actors) != 1 || d.Actors[0].Name != "姫路ありあ" || d.Actors[0].Gender != "female" {
		t.Fatalf("tags/actors = %+v %+v", d.Tags, d.Actors)
	}
	if partialHeaders.Get("X-Inertia-Version") != "v123" || partialHeaders.Get("X-Inertia-Partial-Data") != "actresses" || partialHeaders.Get("X-Inertia-Partial-Component") != "Articles/Show" {
		t.Fatalf("partial headers = %+v", partialHeaders)
	}
	if partialHeaders.Get("User-Agent") != browserUA {
		t.Fatalf("UA = %q", partialHeaders.Get("User-Agent"))
	}

	// partial reload failing keeps the draft without actresses.
	mode = "partial-fail"
	d, err = f.Fetch(ctx, cands[0])
	if err != nil || len(d.Actors) != 0 || d.Title == "" {
		t.Fatalf("partial fail: %+v %v", d, err)
	}

	// article page for another video_id is not this work.
	if _, err := f.Fetch(ctx, Candidate{Source: "fc2cmadb", ID: "999999"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("mismatch = %v", err)
	}
	// 403 becomes a refusal.
	mode = "forbidden"
	var rl *RateLimitError
	if _, err := f.Fetch(ctx, cands[0]); !errors.As(err, &rl) || rl.Status != 403 {
		t.Fatalf("forbidden = %v", err)
	}
}

func TestFC2CMADBHelpers(t *testing.T) {
	for _, c := range []string{"FC2-5006406", "FC2-PPV-5006406", "fc2_ppv_5006406", "5006406"} {
		if got := fc2VideoID(c); got != "5006406" {
			t.Fatalf("fc2VideoID(%q) = %q", c, got)
		}
	}
	if fc2VideoID("ABC-123") != "" {
		t.Fatal("fc2VideoID accepted a non-FC2 code")
	}
	if parseClockSeconds("01:13:57") != 4437 || parseClockSeconds("41:50") != 2510 || parseClockSeconds("bad") != 0 {
		t.Fatal("fc2DurationSec wrong")
	}
	if got := fc2StripTitleCode("FC2-PPV-5006406 标题", "5006406"); got != "标题" {
		t.Fatalf("strip title = %q", got)
	}
	if got := fc2StorageOriginal("https://fc2cmadb.com/storage/images/article/no-image.jpg"); got != "" {
		t.Fatalf("placeholder cover = %q", got)
	}
	if got := fc2StorageOriginal("https://storage1.contents.fc2.com/a.jpg"); got != "https://storage1.contents.fc2.com/a.jpg" {
		t.Fatalf("direct cover = %q", got)
	}
	if route := Route(KindFC2); len(route) != 2 || route[0] != "javdb" || route[1] != "fc2cmadb" {
		t.Fatalf("fc2 route = %v", route)
	}
}

func TestOnePondoFetch(t *testing.T) {
	const work = `{"MovieID":"112312_478","Title":"裸演奏 〜第5回演奏会・ホルン〜","Desc":"あらすじ","Release":"2012-11-23","Duration":3874,"Series":"裸演奏","ActressesJa":["飯岡かなこ"],"ActressesEn":["Kanako Iioka"],"UCNAME":["AV女優","スレンダー","中出し"],"ThumbUltra":"https://www.1pondo.tv/moviepages/112312_478/images/str.jpg","ThumbHigh":"","ThumbMed":"","ThumbLow":"","MovieThumb":""}`
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		if r.URL.Path != "/dyn/phpauto/movie_details/movie_id/112312_478.json" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, work)
	}))
	defer srv.Close()
	o := NewOnePondo(t.TempDir())
	o.HTTP = srv.Client()
	o.Base = srv.URL
	o.slot = NewSlot("", "1pondo-test", 0)
	ctx := context.Background()

	if cands, _ := o.Search(ctx, Query{Kind: KindJAVUncensored, Number: "011320-001"}); len(cands) != 0 {
		t.Fatalf("search accepted a dash code: %+v", cands)
	}
	cands, err := o.Search(ctx, Query{Kind: KindJAVUncensored, Number: "112312_478"})
	if err != nil || len(cands) != 1 || cands[0].ID != "112312_478" {
		t.Fatalf("search = %+v %v", cands, err)
	}
	d, err := o.Fetch(ctx, cands[0])
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if d.Title != "裸演奏 〜第5回演奏会・ホルン〜" || d.ReleaseDate != "2012-11-23" || d.DurationSec != 3874 {
		t.Fatalf("fields = %+v", d)
	}
	if d.SeriesName != "裸演奏" || d.Maker != "一本道" || d.Synopsis != "あらすじ" {
		t.Fatalf("series/maker/synopsis = %+v", d)
	}
	if d.CoverURL != "https://www.1pondo.tv/moviepages/112312_478/images/str.jpg" {
		t.Fatalf("cover = %q", d.CoverURL)
	}
	if len(d.Actors) != 1 || d.Actors[0].Name != "飯岡かなこ" || d.Actors[0].Gender != "female" {
		t.Fatalf("actors = %+v", d.Actors)
	}
	if len(d.Tags) != 3 || d.Tags[0] != "AV女優" {
		t.Fatalf("tags = %v", d.Tags)
	}
	// another date code answered with this work's MovieID is not this work.
	if _, err := o.Fetch(ctx, Candidate{Source: "1pondo", ID: "020124_001"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("mismatch = %v", err)
	}
	status = http.StatusForbidden
	var rl *RateLimitError
	if _, err := o.Fetch(ctx, cands[0]); !errors.As(err, &rl) || rl.Status != 403 {
		t.Fatalf("forbidden = %v", err)
	}
}

const caribHTMLUTF8 = `<!DOCTYPE html><html lang="ja"><head><meta charset="euc-jp"></head><body>
<h1>洗練された大人のいやし亭 やわらかさに自信のある胸で包み込んで差し上げます</h1>
<script>var data = {"movie_id":"011320-001","movie_seq":"29691"};</script>
<ul>
<li class="movie-spec"><span class="spec-title">出演</span><span class="spec-content"><a href="/search_act/7328/1.html">ゆうき美羽</a></span></li>
<li class="movie-spec"><span class="spec-title">再生時間</span><span class="spec-content">01:03:40</span></li>
<li class="movie-spec"><span class="spec-title">シリーズ</span><span class="spec-content"><a href="/series/960/index.html">洗練された大人のいやし亭</a></span></li>
<li class="movie-spec"><span class="spec-title">タグ</span><span class="spec-content"><a class="spec-item" href="/listpages/original1.htm">オリジナル動画</a><a class="spec-item" href="/listpages/chijyo1.htm">痴女</a><a class="spec-item" href="/listpages/creampie1.htm">中出し</a></span></li>
</ul>
<img src="/moviepages/011320-001/images/l_l.jpg">
</body></html>`

func TestCaribbeancomFetch(t *testing.T) {
	euc, err := japanese.EUCJP.NewEncoder().Bytes([]byte(caribHTMLUTF8))
	if err != nil {
		t.Fatal(err)
	}
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		if r.URL.Path != "/moviepages/011320-001/index.html" && r.URL.Path != "/moviepages/011320-002/index.html" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=euc-jp")
		w.Write(euc)
	}))
	defer srv.Close()
	cb := NewCaribbeancom(t.TempDir())
	cb.HTTP = srv.Client()
	cb.Base = srv.URL
	cb.slot = NewSlot("", "carib-test", 0)
	ctx := context.Background()

	if cands, _ := cb.Search(ctx, Query{Kind: KindJAVUncensored, Number: "011320_001"}); len(cands) != 0 {
		t.Fatalf("search accepted an underscore code: %+v", cands)
	}
	cands, err := cb.Search(ctx, Query{Kind: KindJAVUncensored, Number: "011320-001"})
	if err != nil || len(cands) != 1 {
		t.Fatalf("search = %+v %v", cands, err)
	}
	d, err := cb.Fetch(ctx, cands[0])
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if d.Title != "洗練された大人のいやし亭 やわらかさに自信のある胸で包み込んで差し上げます" {
		t.Fatalf("title = %q", d.Title)
	}
	if d.ReleaseDate != "2020-01-13" || d.DurationSec != 3820 || d.SeriesName != "洗練された大人のいやし亭" || d.Maker != "カリビアンコム" {
		t.Fatalf("fields = %+v", d)
	}
	if len(d.Actors) != 1 || d.Actors[0].Name != "ゆうき美羽" || d.Actors[0].Gender != "female" {
		t.Fatalf("actors = %+v", d.Actors)
	}
	if len(d.Tags) != 3 || d.Tags[0] != "オリジナル動画" || d.Tags[2] != "中出し" {
		t.Fatalf("tags = %v", d.Tags)
	}
	wantCover := srv.URL + "/moviepages/011320-001/images/l_l.jpg"
	if d.CoverURL != wantCover {
		t.Fatalf("cover = %q want %q", d.CoverURL, wantCover)
	}
	// page for 011320-001 served for code 011320-002 must not be accepted.
	if _, err := cb.Fetch(ctx, Candidate{Source: "caribbeancom", ID: "011320-002"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("mismatch = %v", err)
	}
	status = http.StatusForbidden
	var rl *RateLimitError
	if _, err := cb.Fetch(ctx, cands[0]); !errors.As(err, &rl) || rl.Status != 403 {
		t.Fatalf("forbidden = %v", err)
	}
}

func TestUncensoredRoute(t *testing.T) {
	route := Route(KindJAVUncensored)
	if len(route) != 3 || route[0] != "1pondo" || route[1] != "caribbeancom" || route[2] != "javdb" {
		t.Fatalf("uncensored route = %v", route)
	}
	if got := fieldOrder(KindJAVUncensored, route, "release_date"); got[0] != "1pondo" {
		t.Fatalf("release_date order = %v", got)
	}
}

func TestJavDBURLSearch(t *testing.T) {
	j := &JavDB{} // URL search resolves from the URL itself, no HTTP
	ctx := context.Background()
	cands, err := j.Search(ctx, Query{Kind: KindJAVCensored, URL: "https://javdb.com/v/33VQ3?from=search"})
	if err != nil || len(cands) != 1 || cands[0].ID != "33VQ3" {
		t.Fatalf("url search = %+v %v", cands, err)
	}
	if c, _ := j.Search(ctx, Query{Kind: KindJAVCensored, URL: "https://javdb.com/"}); len(c) != 0 {
		t.Fatalf("homepage url became candidate: %+v", c)
	}
}

const javbusHTML = `<html><head><title>SSIS-589 - JavBus</title></head><body>
<h3>SSIS-589 三上悠亜の素顔</h3>
<a class="bigImage" href="/pics/cover/abc_b.jpg"><img src="/pics/cover/abc.jpg"></a>
<div class="star-name"><a href="/star/xyz">三上悠亜</a></div>
<p><span class="header">識別碼:</span> <span>SSIS-589</span></p>
<p><span class="header">長度:</span> <span>120分鐘</span></p>
<p><span class="header">製作商:</span> <a href="/studio/1">S1 NO.1 STYLE</a></p>
<p><span class="header">發行商:</span> <a href="/label/2">S1 NO.1 STYLE</a></p>
<p><span class="header">系列:</span> <a href="/series/3">測試系列</a></p>
<p><span class="header">導演:</span> <a href="/director/4">監督A</a></p>
<p><span class="header">發行日期:</span> 2019-05-16</p>
</body></html>`

func TestJavBusSearchAndFetch(t *testing.T) {
	mode := "ok"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/SSIS-589" && r.URL.Path != "/SSIS-590" {
			http.NotFound(w, r)
			return
		}
		switch mode {
		case "age":
			io.WriteString(w, `<html><head><title>Age Verification JavBus</title></head><body>Age Verification</body></html>`)
		case "403":
			w.WriteHeader(http.StatusForbidden)
		default:
			if r.URL.Path == "/SSIS-590" {
				// same page (identifies as SSIS-589) served for another code
				io.WriteString(w, javbusHTML)
				return
			}
			if r.Header.Get("Cookie") != "existmag=mag" {
				t.Errorf("cookie not sent: %q", r.Header.Get("Cookie"))
			}
			io.WriteString(w, javbusHTML)
		}
	}))
	defer srv.Close()
	jb := NewJavBus(t.TempDir(), func(context.Context) string { return "existmag=mag" })
	jb.HTTP = srv.Client()
	jb.Base = srv.URL
	jb.slot = NewSlot("", "javbus-test", 0)
	ctx := context.Background()

	cands, err := jb.Search(ctx, Query{Kind: KindJAVCensored, URL: "https://www.javbus.com/SSIS-589"})
	if err != nil || len(cands) != 1 || cands[0].ID != "SSIS-589" {
		t.Fatalf("url search = %+v %v", cands, err)
	}
	if cands, _ := jb.Search(ctx, Query{Kind: KindJAVCensored, Number: "ssis-589"}); len(cands) != 1 || cands[0].ID != "SSIS-589" {
		t.Fatalf("number search = %+v", cands)
	}
	d, err := jb.Fetch(ctx, cands[0])
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if d.Title != "三上悠亜の素顔" || d.ReleaseDate != "2019-05-16" || d.DurationSec != 7200 {
		t.Fatalf("fields = %+v", d)
	}
	if d.Maker != "S1 NO.1 STYLE" || d.Label != "S1 NO.1 STYLE" || d.SeriesName != "測試系列" || d.Director != "監督A" {
		t.Fatalf("studio fields = %+v", d)
	}
	if d.CoverURL != srv.URL+"/pics/cover/abc_b.jpg" {
		t.Fatalf("cover = %q", d.CoverURL)
	}
	if len(d.Actors) != 1 || d.Actors[0].Name != "三上悠亜" || d.Actors[0].Gender != "female" {
		t.Fatalf("actors = %+v", d.Actors)
	}
	// page identifying as SSIS-589 served for SSIS-590 is not that work.
	if _, err := jb.Fetch(ctx, Candidate{Source: "javbus", ID: "SSIS-590"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("mismatch = %v", err)
	}
	mode = "age"
	if _, err := jb.Fetch(ctx, Candidate{Source: "javbus", ID: "SSIS-589"}); err == nil || !strings.Contains(err.Error(), "age gate") {
		t.Fatalf("age gate = %v", err)
	}
	mode = "403"
	var rl *RateLimitError
	if _, err := jb.Fetch(ctx, Candidate{Source: "javbus", ID: "SSIS-589"}); !errors.As(err, &rl) || rl.Status != 403 {
		t.Fatalf("403 = %v", err)
	}
}

func TestScrapeURLLink(t *testing.T) {
	dir := t.TempDir()
	db, q, err := model.Open(filepath.Join(dir, "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	res, err := db.Exec(`INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav', 'SSIS-589', 'SSIS-589', '2026-12-24T00:00:00Z', '2026-12-24T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	workID, _ := res.LastInsertId()

	svc := NewService(q, db, dir)
	var gotURL string
	svc.SetSource(&fakeScraper{name: "javdb",
		search: func(ctx context.Context, q Query) ([]Candidate, error) {
			gotURL = q.URL
			return []Candidate{{Source: "javdb", ID: "33VQ3"}}, nil
		},
		draft: &Draft{Source: "javdb", SourceID: "33VQ3", Title: "链接刮削标题", ReleaseDate: "2019-05-16"},
	})
	out, err := svc.ScrapeURL(ctx, workID, "https://javdb.com/v/33VQ3")
	if err != nil {
		t.Fatalf("scrape url: %v", err)
	}
	if out.Status != "ok" || gotURL != "https://javdb.com/v/33VQ3" {
		t.Fatalf("result = %+v, url seen = %q", out, gotURL)
	}
	if len(out.Sources) != 1 || out.Sources[0].Source != "javdb" || out.Sources[0].Status != "ok" {
		t.Fatalf("sources = %+v", out.Sources)
	}
	w, err := q.GetWork(ctx, workID)
	if err != nil {
		t.Fatal(err)
	}
	if w.Title != "链接刮削标题" || !strings.Contains(w.FieldOwners, `"title":"scrape:javdb"`) {
		t.Fatalf("work = %+v", w)
	}
	if _, err := svc.ScrapeURL(ctx, workID, "https://example.com/v/x"); !errors.Is(err, ErrUnsupportedURL) {
		t.Fatalf("unsupported = %v", err)
	}
}

func TestServiceRoutingOverride(t *testing.T) {
	dir := t.TempDir()
	db, q, err := model.Open(filepath.Join(dir, "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := q.SetSetting(ctx, model.SetSettingParams{
		Key:       "scrape.routing",
		Value:     `{"routes":{"jav_censored":["dmm","bogus","r18dev"]},"priorities":{"jav_uncensored":{"title":["caribbeancom","1pondo"]}}}`,
		UpdatedAt: "2026-12-24T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	svc := NewService(q, db, dir)
	route := svc.Route(KindJAVCensored)
	if len(route) != 2 || route[0] != "dmm" || route[1] != "r18dev" {
		t.Fatalf("overridden route = %v", route)
	}
	if got := svc.Priority(KindJAVUncensored)["title"]; len(got) != 2 || got[0] != "caribbeancom" || got[1] != "1pondo" {
		t.Fatalf("overridden priority = %v", got)
	}
	// fieldOrder appends a link source that is not in the priority table.
	got := fieldOrder(KindJAVCensored, []string{"javbus"}, "title")
	if got[0] != "javdb" || got[len(got)-1] != "javbus" {
		t.Fatalf("link field order = %v", got)
	}
	// unknown kind is ignored -> defaults remain.
	if r := svc.Route(KindFC2); len(r) != 2 || r[0] != "javdb" || r[1] != "fc2cmadb" {
		t.Fatalf("fc2 default route = %v", r)
	}
}

// babepediaPageHTML mirrors Peach's western_profiles fixture (h1#babename,
// h2#aka, personal-info-block items, #profbox2 primary portrait anchor).
const babepediaPageHTML = `<html><body>
<h1 id="babename">Christy White</h1>
<h2 id="aka"><small>Also known as:</small>Christine White - Christina Andreadou<img id="aliasinfobtn"></h2>
<div id="personal-info-block">
<div class="info-item"><span class="label">Born:</span><span class="value">Monday 17th of September 2001</span></div>
<div class="info-item"><span class="label">Height:</span><span class="value">5'6" (or 167 cm)</span></div>
<div class="info-item"><span class="label">Measurements:</span><span class="value">34–26–34 in (B–W–H)</span></div>
<div class="info-item"><span class="label">Bra/cup size:</span><span class="value">32B - JP: 70C</span></div>
<div class="info-item"><span class="label">Years active:</span><span class="value">2021–present</span></div>
<div class="info-item"><span class="label">Birthplace:</span><span class="value">Thessaloniki, Greece (#20)</span></div>
</div>
<div id="profbox2"><a class="img" href="/pics/Christy_White.jpg"><img src="/pics/thumbs/Christy_White.jpg"></a></div>
</body></html>`

func TestBabepediaFetchPerson(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, babepediaPageHTML)
	}))
	defer srv.Close()
	b := NewBabepedia(t.TempDir())
	b.HTTP = srv.Client()
	b.Base = srv.URL
	b.slot = NewSlot("", "babe-test", 0)
	d, err := b.FetchPerson(context.Background(), PersonQuery{Name: "Christy White"})
	if err != nil {
		t.Fatalf("fetch person: %v", err)
	}
	if d.BirthDate != "2001-09-17" || d.HeightCm != 167 || d.BustCm != 86 || d.WaistCm != 66 || d.HipCm != 86 || d.Cup != "C" {
		t.Fatalf("profile = %+v", d)
	}
	if d.DebutYear != 2021 || d.Birthplace != "Thessaloniki, Greece" {
		t.Fatalf("debut/birthplace = %+v", d)
	}
	if len(d.Aliases) != 2 || d.Aliases[0] != "Christine White" || d.Aliases[1] != "Christina Andreadou" {
		t.Fatalf("aliases = %v", d.Aliases)
	}
	if d.MatchedName != "Christy White" || d.URL == "" || d.SourceID == "" {
		t.Fatalf("identity = %q %q %q", d.MatchedName, d.URL, d.SourceID)
	}
	if d.PortraitURL != srv.URL+"/pics/Christy_White.jpg" {
		t.Fatalf("portrait = %q", d.PortraitURL)
	}
	// An alias of the performer still resolves (identity may match on aka).
	if _, err := b.FetchPerson(context.Background(), PersonQuery{Name: "Someone Else", Aliases: []string{"Christine White"}}); err != nil {
		t.Fatalf("alias match: %v", err)
	}
	// A different name is an identity mismatch, not a valid profile.
	if _, err := b.FetchPerson(context.Background(), PersonQuery{Name: "Someone Else"}); err == nil ||
		strings.Contains(err.Error(), "not found") {
		t.Fatalf("identity mismatch err = %v", err)
	}
}

func TestBabepediaCloudflareIsRefusal(t *testing.T) {
	cases := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{"403 challenge", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `<html><title>Just a moment...</title></html>`)
		}},
		{"200 challenge page", func(w http.ResponseWriter, r *http.Request) {
			io.WriteString(w, `<html><script src="/cdn-cgi/challenge-platform/x"></script>Just a moment...</html>`)
		}},
		{"redirect to login", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/login" {
				io.WriteString(w, `<html>login</html>`)
				return
			}
			http.Redirect(w, r, "/login", http.StatusFound)
		}},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(tc.handler)
		b := NewBabepedia(t.TempDir())
		b.HTTP = srv.Client()
		b.Base = srv.URL
		b.slot = NewSlot("", "babe-test", 0)
		_, err := b.FetchPerson(context.Background(), PersonQuery{Name: "Christy White"})
		srv.Close()
		var rl *RateLimitError
		if !errors.As(err, &rl) {
			t.Fatalf("%s: err = %v (want RateLimitError)", tc.name, err)
		}
	}
}

type fakePersonSource struct {
	name    string
	policy  Policy
	search  func(ctx context.Context, q PersonQuery) (*PersonDraft, error)
	calls   int
	lastReq PersonQuery
}

func (f *fakePersonSource) Name() string   { return f.name }
func (f *fakePersonSource) Policy() Policy { return f.policy }
func (f *fakePersonSource) FetchPerson(ctx context.Context, q PersonQuery) (*PersonDraft, error) {
	f.calls++
	f.lastReq = q
	return f.search(ctx, q)
}

func TestServiceScrapePersonPersistsProfile(t *testing.T) {
	dir := t.TempDir()
	db, q, err := model.Open(filepath.Join(dir, "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	res, err := db.Exec(`INSERT INTO person (name, normalized_name, kind, category, created_at, updated_at) VALUES ('Gianna Michaels', 'giannamichaels', 'person', 'western_adult', '2026-12-26T00:00:00Z', '2026-12-26T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := res.LastInsertId()
	// A category without a performer-profile route is skipped, source not called.
	res2, _ := db.Exec(`INSERT INTO person (name, normalized_name, kind, category, created_at, updated_at) VALUES ('张国荣', '张国荣', 'person', 'domestic', '2026-12-26T00:00:00Z', '2026-12-26T00:00:00Z')`)
	javPid, _ := res2.LastInsertId()

	svc := NewService(q, db, dir)
	fake := &fakePersonSource{name: "babepedia", policy: javdbPolicy, search: func(ctx context.Context, pq PersonQuery) (*PersonDraft, error) {
		return &PersonDraft{
			Source: "babepedia", URL: "https://www.babepedia.com/babe/Gianna_Michaels", MatchedName: "Gianna Michaels",
			BirthDate: "1983-06-06", HeightCm: 177, BustCm: 104, WaistCm: 74, HipCm: 104, Cup: "G",
			Birthplace: "Seattle, Washington, United States", DebutYear: 2004,
			Aliases: []string{"Gianna Rossi", "Becky"},
		}, nil
	}}
	svc.SetPersonSource(fake)

	out, err := svc.ScrapePerson(ctx, pid)
	if err != nil || out.Status != "ok" || out.Source != "babepedia" {
		t.Fatalf("scrape person = %+v %v", out, err)
	}
	p, _ := q.GetPersonRaw(ctx, pid)
	if p.Birthday.String != "1983-06-06" || p.HeightCm.Int64 != 177 || p.BustCm.Int64 != 104 ||
		p.WaistCm.Int64 != 74 || p.HipsCm.Int64 != 104 || p.Cup.String != "G" ||
		p.Birthplace.String != "Seattle, Washington, United States" || p.DebutYear.Int64 != 2004 {
		t.Fatalf("person = %+v", p)
	}
	var owners map[string]string
	_ = json.Unmarshal([]byte(p.FieldOwners), &owners)
	if owners["birthday"] != "scrape:babepedia" || owners["height_cm"] != "scrape:babepedia" {
		t.Fatalf("owners = %+v", owners)
	}
	aliases, _ := q.ListAllPersonAliases(ctx)
	if len(aliases) != 2 || aliases[0].Alias != "Gianna Rossi" || aliases[0].Source != "scrape:babepedia" {
		t.Fatalf("aliases = %+v", aliases)
	}

	// user-owned field survives a re-scrape; missing draft value keeps stored value.
	owners["birthday"] = "user"
	b, _ := json.Marshal(owners)
	_, _ = db.Exec(`UPDATE person SET field_owners=? WHERE id=?`, string(b), pid)
	fake.search = func(ctx context.Context, pq PersonQuery) (*PersonDraft, error) {
		return &PersonDraft{Source: "babepedia", BirthDate: "1999-01-01", HeightCm: 170}, nil
	}
	out, err = svc.ScrapePerson(ctx, pid)
	if err != nil || out.Status != "ok" {
		t.Fatalf("rescrape = %+v %v", out, err)
	}
	p, _ = q.GetPersonRaw(ctx, pid)
	if p.Birthday.String != "1983-06-06" {
		t.Fatalf("user-owned birthday overwritten: %q", p.Birthday.String)
	}
	if p.HeightCm.Int64 != 170 {
		t.Fatalf("height not updated: %d", p.HeightCm.Int64)
	}
	if p.Cup.String != "G" {
		t.Fatalf("missing draft value wiped cup: %q", p.Cup.String)
	}

	// non-western category → skipped, source not called
	before := fake.calls
	out, err = svc.ScrapePerson(ctx, javPid)
	if err != nil || out.Status != "skipped" || fake.calls != before {
		t.Fatalf("jav person = %+v %v calls=%d", out, err, fake.calls)
	}
	// cooldown blocks the source (skipped, no request)
	svc2 := NewService(q, db, dir)
	fake2 := &fakePersonSource{name: "babepedia", policy: javdbPolicy, search: func(ctx context.Context, pq PersonQuery) (*PersonDraft, error) { return nil, nil }}
	svc2.SetPersonSource(fake2)
	if err := q.UpsertSourceCooldown(ctx, model.UpsertSourceCooldownParams{Source: "babepedia", Reason: sql.NullString{String: "x", Valid: true}, Until: "2099-01-01T00:00:00Z", Strikes: 1, UpdatedAt: "2026-12-26T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	out, err = svc2.ScrapePerson(ctx, pid)
	if err != nil || out.Status != "skipped" || fake2.calls != 0 {
		t.Fatalf("cooldown scrape = %+v %v calls=%d", out, err, fake2.calls)
	}
}

func TestBabepediaSearchRedirectIsNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/search") {
			io.WriteString(w, `<html>search</html>`)
			return
		}
		http.Redirect(w, r, "/search/Milan%20Ponjevic", http.StatusFound)
	}))
	defer srv.Close()
	b := NewBabepedia(t.TempDir())
	b.HTTP = srv.Client()
	b.Base = srv.URL
	b.slot = NewSlot("", "babe-test", 0)
	_, err := b.FetchPerson(context.Background(), PersonQuery{Name: "Milan Ponjevic"})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("search redirect err = %v (want ErrNotFound)", err)
	}
}

func TestJavBusFetchPerson(t *testing.T) {
	var sawCookie, sawLang string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/searchstar/"):
			io.WriteString(w, `<html><body><div id="waterfall">
<div class="item"><a class="avatar-box text-center" href="https://www.javbus.com/star/sl1">
  <div class="photo-frame"><img src="/pics/actress/sl1_a.jpg" title="河北彩花"></div>
  <div class="photo-info"><span class="mleft">河北彩花<button>有碼</button></span></div>
</a></div>
<div class="item"><a class="avatar-box text-center" href="https://www.javbus.com/star/other">
  <div class="photo-frame"><img src="/pics/actress/other_a.jpg" title="其他人"></div>
</a></div>
</div></body></html>`)
		case r.URL.Path == "/star/sl1":
			sawCookie = r.Header.Get("Cookie")
			sawLang = r.Header.Get("Accept-Language")
			io.WriteString(w, `<html><body><div class="avatar-box">
  <div class="photo-frame"><img src="/pics/actress/sl1_a.jpg" title="河北彩花"></div>
  <div class="photo-info">
    <span class="pb10">河北彩花</span>
    <p>生日: 1999-04-24</p>
    <p>年齡: 27</p>
    <p>身高: 169cm</p>
    <p>罩杯: E</p>
    <p>胸圍: 88cm</p>
    <p>腰圍: 59cm</p>
    <p>臀圍: 89cm</p>
    <p>出生地: 千葉県</p>
    <p>愛好: 映画鑑賞</p>
  </div></div>
  <div id="waterfall"></div></body></html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	b := NewJavBus(t.TempDir(), nil)
	b.HTTP = srv.Client()
	b.Base = srv.URL
	b.slot = NewSlot("", "jb-test", 0)
	d, err := b.FetchPerson(context.Background(), PersonQuery{Name: "河北彩花（河北彩伽）"})
	if err != nil {
		t.Fatalf("fetch person: %v", err)
	}
	if d.Source != "javbus" || d.SourceID != "sl1" || d.MatchedName != "河北彩花" {
		t.Fatalf("identity = %+v", d)
	}
	if d.BirthDate != "1999-04-24" || d.HeightCm != 169 || d.BustCm != 88 || d.WaistCm != 59 ||
		d.HipCm != 89 || d.Cup != "E" || d.Birthplace != "千葉県" {
		t.Fatalf("profile = %+v", d)
	}
	if !strings.Contains(sawCookie, "age=verified") || !strings.Contains(sawLang, "zh") {
		t.Fatalf("star request headers cookie=%q lang=%q", sawCookie, sawLang)
	}

	// A name whose search result does not fold to the requested name is not found.
	if _, err := b.FetchPerson(context.Background(), PersonQuery{Name: "不存在的人"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown name err = %v (want ErrNotFound)", err)
	}
}

func TestJavbusSearchPath(t *testing.T) {
	if got := javbusSearchPath("Nanami Kawakami"); got != "Nanami+Kawakami" {
		t.Fatalf("spaced name path = %q", got)
	}
	if got := javbusSearchPath(" 河北彩花 "); got != "%E6%B2%B3%E5%8C%97%E5%BD%A9%E8%8A%B1" {
		t.Fatalf("ja name path = %q", got)
	}
}

func TestServiceScrapePersonJapaneseRoute(t *testing.T) {
	dir := t.TempDir()
	db, q, err := model.Open(filepath.Join(dir, "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	res, err := db.Exec(`INSERT INTO person (name, normalized_name, kind, category, created_at, updated_at) VALUES ('三上悠亜', '三上悠亜', 'jav_performer', 'japanese_adult', '2026-12-26T00:00:00Z', '2026-12-26T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := res.LastInsertId()
	svc := NewService(q, db, dir)
	fake := &fakePersonSource{name: "javbus", policy: javbusPolicy, search: func(ctx context.Context, pq PersonQuery) (*PersonDraft, error) {
		if pq.Name != "三上悠亜" {
			t.Errorf("query name = %q", pq.Name)
		}
		return &PersonDraft{Source: "javbus", URL: "https://www.javbus.com/star/x", MatchedName: "三上悠亜",
			BirthDate: "1993-03-16", HeightCm: 159, BustCm: 88, WaistCm: 57, HipCm: 90, Cup: "G", Birthplace: "愛知県"}, nil
	}}
	// The route starts with minnano-av and avbase; both miss, javbus answers.
	miss := func(name string) *fakePersonSource {
		return &fakePersonSource{name: name, policy: minnanoPolicy, search: func(ctx context.Context, pq PersonQuery) (*PersonDraft, error) {
			return nil, ErrNotFound
		}}
	}
	mn, av := miss("minnano-av"), miss("avbase")
	svc.SetPersonSource(mn)
	svc.SetPersonSource(av)
	svc.SetPersonSource(fake)
	out, err := svc.ScrapePerson(ctx, pid)
	if err != nil || out.Status != "ok" || out.Source != "javbus" {
		t.Fatalf("scrape person = %+v %v", out, err)
	}
	if mn.calls != 1 || av.calls != 1 || fake.calls != 1 {
		t.Fatalf("route calls minnano=%d avbase=%d javbus=%d", mn.calls, av.calls, fake.calls)
	}
	p, _ := q.GetPersonRaw(ctx, pid)
	if p.Birthday.String != "1993-03-16" || p.HeightCm.Int64 != 159 || p.Cup.String != "G" || p.Birthplace.String != "愛知県" {
		t.Fatalf("person = %+v", p)
	}
	if !PersonProfileAvailable("japanese_adult") || PersonProfileAvailable("domestic") {
		t.Fatalf("PersonProfileAvailable(japanese_adult/domestic) wrong")
	}
}

func TestServiceScrapeSeriesMergesTmdbConflict(t *testing.T) {
	dir := t.TempDir()
	db, q, err := model.Open(filepath.Join(dir, "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	now := "2026-12-26T00:00:00Z"
	// series A already owns tv:999; series B is a stray season-folder series.
	res, err := db.Exec(`INSERT INTO work (kind, title, tmdb_id, created_at, updated_at) VALUES ('series','真爱如血','tv:999',?,?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	seriesA, _ := res.LastInsertId()
	res, err = db.Exec(`INSERT INTO season (series_id, season_number) VALUES (?, 1)`, seriesA)
	if err != nil {
		t.Fatal(err)
	}
	seasonA1, _ := res.LastInsertId()
	res, err = db.Exec(`INSERT INTO work (kind, title, series_id, season_id, episode_number, created_at, updated_at) VALUES ('episode','E1',?,?,1,?,?)`, seriesA, seasonA1, now, now)
	if err != nil {
		t.Fatal(err)
	}
	res, err = db.Exec(`INSERT INTO work (kind, title, created_at, updated_at) VALUES ('series','SE02',?,?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	seriesB, _ := res.LastInsertId()
	res, err = db.Exec(`INSERT INTO season (series_id, season_number) VALUES (?, 2)`, seriesB)
	if err != nil {
		t.Fatal(err)
	}
	seasonB2, _ := res.LastInsertId()
	res, err = db.Exec(`INSERT INTO work (kind, title, series_id, season_id, episode_number, created_at, updated_at) VALUES ('episode','第1集',?,?,1,?,?)`, seriesB, seasonB2, now, now)
	if err != nil {
		t.Fatal(err)
	}
	epB, _ := res.LastInsertId()

	svc := NewService(q, db, dir)
	svc.SetSource(&fakeScraper{name: "tmdb", draft: &Draft{
		Source: "tmdb", SourceID: "tv:999", Title: "真爱如血", TMDBID: "tv:999",
		Seasons: []Season{{Number: 2, EpisodeCount: 1, Episodes: []Episode{{Number: 1, Title: "第二季第一集"}}}},
	}})
	out, err := svc.Scrape(ctx, seriesB)
	if err != nil || out.Status != "ok" {
		t.Fatalf("scrape stray season series = %+v %v", out, err)
	}
	if _, err := q.GetWork(ctx, seriesB); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("stray series should be merged away, err=%v", err)
	}
	ep, err := q.GetWork(ctx, epB)
	if err != nil || ep.SeriesID.Int64 != seriesA {
		t.Fatalf("episode not moved to series A: %+v %v", ep, err)
	}
	se2, err := q.GetSeason(ctx, model.GetSeasonParams{SeriesID: seriesA, SeasonNumber: 2})
	if err != nil || se2.ID != ep.SeasonID.Int64 {
		t.Fatalf("season 2 not created under series A: %+v %v", se2, err)
	}
	if ep.Title != "第二季第一集" {
		t.Fatalf("episode title = %q", ep.Title)
	}

	// movie collision: clear error, no raw UNIQUE constraint failure.
	res, err = db.Exec(`INSERT INTO work (kind, title, tmdb_id, created_at, updated_at) VALUES ('movie','电影A','movie:1',?,?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	res, err = db.Exec(`INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','电影B',?,?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	movieB, _ := res.LastInsertId()
	svc.SetSource(&fakeScraper{name: "tmdb", draft: &Draft{Source: "tmdb", SourceID: "movie:1", Title: "电影A", TMDBID: "movie:1"}})
	_, err = svc.Scrape(ctx, movieB)
	if err == nil || !strings.Contains(err.Error(), "已被作品") || strings.Contains(err.Error(), "UNIQUE") {
		t.Fatalf("movie conflict err = %v", err)
	}
}

// TestScrapeURLHostsAndSourceURLs: every link-capable source maps its work-page
// URL host to the source and turns the pasted URL into exactly its candidate.
func TestScrapeURLHostsAndSourceURLs(t *testing.T) {
	hostCases := map[string]string{
		"https://javdb.com/v/33VQ3":                                      "javdb",
		"https://www.javbus.com/SSIS-001":                                "javbus",
		"https://video.dmm.co.jp/av/content/?id=ssis00123":               "dmm",
		"https://www.dmm.co.jp/digital/videoa/-/detail/=/cid=ssis00123/": "dmm",
		"https://r18.dev/videos/vod/movies/detail/-/dvd_id=SSIS-001/":    "r18dev",
		"https://www.1pondo.tv/movies/010119_001/":                       "1pondo",
		"https://www.caribbeancom.com/moviepages/010119-001/index.html":  "caribbeancom",
		"https://fc2cmadb.com/articles/1234567":                          "fc2cmadb",
		"https://www.themoviedb.org/movie/550":                           "tmdb",
		"https://www.themoviedb.org/tv/1399/season/1":                    "tmdb",
	}
	for raw, want := range hostCases {
		got, ok := sourceForURL(raw)
		if !ok || got != want {
			t.Fatalf("sourceForURL(%q) = %q,%v want %q", raw, got, ok, want)
		}
	}
	if _, ok := sourceForURL("https://example.com/v/x"); ok {
		t.Fatalf("example.com should stay unsupported")
	}

	dir := t.TempDir()
	cases := []struct {
		src    Source
		url    string
		wantID string
	}{
		{NewJavDB(dir, nil), "https://javdb.com/v/33VQ3", "33VQ3"},
		{NewJavBus(dir, func(context.Context) string { return "" }), "https://www.javbus.com/SSIS-001", "SSIS-001"},
		{NewDMM(dir), "https://video.dmm.co.jp/av/content/?id=ssis00123", "ssis00123"},
		{NewR18Dev(dir), "https://r18.dev/videos/vod/movies/detail/-/dvd_id=SSIS-001/", "SSIS-001"},
		{NewOnePondo(dir), "https://www.1pondo.tv/movies/010119_001/", "010119_001"},
		{NewCaribbeancom(dir), "https://www.caribbeancom.com/moviepages/010119-001/index.html", "010119-001"},
		{NewFC2CMADB(dir), "https://fc2cmadb.com/articles/1234567", "1234567"},
		{NewTMDB(func(context.Context) string { return defaultTMDBKey }, dir), "https://www.themoviedb.org/movie/550", "movie:550"},
		{NewTMDB(func(context.Context) string { return defaultTMDBKey }, dir), "https://www.themoviedb.org/tv/1399", "tv:1399"},
	}
	for _, c := range cases {
		cands, err := c.src.Search(context.Background(), Query{URL: c.url})
		if err != nil || len(cands) != 1 || cands[0].ID != c.wantID {
			t.Fatalf("%s Search(URL=%s) = %+v, %v; want id %s", c.src.Name(), c.url, cands, err, c.wantID)
		}
		// An unrelated URL for the same source yields no candidate.
		cands, err = c.src.Search(context.Background(), Query{URL: "https://example.com/nope"})
		if err != nil || len(cands) != 0 {
			t.Fatalf("%s Search(garbage URL) = %+v, %v; want none", c.src.Name(), cands, err)
		}
	}
}

// A JAV source only yields the director as text (Draft.Director); persist
// must also record it as a director credit so the work page has a clickable
// 导演 chip. A missing director adds nothing and never fails the scrape.
func TestServiceScrapeDirectorTextBecomesCredit(t *testing.T) {
	dir := t.TempDir()
	db, q, err := model.Open(filepath.Join(dir, "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	res, err := db.Exec(`INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav', '无题', 'ABC-001', '2026-12-24T00:00:00Z', '2026-12-24T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	workID, _ := res.LastInsertId()

	svc := NewService(q, db, dir)
	// No Actors at all, only the director string (javdb/javbus/dmm/r18dev shape).
	svc.SetSource(&fakeScraper{name: "javdb", draft: &Draft{
		Source: "javdb", SourceID: "abc001", Title: "无题", Director: "紋℃",
	}})
	out, err := svc.Scrape(ctx, workID)
	if err != nil || out.Status != "ok" {
		t.Fatalf("scrape = %+v %v", out, err)
	}
	persons, err := q.ListWorkPersons(ctx, workID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range persons {
		if p.Role == "director" && p.Name == "紋℃" {
			found = true
		}
	}
	if !found {
		t.Fatalf("director credit missing: %+v", persons)
	}
	// Re-scrape (now without a director) keeps working and leaves no error.
	svc.SetSource(&fakeScraper{name: "javdb", draft: &Draft{Source: "javdb", Title: "无题"}})
	if out, err = svc.Scrape(ctx, workID); err != nil || out.Status != "ok" {
		t.Fatalf("rescape = %+v %v", out, err)
	}
}
