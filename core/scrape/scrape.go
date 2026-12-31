// Package scrape implements Vela's metadata scraping pipeline: per-source
// sources (each with its own pacing, cooldown policy and request budget), a
// route order per kind, per-field settlement priority, and persistence.
package scrape

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"
)

// Kind is the routing bucket a work falls into (02-architecture §5).
type Kind string

const (
	KindMovie         Kind = "movie"
	KindSeries        Kind = "series"
	KindJAVCensored   Kind = "jav_censored"
	KindJAVAmateur    Kind = "jav_amateur"
	KindJAVUncensored Kind = "jav_uncensored"
	KindFC2           Kind = "fc2"
	KindJAVWestern    Kind = "jav_western"
)

// ErrNotFound means the source does not know this work.
var ErrNotFound = errors.New("scrape: not found")

// ErrBudgetExceeded means one work's query has spent the source's request
// budget (Policy.MaxRequests) without a conclusive answer.
var ErrBudgetExceeded = errors.New("scrape: request budget exceeded")

// ErrUnsupportedURL means a link scrape URL is not a JavDB or JavBus work page.
var ErrUnsupportedURL = errors.New("scrape: unsupported link url")

// RateLimitError is a source refusal that starts/extends that source's own
// cooldown: HTTP 403 or an anti-bot page (refusal) or HTTP 429 (rate limit).
type RateLimitError struct {
	Status     int           // HTTP status; an anti-bot page served with 200 is recorded as 403
	RetryAfter time.Duration // server's Retry-After when it sent one
	Reason     string
}

func (e *RateLimitError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("%s (retry after %s)", e.Reason, e.RetryAfter)
	}
	return e.Reason
}

// Policy is one source's own politeness rules. Every source declares its own
// Policy; the framework holds no per-source pacing or cooldown table.
type Policy struct {
	// HostInterval is the minimum gap between two requests to the source's
	// host (shared across goroutines and processes through a slot).
	HostInterval time.Duration
	// SearchInterval, when > 0, is a second minimum gap for search requests
	// only (some sites count searches harder than detail pages).
	SearchInterval time.Duration
	// RefusePause is the first cooldown after a refusal (403 / anti-bot
	// page); every consecutive refusal doubles it up to RefuseCap. A
	// successful request resets the count.
	RefusePause time.Duration
	RefuseCap   time.Duration
	// RateLimitPause is the cooldown for HTTP 429 when the response carries
	// no Retry-After.
	RateLimitPause time.Duration
	// MaxRequests is the budget of HTTP requests one query (one work's
	// Search + Fetch) may spend on this source.
	MaxRequests int
}

// Query is the lookup key derived from a work.
type Query struct {
	Kind   Kind
	Number string // JAV number (identity key; keeps the casing stored in DB)
	Title  string
	Year   int
	URL    string // link scrape: the work page URL supplied by the user
	// Manual marks an interactive search from the manual scrape dialog:
	// sources may use the free-text Title as the query when Number is empty
	// and never auto-pick a hit.
	Manual bool
}

// Actor is one cast / crew entry in a Draft.
type Actor struct {
	Name      string
	Gender    string // "female" | "male" | ""
	Character string
	Role      string // "actor" | "actress" | "director" | "writer" (empty = derive from gender)
	Order     int
	SourceID  string
}

// Season is one season summary of a series (TMDB).
type Season struct {
	Number       int
	Name         string
	Overview     string
	AirDate      string
	EpisodeCount int
	PosterURL    string
	Episodes     []Episode
}

// Episode is one episode entry of a season's episode list (TMDB
// seasons/{n}); it fills the episode work skeleton created by scan.
type Episode struct {
	Number     int
	Title      string
	Overview   string
	AirDate    string
	StillURL   string
	RuntimeSec int64
}

// Draft is one source's answer for one work. Empty fields are absent.
type Draft struct {
	Source   string
	SourceID string
	URL      string

	Title               string
	OriginalTitle       string
	ReleaseDate         string
	EndDate             string
	DurationSec         int64
	Maker               string
	Label               string
	Director            string
	SeriesName          string
	Synopsis            string
	CriticRating        float64
	Tagline             string
	OfficialRating      string
	HomepageURL         string
	Status              string
	IMDbID              string
	TMDBID              string
	ExternalIDs         map[string]string
	Genres              []string
	ProductionCompanies []string
	ProductionCountries []string

	Actors   []Actor
	Tags     []string
	CoverURL string
	Seasons  []Season
}

// Candidate is a search hit; Fetch resolves it into a Draft. Overview and
// PosterURL are optional display fields for the manual scrape dialog.
type Candidate struct {
	Source    string
	ID        string
	Title     string
	Year      int
	Overview  string
	PosterURL string
}

// Source is one metadata source. Each source governs its own transport:
// host pacing (its own slots), refusal/429 classification into
// *RateLimitError, and budget spending via spendRequest.
type Source interface {
	Name() string
	Policy() Policy
	Search(ctx context.Context, q Query) ([]Candidate, error)
	Fetch(ctx context.Context, c Candidate) (*Draft, error)
}

// ---- request budget ---------------------------------------------------------

type budgetKey struct{}

type queryBudget struct {
	max  int
	used int
}

// withRequestBudget bounds the HTTP requests one query (a work's Search +
// Fetch on one source) may spend.
func withRequestBudget(ctx context.Context, max int) context.Context {
	if max <= 0 {
		return ctx
	}
	return context.WithValue(ctx, budgetKey{}, &queryBudget{max: max})
}

// spendRequest consumes one request from the budget carried by ctx. Sources
// call it right before sending an HTTP request.
func spendRequest(ctx context.Context) error {
	b, _ := ctx.Value(budgetKey{}).(*queryBudget)
	if b == nil {
		return nil
	}
	if b.used >= b.max {
		return ErrBudgetExceeded
	}
	b.used++
	return nil
}

// parseRetryAfter reads a Retry-After header value (delta seconds or HTTP date).
func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if secs, err := strconv.Atoi(v); err == nil {
		if secs <= 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}

var clockRe = regexp.MustCompile(`^(?:(\d{1,2}):)?(\d{1,2}):(\d{2})$`)

// parseClockSeconds turns "HH:MM:SS" / "MM:SS" into seconds (0 when malformed).
func parseClockSeconds(s string) int64 {
	m := clockRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	sec, _ := strconv.Atoi(m[3])
	total := int64(h)*3600 + int64(mi)*60 + int64(sec)
	if total <= 0 {
		return 0
	}
	return total
}

// newSourceHTTPClient is the shared client shape sources start from; each
// source owns its own instance.
func newSourceHTTPClient() *http.Client {
	return &http.Client{Timeout: 30 * time.Second}
}

// NormalizeName exposes normalizeName for callers outside the scrape package
// (e.g. manual alias editing in the server).
func NormalizeName(s string) string { return normalizeName(s) }

// normalizeName folds a person or tag name to its lookup key:
// NFKC + lowercase + all whitespace removed.
func normalizeName(s string) string {
	s = norm.NFKC.String(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch r {
		case ' ', '\t', '\n', '\r', '\u3000', '\u00a0':
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// codeKey folds a JAV number for identity comparison (NFKC, uppercase, no
// spaces or separators), so "SSIS-589" == "ssis 589" == "SSIS589".
func codeKey(s string) string {
	s = norm.NFKC.String(strings.ToUpper(strings.TrimSpace(s)))
	var b strings.Builder
	for _, r := range s {
		switch r {
		case ' ', '\t', '\n', '\r', '\u3000', '-', '_', '.':
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
