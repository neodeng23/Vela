package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"

	"github.com/neodeng23/Vela/core/imageinfo"
	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/personcat"
	"github.com/neodeng23/Vela/core/scrape"
)

// backfillImageDimensions fills image.width/height for files stored before
// dimensions were recorded at download time. Local reads only, no network.
func (s *server) backfillImageDimensions(ctx context.Context) {
	rows, err := s.q.ListImagesMissingDimensions(ctx)
	if err != nil {
		slog.Warn("image dimensions query failed", "err", err)
		return
	}
	fixed := 0
	for _, row := range rows {
		full := filepath.Join(s.dataDir, filepath.FromSlash(row.Path))
		if !pathWithin(s.dataDir, full) {
			continue
		}
		w, h, err := imageinfo.FromFile(full)
		if err != nil || w <= 0 || h <= 0 {
			continue
		}
		if err := s.q.SetImageDimensions(ctx, model.SetImageDimensionsParams{
			Width:  sql.NullInt64{Int64: int64(w), Valid: true},
			Height: sql.NullInt64{Int64: int64(h), Valid: true},
			ID:     row.ID,
		}); err == nil {
			fixed++
		}
	}
	if fixed > 0 {
		slog.Info("backfilled image dimensions", "images", fixed)
	}
}

// backfillPersonCategories fills person.category for rows that predate the
// category field. Existing non-empty categories are never overwritten.
func (s *server) backfillPersonCategories(ctx context.Context) {
	persons, err := s.q.ListActivePersonsRaw(ctx)
	if err != nil {
		slog.Warn("person categories query failed", "err", err)
		return
	}
	contexts := map[int64][]model.ListAllPersonWorkContextsRow{}
	if rows, cerr := s.q.ListAllPersonWorkContexts(ctx); cerr == nil {
		for _, row := range rows {
			contexts[row.PersonID] = append(contexts[row.PersonID], row)
		}
	}
	updated := 0
	now := model.Now()
	for _, p := range persons {
		if p.Category != "" {
			continue
		}
		cat := derivePersonCategory(p.Kind, contexts[p.ID])
		if cat == "" {
			continue
		}
		if err := s.q.SetPersonCategory(ctx, model.SetPersonCategoryParams{
			Category: cat, UpdatedAt: now, ID: p.ID,
		}); err == nil {
			updated++
		}
	}
	if updated > 0 {
		slog.Info("backfilled person categories", "persons", updated)
	}
}

func derivePersonCategory(kind string, ctxs []model.ListAllPersonWorkContextsRow) string {
	if len(ctxs) == 0 {
		if kind == "jav_performer" {
			return personcat.JapaneseAdult
		}
		return personcat.Other
	}
	hasAdult := false
	adultWestern := false
	nonAdultCats := map[string]int{}
	for _, c := range ctxs {
		if c.WorkKind == "jav" {
			hasAdult = true
			if c.LibraryKind == "jav_western" || c.ReleaseFamily == "western" {
				adultWestern = true
			}
			continue
		}
		nonAdultCats[personcat.FromProductionCountriesJSON(c.ProductionCountries)]++
	}
	if hasAdult && len(nonAdultCats) == 0 {
		if adultWestern {
			return personcat.WesternAdult
		}
		return personcat.JapaneseAdult
	}
	if hasAdult {
		if adultWestern {
			return personcat.WesternAdult
		}
		return personcat.JapaneseAdult
	}
	if len(nonAdultCats) == 0 {
		if kind == "jav_performer" {
			return personcat.JapaneseAdult
		}
		return personcat.Other
	}
	best, bestCount := personcat.Other, -1
	keys := make([]string, 0, len(nonAdultCats))
	for k := range nonAdultCats {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if nonAdultCats[k] > bestCount {
			best, bestCount = k, nonAdultCats[k]
		}
	}
	return best
}

// backfillDirectorPersons turns work.director text (javdb / javbus / dmm /
// r18dev only store the name as a string) into a real director credit, so the
// work page can show a clickable 导演 chip that leads to the person's works
// (same entity page as actors). Idempotent: works that already have a
// director credit are skipped; a missing/unusable director just stays text.
func (s *server) backfillDirectorPersons(ctx context.Context) {
	rows, err := s.db.QueryContext(ctx, `
SELECT w.id, TRIM(w.director), w.kind
FROM work w
WHERE TRIM(COALESCE(w.director, '')) <> ''
  AND NOT EXISTS (SELECT 1 FROM work_person wp WHERE wp.work_id = w.id AND wp.role = 'director')`)
	if err != nil {
		slog.Warn("director backfill query failed", "err", err)
		return
	}
	type pendingDirector struct {
		workID int64
		name   string
		kind   string
	}
	var todo []pendingDirector
	for rows.Next() {
		var p pendingDirector
		if err := rows.Scan(&p.workID, &p.name, &p.kind); err != nil {
			rows.Close()
			slog.Warn("director backfill scan failed", "err", err)
			return
		}
		if strings.TrimSpace(p.name) != "" {
			todo = append(todo, p)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		slog.Warn("director backfill rows failed", "err", err)
		return
	}
	if err := rows.Close(); err != nil {
		slog.Warn("director backfill close failed", "err", err)
		return
	}
	now := model.Now()
	// name → person id cache so a director with many works is resolved once.
	byNorm := map[string]int64{}
	created, linked := 0, 0
	for _, t := range todo {
		nn := scrape.NormalizeName(t.name)
		if nn == "" {
			continue
		}
		pid := byNorm[nn]
		if pid == 0 {
			row, gerr := s.q.GetPersonByIdentity(ctx, nn)
			switch {
			case gerr == nil:
				pid = row.ID
			case errors.Is(gerr, sql.ErrNoRows):
				pk := "person"
				cat := personcat.Other
				if t.kind != "movie" && t.kind != "series" {
					pk = "jav_performer"
					cat = personcat.JapaneseAdult
				}
				res, cerr := s.q.CreatePerson(ctx, model.CreatePersonParams{
					Name: t.name, NormalizedName: nn, Kind: pk, Category: cat,
					UpdatedAt: now, CreatedAt: now,
				})
				if cerr != nil {
					slog.Warn("director person create failed", "work", t.workID, "name", t.name, "err", cerr)
					continue
				}
				if id, ierr := res.LastInsertId(); ierr == nil {
					pid = id
					created++
				}
			default:
				slog.Warn("director person lookup failed", "work", t.workID, "name", t.name, "err", gerr)
				continue
			}
			if pid != 0 {
				byNorm[nn] = pid
			}
		}
		if pid == 0 {
			continue
		}
		if ierr := s.q.InsertWorkPerson(ctx, model.InsertWorkPersonParams{
			WorkID: t.workID, PersonID: pid, Role: "director", OrderIndex: 0,
		}); ierr != nil {
			slog.Warn("director credit insert failed", "work", t.workID, "err", ierr)
			continue
		}
		linked++
	}
	if linked > 0 || created > 0 {
		slog.Info("backfilled director persons", "credits", linked, "persons", created)
	}
}
