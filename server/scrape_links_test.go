package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestScrapeLinks(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	now := "2026-12-31T00:00:00Z"
	javID := mustInsert(t, db, `INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav','标题','SSIS-001',?,?)`, now, now)
	movieID := mustInsert(t, db, `INSERT INTO work (kind, title, tmdb_id, created_at, updated_at) VALUES ('movie','国产片','movie:550',?,?)`, now, now)
	h := s.routes()

	rec := doRequest(h, http.MethodGet, "/api/works/"+itoa(javID)+"/scrape/links", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("links status=%d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Items []struct {
			Source string `json:"source"`
			URL    string `json:"url"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	urls := map[string]string{}
	for _, it := range out.Items {
		urls[it.Source] = it.URL
	}
	if len(urls) != 3 {
		t.Fatalf("jav links = %+v, want r18dev/dmm/javdb", out.Items)
	}
	if got := urls["r18dev"]; got != "https://r18.dev/videos/vod/movies/detail/-/dvd_id=SSIS-001/" {
		t.Fatalf("r18dev link = %q", got)
	}
	if got := urls["dmm"]; got != "https://video.dmm.co.jp/av/content/?id=ssis00001" {
		t.Fatalf("dmm link = %q", got)
	}
	if got := urls["javdb"]; !strings.HasPrefix(got, "https://javdb.com/search?") || !strings.Contains(got, "SSIS-001") {
		t.Fatalf("javdb link = %q", got)
	}

	rec = doRequest(h, http.MethodGet, "/api/works/"+itoa(movieID)+"/scrape/links", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("movie links status=%d", rec.Code)
	}
	out.Items = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Items) != 1 || out.Items[0].Source != "tmdb" || out.Items[0].URL != "https://www.themoviedb.org/movie/550" {
		t.Fatalf("movie links = %+v", out.Items)
	}

	if rec = doRequest(h, http.MethodGet, "/api/works/999999/scrape/links", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown work links = %d", rec.Code)
	}
}
