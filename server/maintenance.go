package main

import (
	"context"
	"database/sql"
	"log/slog"
	"path/filepath"
	"sort"

	"github.com/neodeng23/Vela/core/imageinfo"
	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/personcat"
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
