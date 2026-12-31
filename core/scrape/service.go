package scrape

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"github.com/neodeng23/Vela/core/model"
)

// Service runs the scrape pipeline against the DB.
type Service struct {
	Q       *model.Queries
	DB      *sql.DB
	DataDir string
	HTTP    *http.Client
	Now     func() time.Time

	sources       map[string]Source
	personSources map[string]PersonSource
	routing       *routingTable
}

// NewService wires the scrape sources; each source brings its own Policy,
// HTTP client and host slots.
func NewService(q *model.Queries, db *sql.DB, dataDir string) *Service {
	keyFn := func(ctx context.Context) string {
		if v, err := q.GetSetting(ctx, "tmdb.api_key"); err == nil && v != "" {
			return v
		}
		return defaultTMDBKey
	}
	javbusCookie := func(ctx context.Context) string {
		v, _ := q.GetSetting(ctx, "javbus.cookie")
		return v
	}
	javdbCookie := func(ctx context.Context) string {
		// Only the interactive manual dialog carries the login cookie; library
		// batch scrapes stay anonymous (Peach lesson: cookie + bulk = suspend).
		if !manualSession(ctx) {
			return ""
		}
		v, _ := q.GetSetting(ctx, "javdb.cookie")
		return v
	}
	s := &Service{Q: q, DB: db, DataDir: dataDir, HTTP: &http.Client{Timeout: 30 * time.Second}}
	s.sources = map[string]Source{}
	s.personSources = map[string]PersonSource{}
	javbus := NewJavBus(dataDir, javbusCookie)
	for _, ps := range []PersonSource{
		NewBabepedia(dataDir),
		NewMinnano(dataDir),
		NewAvbase(dataDir),
		javbus,
	} {
		s.personSources[ps.Name()] = ps
	}
	for _, sc := range []Source{
		NewTMDB(keyFn, dataDir),
		NewR18Dev(dataDir),
		NewOnePondo(dataDir),
		NewCaribbeancom(dataDir),
		NewJavDB(dataDir, javdbCookie),
		javbus,
		NewDMM(dataDir),
		NewFC2CMADB(dataDir),
	} {
		s.sources[sc.Name()] = sc
	}
	s.loadRouting(context.Background())
	return s
}

// routingOverride is the setting "scrape.routing" shape: per-kind route
// order and per-field priority lists edited through the settings API.
type routingOverride struct {
	Routes     map[string][]string            `json:"routes,omitempty"`
	Priorities map[string]map[string][]string `json:"priorities,omitempty"`
}

// routingTable is the effective routing (defaults with persisted overrides).
type routingTable struct {
	routes     map[Kind][]string
	priorities map[Kind]map[string][]string
}

func defaultRoutingTable() *routingTable {
	rt := &routingTable{routes: map[Kind][]string{}, priorities: map[Kind]map[string][]string{}}
	for _, k := range allKinds {
		rt.routes[k] = append([]string(nil), routesByKind[k]...)
		rt.priorities[k] = DefaultPriority(k)
	}
	return rt
}

// loadRouting builds the routing table from the defaults plus the persisted
// override setting (unknown kinds or unknown sources are ignored).
func (s *Service) loadRouting(ctx context.Context) {
	rt := defaultRoutingTable()
	raw, err := s.Q.GetSetting(ctx, settingScrapeRouting)
	if err == nil && raw != "" {
		var o routingOverride
		if json.Unmarshal([]byte(raw), &o) == nil {
			s.applyRoutingOverride(rt, o)
		}
	}
	s.routing = rt
}

// ReloadRouting re-reads the persisted override after the settings API saved it.
func (s *Service) ReloadRouting(ctx context.Context) error {
	s.loadRouting(ctx)
	return nil
}

func (s *Service) knownSource(name string) bool {
	_, ok := s.sources[name]
	return ok
}

func (s *Service) applyRoutingOverride(rt *routingTable, o routingOverride) {
	for ks, route := range o.Routes {
		kind := Kind(ks)
		if _, ok := rt.routes[kind]; !ok {
			continue
		}
		var kept []string
		seen := map[string]bool{}
		for _, src := range route {
			if s.knownSource(src) && !seen[src] {
				kept = append(kept, src)
				seen[src] = true
			}
		}
		rt.routes[kind] = kept
	}
	for ks, prio := range o.Priorities {
		kind := Kind(ks)
		base, ok := rt.priorities[kind]
		if !ok {
			continue
		}
		for field, order := range prio {
			var kept []string
			seen := map[string]bool{}
			for _, src := range order {
				if s.knownSource(src) && !seen[src] {
					kept = append(kept, src)
					seen[src] = true
				}
			}
			base[field] = kept
		}
	}
}

// Route returns the effective query order for kind.
func (s *Service) Route(kind Kind) []string {
	if s.routing != nil {
		if r, ok := s.routing.routes[kind]; ok {
			return append([]string(nil), r...)
		}
	}
	return append([]string(nil), routesByKind[kind]...)
}

// Priority returns a copy of the effective per-field settlement order.
func (s *Service) Priority(kind Kind) map[string][]string {
	out := map[string][]string{}
	if s.routing != nil {
		if p, ok := s.routing.priorities[kind]; ok {
			for f, order := range p {
				out[f] = append([]string(nil), order...)
			}
			return out
		}
	}
	return DefaultPriority(kind)
}

func (s *Service) fieldOrder(kind Kind, route []string, field string) []string {
	order := s.Priority(kind)[field]
	if len(order) == 0 {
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

// SourceNames returns every registered source name, sorted.
func (s *Service) SourceNames() []string {
	out := make([]string, 0, len(s.sources))
	for name := range s.sources {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Source returns one registered source by name (nil when unknown).
func (s *Service) Source(name string) Source { return s.sources[name] }

// PersonSourceNames returns the names of the registered performer-profile
// sources in stable order.
func (s *Service) PersonSourceNames() []string {
	out := make([]string, 0, len(s.personSources))
	for name := range s.personSources {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

const settingScrapeRouting = "scrape.routing"

// SetSource replaces a source (tests inject fakes).
func (s *Service) SetSource(sc Source) {
	if s.sources == nil {
		s.sources = map[string]Source{}
	}
	s.sources[sc.Name()] = sc
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) nowStr() string { return s.now().UTC().Format(time.RFC3339) }

func jsonString(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func nsStr(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

// manualSessionKey marks a scrape context as user-initiated interactive work
// (the manual scrape dialog: name search, candidate pick, link scrape,
// preview) as opposed to automatic library batch scrapes.
type manualSessionKey struct{}

// WithManualSession marks ctx as an interactive manual scrape. Sources holding
// a login cookie (javdb.cookie) attach it only then; background batch scrapes
// keep the anonymous path so a long run cannot burn the account.
func WithManualSession(ctx context.Context) context.Context {
	return context.WithValue(ctx, manualSessionKey{}, true)
}

func manualSession(ctx context.Context) bool {
	ok, _ := ctx.Value(manualSessionKey{}).(bool)
	return ok
}

const browserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0.0.0 Safari/537.36"
