package model

import (
	"strings"
	"testing"
)

func TestWorkSortKeysCoverEveryCase(t *testing.T) {
	keys := WorkSortKeys()
	if len(keys) == 0 || keys[0] != "recent" {
		t.Fatalf("WorkSortKeys = %v", keys)
	}
	seen := map[string]bool{}
	for _, k := range keys {
		if seen[k] {
			t.Fatalf("duplicate key %q", k)
		}
		seen[k] = true
		q := WorkListQuery{Sort: k, Asc: true}
		if ord := q.OrderBy(); ord == "" {
			t.Fatalf("sort %q has empty ORDER BY", k)
		}
	}
}

func TestWorkOrderBySemantics(t *testing.T) {
	cases := []struct {
		q    WorkListQuery
		want string
	}{
		{WorkListQuery{Sort: "", Asc: false}, "w.updated_at DESC, w.id DESC"},
		{WorkListQuery{Sort: "recent", Asc: true}, "w.updated_at ASC, w.id ASC"},
		{WorkListQuery{Sort: "title", Asc: true}, "w.title COLLATE NOCASE ASC, w.id ASC"},
		{WorkListQuery{Sort: "year"}, "COALESCE(w.year, 0) DESC, w.id DESC"},
		{WorkListQuery{Sort: "rating"}, "COALESCE(w.critic_rating, 0) DESC, w.id DESC"},
		{WorkListQuery{Sort: "duration"}, "COALESCE(w.duration_sec, 0) DESC, w.id DESC"},
		{WorkListQuery{Sort: "watched"}, "COALESCE(p.position_sec, 0) DESC, w.id DESC"},
	}
	for _, c := range cases {
		if got := c.q.OrderBy(); got != c.want {
			t.Errorf("OrderBy(%q asc=%v) = %q, want %q", c.q.Sort, c.q.Asc, got, c.want)
		}
	}
	// added = newest valid file per work (2026-12-26 fix) — must stay derived.
	got := WorkListQuery{Sort: "added"}.OrderBy()
	if !strings.Contains(got, "MAX(mf.created_at)") || !strings.Contains(got, "mf.valid = 1") {
		t.Errorf("added order lost the newest-valid-file rule: %q", got)
	}
	// release / climax put missing values last in both directions.
	for _, dir := range []bool{true, false} {
		if got := (WorkListQuery{Sort: "release", Asc: dir}).OrderBy(); !strings.HasPrefix(got, "CASE WHEN COALESCE(w.release_date, '') = '' THEN 1 ELSE 0 END ASC, w.release_date ") {
			t.Errorf("release asc=%v order = %q", dir, got)
		}
		if got := (WorkListQuery{Sort: "climax", Asc: dir}).OrderBy(); !strings.HasPrefix(got, "CASE WHEN COALESCE(w.climax_count, 0) = 0 THEN 1 ELSE 0 END ASC, COALESCE(w.climax_count, 0) ") {
			t.Errorf("climax asc=%v order = %q", dir, got)
		}
	}
	// played: newest playback first, never-played last (both directions).
	if got := (WorkListQuery{Sort: "played"}).OrderBy(); got != "CASE WHEN COALESCE(p.updated_at, '') = '' THEN 1 ELSE 0 END ASC, p.updated_at DESC, w.id DESC" {
		t.Errorf("played desc order = %q", got)
	}
	if got := (WorkListQuery{Sort: "played", Asc: true}).OrderBy(); got != "CASE WHEN COALESCE(p.updated_at, '') = '' THEN 1 ELSE 0 END ASC, p.updated_at ASC, w.id ASC" {
		t.Errorf("played asc order = %q", got)
	}
	// random: seeded shuffle is deterministic, unseeded is RANDOM().
	if got := (WorkListQuery{Sort: "random", Seed: 42}).OrderBy(); !strings.Contains(got, "sin(w.id * 12.9898 + 42 * 78.233)") {
		t.Errorf("seeded random order = %q", got)
	}
	if got := (WorkListQuery{Sort: "random"}).OrderBy(); got != "RANDOM()" {
		t.Errorf("random order = %q", got)
	}
}

func TestWorkWhereFragments(t *testing.T) {
	w, args := WorkListQuery{LibraryIDs: []int64{1, 2}, Kind: "", Search: "abc", TagIDs: []int64{7, 8}, YearMin: 2020, Favorite: "1", Watched: "1"}.Where()
	for _, want := range []string{
		"mf.library_id IN (?,?)",
		"w.kind != 'episode'",
		"(w.title LIKE ? OR COALESCE(w.jav_number, '') LIKE ?",
		"FROM work_person wp JOIN person p ON p.id = wp.person_id",
		"pa.alias LIKE ?",
		"FROM work_tag wt JOIN tag tg ON tg.id = wt.tag_id WHERE tg.name LIKE ?",
		"wt.tag_id IN (?,?)",
		"COALESCE(w.year, 0) >= ?",
		"COALESCE(w.is_favorite, 0) = ?",
		"COALESCE(w.is_watched, 0) = ?",
	} {
		if !strings.Contains(w, want) {
			t.Errorf("where missing %q\nwhere = %s", want, w)
		}
	}
	// args: library ids twice, search five (title, jav_number, person name,
	// alias, tag name), 2 tag ids, year, favorite, watched
	if len(args) != 14 {
		t.Errorf("args len = %d (%v)", len(args), args)
	}
	// favorite=0 is the "not favorited" filter (tri-state like watched).
	if w3, a3 := (WorkListQuery{Favorite: "0"}).Where(); !strings.Contains(w3, "COALESCE(w.is_favorite, 0) = ?") || len(a3) != 1 || a3[0] != false {
		t.Errorf("favorite=0 where = %s args = %v", w3, a3)
	}
	// play_check=1: only works with at least one valid file flagged bad.
	if w4, _ := (WorkListQuery{PlayCheck: "1"}).Where(); !strings.Contains(w4, "mf.play_check = 'bad'") {
		t.Errorf("play_check=1 where = %s", w4)
	}
	if w5, _ := (WorkListQuery{PlayCheck: ""}).Where(); strings.Contains(w5, "play_check") {
		t.Errorf("empty play_check where = %s", w5)
	}
	// default (no kind) hides episodes
	if w2, _ := (WorkListQuery{}).Where(); !strings.Contains(w2, "w.kind != 'episode'") {
		t.Errorf("default where = %s", w2)
	}
}
