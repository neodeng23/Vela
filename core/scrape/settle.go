package scrape

import (
	"sort"
)

type selection struct {
	values map[string]any
	owners map[string]string
}

// draftFields flattens a Draft into its non-empty fields.
func draftFields(d *Draft) map[string]any {
	m := map[string]any{}
	s := func(k, v string) {
		if v != "" {
			m[k] = v
		}
	}
	s("title", d.Title)
	s("original_title", d.OriginalTitle)
	s("release_date", d.ReleaseDate)
	s("end_date", d.EndDate)
	if d.DurationSec > 0 {
		m["duration_sec"] = d.DurationSec
	}
	s("maker", d.Maker)
	s("label", d.Label)
	s("director", d.Director)
	s("series_name", d.SeriesName)
	s("synopsis", d.Synopsis)
	if d.CriticRating > 0 {
		m["critic_rating"] = d.CriticRating
	}
	s("tagline", d.Tagline)
	s("official_rating", d.OfficialRating)
	s("homepage_url", d.HomepageURL)
	s("status", d.Status)
	s("imdb_id", d.IMDbID)
	s("tmdb_id", d.TMDBID)
	if len(d.ExternalIDs) > 0 {
		m["external_ids"] = d.ExternalIDs
	}
	if len(d.Genres) > 0 {
		m["genres"] = d.Genres
	}
	if len(d.ProductionCompanies) > 0 {
		m["production_companies"] = d.ProductionCompanies
	}
	if len(d.ProductionCountries) > 0 {
		m["production_countries"] = d.ProductionCountries
	}
	if len(d.Actors) > 0 {
		m["actors"] = d.Actors
	}
	if len(d.Tags) > 0 {
		m["tags"] = d.Tags
	}
	s("cover", d.CoverURL)
	if len(d.Seasons) > 0 {
		m["seasons"] = d.Seasons
	}
	return m
}

// settle picks every field from the highest-priority source that has it
// using the default routing (kept for tests).
func settle(kind Kind, route []string, drafts []*Draft) *selection {
	return settleBy(func(field string) []string { return fieldOrder(kind, route, field) }, drafts)
}

// settle picks every field using the service's effective routing.
func (s *Service) settle(kind Kind, route []string, drafts []*Draft) *selection {
	return settleBy(func(field string) []string { return s.fieldOrder(kind, route, field) }, drafts)
}

func settleBy(order func(field string) []string, drafts []*Draft) *selection {
	bySource := map[string]*Draft{}
	for _, d := range drafts {
		if _, exists := bySource[d.Source]; !exists {
			bySource[d.Source] = d
		}
	}
	flat := map[string]map[string]any{}
	all := map[string]bool{}
	for src, d := range bySource {
		f := draftFields(d)
		flat[src] = f
		for k := range f {
			all[k] = true
		}
	}
	names := make([]string, 0, len(all))
	for k := range all {
		names = append(names, k)
	}
	sort.Strings(names)
	sel := &selection{values: map[string]any{}, owners: map[string]string{}}
	for _, field := range names {
		for _, src := range order(field) {
			if v, ok := flat[src][field]; ok {
				sel.values[field] = v
				sel.owners[field] = "scrape:" + src
				break
			}
		}
	}
	return sel
}

// ---- persistence -------------------------------------------------------------
