// Package scrape implements Vela's metadata scraping pipeline: a small source
// framework (route order + per-field settlement priority + source cooldown)
// and the first sources — TMDB (movies / series), JavDB and DMM (JAV).
package scrape

import (
	"context"
	"errors"
	"strings"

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

// ErrRateLimited means the source answered with 403/429 or an anti-bot page;
// the source cools down (2^strikes minutes, capped at 24h).
var ErrRateLimited = errors.New("scrape: rate limited")

// Query is the lookup key derived from a work.
type Query struct {
	Kind   Kind
	Number string // JAV number (identity key; keeps the casing stored in DB)
	Title  string
	Year   int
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

// Candidate is a search hit; Fetch resolves it into a Draft.
type Candidate struct {
	Source string
	ID     string
	Title  string
	Year   int
}

// Scraper is one metadata source.
type Scraper interface {
	Name() string
	Search(ctx context.Context, q Query) ([]Candidate, error)
	Fetch(ctx context.Context, c Candidate) (*Draft, error)
}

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
