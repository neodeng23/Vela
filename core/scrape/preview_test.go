package scrape

import (
	"context"
	"testing"
	"time"

	"github.com/neodeng23/Vela/core/model"
)

type previewFakeSource struct{}

func (f *previewFakeSource) Name() string   { return "javdb" }
func (f *previewFakeSource) Policy() Policy { return Policy{MaxRequests: 4} }
func (f *previewFakeSource) Search(context.Context, Query) ([]Candidate, error) {
	return []Candidate{{Source: "javdb", ID: "X1", Title: "cand"}}, nil
}
func (f *previewFakeSource) Fetch(context.Context, Candidate) (*Draft, error) {
	return &Draft{Source: "javdb", Title: "New Title", Maker: "New Maker", Tags: []string{"TagA", "TagB"}}, nil
}

func TestScrapePreviewAndApplySelectedFields(t *testing.T) {
	db, q, err := model.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := model.Now()
	res, err := db.Exec(`INSERT INTO work (kind, title, maker, created_at, updated_at) VALUES ('jav', 'Old Title', 'Old Maker', ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	workID, _ := res.LastInsertId()

	svc := NewService(q, db, t.TempDir())
	svc.SetSource(&previewFakeSource{})
	svc.Now = func() time.Time { return time.Now() }

	pv, err := svc.Preview(context.Background(), workID, "", "")
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if pv.Status != "ok" || pv.sel == nil {
		t.Fatalf("preview result = %+v", pv)
	}
	fields := map[string]PreviewField{}
	for _, f := range pv.Fields {
		fields[f.Key] = f
	}
	if fields["title"].Proposed != "New Title" || !fields["title"].Changed {
		t.Fatalf("title field = %+v", fields["title"])
	}
	if fields["maker"].Proposed != "New Maker" {
		t.Fatalf("maker field = %+v", fields["maker"])
	}
	if _, ok := fields["tags"]; !ok {
		t.Fatalf("missing tags field: %+v", pv.Fields)
	}

	// Apply only title and tags: maker must stay untouched & not user-locked.
	applied, err := svc.ApplyPreview(context.Background(), workID, pv, []string{"title", "tags"})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if applied.Status != "ok" || len(applied.Fields) != 2 {
		t.Fatalf("apply result = %+v", applied)
	}
	w, err := q.GetWork(context.Background(), workID)
	if err != nil {
		t.Fatal(err)
	}
	if w.Title != "New Title" || w.Maker.String != "Old Maker" {
		t.Fatalf("work after apply: title=%q maker=%q", w.Title, w.Maker.String)
	}
	if w.FieldOwners == "" || !contains(w.FieldOwners, `"title":"scrape:javdb"`) {
		t.Fatalf("field_owners = %s", w.FieldOwners)
	}
	if contains(w.FieldOwners, `"maker"`) {
		t.Fatalf("unselected maker got an owner: %s", w.FieldOwners)
	}
	tags, err := q.ListWorkTags(context.Background(), workID)
	if err != nil || len(tags) != 2 {
		t.Fatalf("work tags = %+v (%v)", tags, err)
	}
	if _, err := svc.ApplyPreview(context.Background(), workID, pv, nil); err != ErrEmptyPreview {
		t.Fatalf("empty apply err = %v", err)
	}
	if _, err := svc.ApplyPreview(context.Background(), workID, pv, []string{"nope"}); err == nil {
		t.Fatal("unknown field should error")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
