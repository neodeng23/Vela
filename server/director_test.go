package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

func TestPersonsDirectorCategoryAndBackfill(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-24T00:00:00Z"
	w1 := mustInsert(t, db, `INSERT INTO work (kind, title, director, created_at, updated_at) VALUES ('jav', '无题一', '紋℃', ?, ?)`, now, now)
	w2 := mustInsert(t, db, `INSERT INTO work (kind, title, director, created_at, updated_at) VALUES ('jav', '无题二', '紋℃', ?, ?)`, now, now)
	w3 := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav', '没有导演', ?, ?)`, now, now)

	// 1) Backfill turns work.director text into a director credit (person + work_person).
	s.backfillDirectorPersons(context.Background())
	var dirID int64
	if err := db.QueryRow(`SELECT p.id FROM work_person wp JOIN person p ON p.id = wp.person_id WHERE wp.work_id = ? AND wp.role = 'director' AND p.name = '紋℃'`, w1).Scan(&dirID); err != nil {
		t.Fatalf("backfill credit for w1: %v", err)
	}
	var linkCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM work_person WHERE role = 'director' AND person_id = ?`, dirID).Scan(&linkCount); err != nil || linkCount != 2 {
		t.Fatalf("director credits = %d err=%v, want 2 (w1+w2 share one person)", linkCount, err)
	}
	var w2Credit int
	if err := db.QueryRow(`SELECT COUNT(*) FROM work_person WHERE work_id = ? AND role = 'director'`, w2).Scan(&w2Credit); err != nil || w2Credit != 1 {
		t.Fatalf("w2 director credit = %d err=%v", w2Credit, err)
	}
	var none int
	if err := db.QueryRow(`SELECT COUNT(*) FROM work_person WHERE work_id = ?`, w3).Scan(&none); err != nil || none != 0 {
		t.Fatalf("w3 credits = %d err=%v, want 0", none, err)
	}
	// Idempotent: running again adds nothing.
	s.backfillDirectorPersons(context.Background())
	var persons int
	if err := db.QueryRow(`SELECT COUNT(*) FROM person WHERE name = '紋℃'`).Scan(&persons); err != nil || persons != 1 {
		t.Fatalf("persons after second backfill = %d err=%v", persons, err)
	}

	// 2) The admin 演员 page grows a 导演 pseudo-category.
	actorID := mustInsert(t, db, `INSERT INTO person (name, normalized_name, kind, category, updated_at, created_at) VALUES ('某演员', '某演员', 'jav_performer', 'japanese_adult', ?, ?)`, now, now)
	mustInsert(t, db, `INSERT INTO work_person (work_id, person_id, role) VALUES (?, ?, 'actress')`, w3, actorID)

	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/persons?category=director", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("persons?category=director = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Items []struct {
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
		Categories map[string]int64 `json:"categories"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 1 || out.Items[0].ID != dirID {
		t.Fatalf("director list = %+v, want only person %d", out.Items, dirID)
	}
	if out.Categories["director"] != 1 {
		t.Fatalf("categories.director = %d, want 1", out.Categories["director"])
	}
	if out.Categories["japanese_adult"] == 0 {
		t.Fatalf("actor categories still expected: %+v", out.Categories)
	}
	// The actor-category listing still works alongside the new pseudo-category.
	rec = doRequest(h, http.MethodGet, "/api/persons?category=japanese_adult", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("persons?category=japanese_adult = %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	foundActor := false
	for _, p := range out.Items {
		if p.ID == actorID {
			foundActor = true
		}
	}
	if !foundActor {
		t.Fatalf("actress missing from japanese_adult list: %+v", out.Items)
	}
	// An unknown category is still rejected.
	if rec := doRequest(h, http.MethodGet, "/api/persons?category=bogus", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bogus category = %d", rec.Code)
	}
}
