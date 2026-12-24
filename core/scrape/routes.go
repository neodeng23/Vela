package scrape

// routesByKind is the query order per kind (cheap sources first; JavDB last
// because javdb.com rate-limits the hardest). Step 6 adds r18dev in front of
// dmm for censored works; makers / mgstage / fc2 / official JSON / link
// join their kinds below as they land.
var routesByKind = map[Kind][]string{
	KindMovie:         {"tmdb"},
	KindSeries:        {"tmdb"},
	KindJAVCensored:   {"r18dev", "dmm", "javdb"},
	KindJAVAmateur:    {"javdb"},
	KindJAVUncensored: {"1pondo", "caribbeancom", "javdb"},
	KindFC2:           {"javdb", "fc2cmadb"},
	KindJAVWestern:    nil,
}

// priorityByKind is the per-field settlement order (most authoritative
// first; 02-architecture §5 / 10-dev-plan B5). r18.dev's cover mirrors DMM's
// and its Japanese title mirrors DMM's, so it sits next to dmm; its release
// date is ahead of DMM (官网 > r18.dev > DMM > JavDB).
var priorityByKind = map[Kind]map[string][]string{
	KindMovie:  singleSource("tmdb"),
	KindSeries: singleSource("tmdb"),
	KindJAVCensored: {
		"title":          {"javdb", "dmm", "r18dev"},
		"original_title": {"javdb", "dmm", "r18dev"},
		"cover":          {"dmm", "r18dev", "javdb"},
		"release_date":   {"r18dev", "dmm", "javdb"},
		"duration_sec":   {"javdb", "dmm", "r18dev"},
		"maker":          {"javdb", "dmm", "r18dev"},
		"label":          {"javdb", "dmm", "r18dev"},
		"series_name":    {"javdb", "dmm", "r18dev"},
		"director":       {"javdb", "dmm", "r18dev"},
		"synopsis":       {"dmm", "javdb"},
		"critic_rating":  {"javdb"},
		"actors":         {"javdb", "dmm", "r18dev"},
		"tags":           {"javdb", "dmm", "r18dev"},
	},
	KindJAVAmateur:    javdbOnly(),
	KindJAVUncensored: uncensoredPriority(),
	KindFC2:           fc2Priority(),
	KindJAVWestern:    {},
}

// uncensoredPriority is the uncensored settlement order: the official studio
// JSON (1pondo for "_" codes, Caribbeancom for "-" codes) first, then JavDB
// (02-architecture §5: 官方 > javdb).
func uncensoredPriority() map[string][]string {
	official := []string{"1pondo", "caribbeancom", "javdb"}
	return map[string][]string{
		"title":          official,
		"original_title": {"javdb"},
		"cover":          official,
		"release_date":   official,
		"duration_sec":   official,
		"maker":          official,
		"label":          official,
		"series_name":    official,
		"director":       official,
		"synopsis":       official,
		"critic_rating":  {"javdb"},
		"actors":         official,
		"tags":           official,
	}
}

// fc2Priority is the FC2 settlement order: JavDB first, then fc2cmadb
// (02-architecture §5: javdb > fc2cmadb).
func fc2Priority() map[string][]string {
	m := map[string][]string{
		"title":          {"javdb", "fc2cmadb"},
		"original_title": {"javdb"},
		"cover":          {"javdb", "fc2cmadb"},
		"release_date":   {"javdb", "fc2cmadb"},
		"duration_sec":   {"javdb", "fc2cmadb"},
		"maker":          {"javdb", "fc2cmadb"},
		"label":          {"javdb", "fc2cmadb"},
		"series_name":    {"javdb"},
		"director":       {"javdb"},
		"synopsis":       {"javdb"},
		"critic_rating":  {"javdb"},
		"actors":         {"javdb", "fc2cmadb"},
		"tags":           {"javdb", "fc2cmadb"},
	}
	return m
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

// allKinds is the stable list of routing kinds.
var allKinds = []Kind{KindMovie, KindSeries, KindJAVCensored, KindJAVAmateur, KindJAVUncensored, KindFC2, KindJAVWestern}

// AllKinds returns every routing kind in stable order.
func AllKinds() []Kind { return append([]Kind(nil), allKinds...) }

// Route returns the default query order for kind.
func Route(kind Kind) []string { return routesByKind[kind] }

// DefaultPriority returns a copy of kind's default per-field settlement order.
func DefaultPriority(kind Kind) map[string][]string {
	out := map[string][]string{}
	for f, order := range priorityByKind[kind] {
		out[f] = append([]string(nil), order...)
	}
	return out
}

// fieldOrder returns the settlement order for one field: the explicit
// priority list first, then any route source the list did not mention (link
// scrape sources are queried without being in the default priority table).
func fieldOrder(kind Kind, route []string, field string) []string {
	order, ok := priorityByKind[kind][field]
	if !ok || len(order) == 0 {
		return route
	}
	out := append([]string(nil), order...)
	seen := map[string]bool{}
	for _, src := range out {
		seen[src] = true
	}
	for _, src := range route {
		if !seen[src] {
			out = append(out, src)
			seen[src] = true
		}
	}
	return out
}
