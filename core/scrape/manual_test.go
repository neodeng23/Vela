package scrape

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/neodeng23/Vela/core/model"
)

func TestServiceManualSearchAndCandidatePick(t *testing.T) {
	dir := t.TempDir()
	db, q, err := model.Open(filepath.Join(dir, "vela.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	now := "2026-12-26T00:00:00Z"
	res, err := db.Exec(`INSERT INTO work (kind, title, year, created_at, updated_at) VALUES ('movie', '错标题', 2019, ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	movieID, _ := res.LastInsertId()
	javRes, err := db.Exec(`INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav', 'X', 'ABC-001', ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	javID, _ := javRes.LastInsertId()

	var gotQuery Query
	svc := NewService(q, db, dir)
	svc.SetSource(&fakeScraper{
		name: "tmdb",
		draft: &Draft{
			Source: "tmdb", SourceID: "movie:550", TMDBID: "movie:550",
			Title: "搏击俱乐部", ReleaseDate: "1999-10-15",
		},
		search: func(_ context.Context, q Query) ([]Candidate, error) {
			gotQuery = q
			return []Candidate{
				{Source: "tmdb", ID: "movie:550", Title: "搏击俱乐部", Year: 1999, Overview: "简介", PosterURL: "https://image.tmdb.org/t/p/w342/p.jpg"},
				{Source: "tmdb", ID: "movie:551", Title: "别的电影", Year: 2001},
			}, nil
		},
	})

	items, sources, err := svc.SearchCandidates(ctx, movieID, " 搏击俱乐部 ")
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if gotQuery.Title != "搏击俱乐部" || gotQuery.Year != 0 || gotQuery.Kind != KindMovie {
		t.Fatalf("search query = %+v", gotQuery)
	}
	if len(sources) != 1 || sources[0].Source != "tmdb" || sources[0].Status != "ok" {
		t.Fatalf("sources = %+v", sources)
	}
	if len(items) != 2 || items[0] != (ManualCandidate{
		Source: "tmdb", ID: "movie:550", Title: "搏击俱乐部", Year: 1999,
		Overview: "简介", PosterURL: "https://image.tmdb.org/t/p/w342/p.jpg",
	}) || items[1].ID != "movie:551" {
		t.Fatalf("items = %+v", items)
	}

	// The user picked movie:550; Fetch resolves it and the pipeline persists.
	out, err := svc.ScrapeCandidate(ctx, movieID, "tmdb", "movie:550")
	if err != nil || out.Status != "ok" {
		t.Fatalf("candidate scrape = %+v %v", out, err)
	}
	w, err := q.GetWork(ctx, movieID)
	if err != nil {
		t.Fatal(err)
	}
	if w.Title != "搏击俱乐部" || w.TmdbID.String != "movie:550" {
		t.Fatalf("work after pick = %+v", w)
	}
	recs, _ := q.ListScrapeRecordsByWork(ctx, movieID)
	if len(recs) != 1 || recs[0].Status != "ok" || recs[0].SourceID.String != "movie:550" {
		t.Fatalf("records = %+v", recs)
	}

	if _, _, err := svc.SearchCandidates(ctx, movieID, "   "); !errors.Is(err, ErrManualQueryRequired) {
		t.Fatalf("empty query err = %v", err)
	}
	if _, _, err := svc.SearchCandidates(ctx, 99999, "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown work err = %v", err)
	}
	// JAV works: the query doubles as number and title, sources get Manual.
	javFake := &fakeScraper{
		name:  "javdb",
		draft: &Draft{Source: "javdb", SourceID: "abc123", Title: "JAV 标题"},
		search: func(_ context.Context, q Query) ([]Candidate, error) {
			if !q.Manual || q.Title != "ABP-001" || q.Number != "ABP-001" || q.Kind != KindJAVCensored {
				t.Fatalf("jav search query = %+v", q)
			}
			return []Candidate{{Source: "javdb", ID: "abc123", Title: "JAV 标题"}}, nil
		},
	}
	svc.SetSource(javFake)
	delete(svc.sources, "r18dev")
	delete(svc.sources, "dmm")
	javItems, javSources, err := svc.SearchCandidates(ctx, javID, " ABP-001 ")
	if err != nil {
		t.Fatalf("jav search: %v", err)
	}
	if len(javItems) != 1 || javItems[0].Source != "javdb" || javItems[0].ID != "abc123" ||
		len(javSources) != 1 || javSources[0].Status != "ok" {
		t.Fatalf("jav items = %+v sources = %+v", javItems, javSources)
	}
	if out, err := svc.ScrapeCandidate(ctx, javID, "javdb", "abc123"); err != nil || out.Status != "ok" {
		t.Fatalf("jav candidate scrape = %+v %v", out, err)
	}
	// A kind with no route at all (western JAV) has nothing to search.
	westRes, err := db.Exec(`INSERT INTO work (kind, title, release_family, created_at, updated_at) VALUES ('jav', 'W', 'western', ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	westID, _ := westRes.LastInsertId()
	if _, _, err := svc.SearchCandidates(ctx, westID, "x"); !errors.Is(err, ErrManualUnsupported) {
		t.Fatalf("western jav work err = %v", err)
	}
	if _, err := svc.ScrapeCandidate(ctx, movieID, "nope", "movie:1"); !errors.Is(err, ErrUnknownSource) {
		t.Fatalf("unknown source err = %v", err)
	}
	if _, err := svc.ScrapeCandidate(ctx, movieID, "tmdb", "  "); !errors.Is(err, ErrManualCandidateRequired) {
		t.Fatalf("empty candidate err = %v", err)
	}
	if _, err := svc.ScrapeCandidate(ctx, 99999, "tmdb", "movie:1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown work candidate err = %v", err)
	}
}
