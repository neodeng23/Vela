package scrape

// routesByKind is the query order per kind (cheap sources first; JavDB last
// because javdb.com rate-limits the hardest). Step 5 registers only
// tmdb / javdb / dmm; the remaining sources join these lists in step 6.
var routesByKind = map[Kind][]string{
	KindMovie:         {"tmdb"},
	KindSeries:        {"tmdb"},
	KindJAVCensored:   {"dmm", "javdb"},
	KindJAVAmateur:    {"javdb"},
	KindJAVUncensored: {"javdb"},
	KindFC2:           {"javdb"},
	KindJAVWestern:    nil,
}

// priorityByKind is the per-field settlement order (most authoritative
// first; 02-architecture §5 / 10-dev-plan B5).
var priorityByKind = map[Kind]map[string][]string{
	KindMovie:  singleSource("tmdb"),
	KindSeries: singleSource("tmdb"),
	KindJAVCensored: {
		"title":          {"javdb", "dmm"},
		"original_title": {"javdb", "dmm"},
		"cover":          {"dmm", "javdb"},
		"release_date":   {"dmm", "javdb"},
		"duration_sec":   {"javdb", "dmm"},
		"maker":          {"javdb", "dmm"},
		"label":          {"javdb", "dmm"},
		"series_name":    {"javdb", "dmm"},
		"director":       {"javdb", "dmm"},
		"synopsis":       {"dmm", "javdb"},
		"critic_rating":  {"javdb"},
		"actors":         {"javdb", "dmm"},
		"tags":           {"javdb", "dmm"},
	},
	KindJAVAmateur:    javdbOnly(),
	KindJAVUncensored: javdbOnly(),
	KindFC2:           javdbOnly(),
	KindJAVWestern:    {},
}

func singleSource(source string) map[string][]string {
	return map[string][]string{
		"title":                {source},
		"original_title":       {source},
		"cover":                {source},
		"release_date":         {source},
		"duration_sec":         {source},
		"maker":                {source},
		"label":                {source},
		"series_name":          {source},
		"director":             {source},
		"synopsis":             {source},
		"critic_rating":        {source},
		"tagline":              {source},
		"official_rating":      {source},
		"homepage_url":         {source},
		"status":               {source},
		"end_date":             {source},
		"imdb_id":              {source},
		"tmdb_id":              {source},
		"external_ids":         {source},
		"genres":               {source},
		"production_companies": {source},
		"production_countries": {source},
		"actors":               {source},
		"tags":                 {source},
	}
}

func javdbOnly() map[string][]string {
	m := singleSource("javdb")
	delete(m, "tmdb_id")
	delete(m, "imdb_id")
	delete(m, "external_ids")
	delete(m, "genres")
	delete(m, "production_companies")
	delete(m, "production_countries")
	delete(m, "tagline")
	delete(m, "official_rating")
	delete(m, "homepage_url")
	delete(m, "status")
	delete(m, "end_date")
	return m
}

// Route returns the query order for kind.
func Route(kind Kind) []string { return routesByKind[kind] }

// fieldOrder returns the settlement order for one field: the explicit
// priority list, falling back to the route order.
func fieldOrder(kind Kind, route []string, field string) []string {
	if order, ok := priorityByKind[kind][field]; ok {
		return order
	}
	return route
}
