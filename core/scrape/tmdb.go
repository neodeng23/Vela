package scrape

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// defaultTMDBKey is the public API key bundled with Jellyfin's TMDB provider
// (06-architecture-checklist: 内置 Jellyfin 同款公共默认 key); a user can
// override it in the tmdb.api_key setting.
const defaultTMDBKey = "4219e299c89411838049ab0dab19ebd5"

// tmdbPolicy is TMDB's own pacing: 250ms between API requests, a refusal
// cools down from 1 minute doubling to 30 minutes, a 429 without Retry-After
// pauses 1 minute, and one work gets 64 requests: search + detail + one
// seasons/{n} episode list per season of a series.
var tmdbPolicy = Policy{
	HostInterval:   250 * time.Millisecond,
	RefusePause:    time.Minute,
	RefuseCap:      30 * time.Minute,
	RateLimitPause: time.Minute,
	MaxRequests:    64,
}

// TMDB is the movie / series source (TMDB v3 API, zh-CN).
type TMDB struct {
	HTTP    *http.Client
	Key     func(ctx context.Context) string
	baseURL string
	imgBase string
	slot    *Slot
}

// NewTMDB builds the TMDB source; each instance owns its own HTTP client
// and host slot.
func NewTMDB(key func(ctx context.Context) string, dataDir string) *TMDB {
	return &TMDB{
		HTTP: newSourceHTTPClient(),
		Key:  key,
		slot: NewSlot(dataDir, "api.themoviedb.org", tmdbPolicy.HostInterval),
	}
}

func (t *TMDB) Name() string { return "tmdb" }

func (t *TMDB) Policy() Policy { return tmdbPolicy }

func (t *TMDB) key(ctx context.Context) string {
	if t.Key != nil {
		if k := t.Key(ctx); k != "" {
			return k
		}
	}
	return defaultTMDBKey
}

func (t *TMDB) base() string {
	if t.baseURL != "" {
		return t.baseURL
	}
	return "https://api.themoviedb.org/3"
}

func (t *TMDB) images() string {
	if t.imgBase != "" {
		return t.imgBase
	}
	return "https://image.tmdb.org/t/p/original"
}

func (t *TMDB) get(ctx context.Context, path string, q url.Values, out any) error {
	q.Set("api_key", t.key(ctx))
	q.Set("language", "zh-CN")
	u := t.base() + path + "?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if err := spendRequest(ctx); err != nil {
		return err
	}
	if err := t.slot.Wait(ctx); err != nil {
		return err
	}
	resp, err := t.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	switch resp.StatusCode {
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusTooManyRequests:
		return &RateLimitError{
			Status:     resp.StatusCode,
			RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
			Reason:     "tmdb HTTP 429",
		}
	case http.StatusForbidden:
		return &RateLimitError{Status: resp.StatusCode, Reason: "tmdb HTTP 403"}
	case http.StatusOK:
	default:
		return fmt.Errorf("tmdb HTTP %d", resp.StatusCode)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("tmdb decode: %w", err)
	}
	return nil
}

var tmdbURLRe = regexp.MustCompile(`(?i)^https?://(?:[a-z0-9-]+\.)*themoviedb\.org/(?:(?:[a-z]{2}(?:-[a-z]{2})?)/)?(movie|tv)/(\d+)`)

func (t *TMDB) Search(ctx context.Context, q Query) ([]Candidate, error) {
	if u := strings.TrimSpace(q.URL); u != "" {
		// Link scrape: https://www.themoviedb.org/movie/<id> or /tv/<id>
		m := tmdbURLRe.FindStringSubmatch(u)
		if m == nil {
			return nil, nil
		}
		return []Candidate{{Source: "tmdb", ID: m[1] + ":" + m[2]}}, nil
	}
	if strings.TrimSpace(q.Title) == "" {
		return nil, nil
	}
	typ := "movie"
	if q.Kind == KindSeries {
		typ = "tv"
	}
	params := url.Values{"query": {q.Title}}
	if q.Year > 0 {
		if typ == "movie" {
			params.Set("year", strconv.Itoa(q.Year))
		} else {
			params.Set("first_air_date_year", strconv.Itoa(q.Year))
		}
	}
	var doc struct {
		Results []struct {
			ID            int64  `json:"id"`
			Title         string `json:"title"`
			Name          string `json:"name"`
			OriginalTitle string `json:"original_title"`
			OriginalName  string `json:"original_name"`
			ReleaseDate   string `json:"release_date"`
			FirstAirDate  string `json:"first_air_date"`
			PosterPath    string `json:"poster_path"`
			Overview      string `json:"overview"`
		} `json:"results"`
	}
	if err := t.get(ctx, "/search/"+typ, params, &doc); err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(doc.Results))
	for _, r := range doc.Results {
		title := r.Title
		if title == "" {
			title = r.Name
		}
		date := r.ReleaseDate
		if date == "" {
			date = r.FirstAirDate
		}
		year := 0
		if len(date) >= 4 {
			year, _ = strconv.Atoi(date[:4])
		}
		out = append(out, Candidate{
			Source:    "tmdb",
			ID:        fmt.Sprintf("%s:%d", typ, r.ID),
			Title:     title,
			Year:      year,
			Overview:  r.Overview,
			PosterURL: t.thumbURL(r.PosterPath),
		})
	}
	return out, nil
}

// thumbURL builds a small poster URL (w342) for candidate lists.
func (t *TMDB) thumbURL(path string) string {
	if path == "" {
		return ""
	}
	return strings.TrimSuffix(t.images(), "/original") + "/w342" + path
}

type tmdbCredits struct {
	Cast []struct {
		Name      string `json:"name"`
		Character string `json:"character"`
		Order     int    `json:"order"`
	} `json:"cast"`
	Crew []struct {
		Name string `json:"name"`
		Job  string `json:"job"`
	} `json:"crew"`
}

func (t *TMDB) Fetch(ctx context.Context, c Candidate) (*Draft, error) {
	typ, rest, ok := strings.Cut(c.ID, ":")
	if !ok || rest == "" || (typ != "movie" && typ != "tv") {
		return nil, ErrNotFound
	}
	if typ == "movie" {
		return t.fetchMovie(ctx, rest)
	}
	return t.fetchTV(ctx, rest)
}

func (t *TMDB) fetchMovie(ctx context.Context, id string) (*Draft, error) {
	var m struct {
		ID            int64   `json:"id"`
		Title         string  `json:"title"`
		OriginalTitle string  `json:"original_title"`
		Overview      string  `json:"overview"`
		Tagline       string  `json:"tagline"`
		Homepage      string  `json:"homepage"`
		ReleaseDate   string  `json:"release_date"`
		Runtime       int     `json:"runtime"`
		VoteAverage   float64 `json:"vote_average"`
		PosterPath    string  `json:"poster_path"`
		IMDbID        string  `json:"imdb_id"`
		Status        string  `json:"status"`
		Genres        []struct {
			Name string `json:"name"`
		} `json:"genres"`
		ProductionCompanies []struct {
			Name string `json:"name"`
		} `json:"production_companies"`
		ProductionCountries []struct {
			ISO31661 string `json:"iso_3166_1"`
		} `json:"production_countries"`
		Credits     tmdbCredits `json:"credits"`
		ExternalIDs struct {
			IMDbID string `json:"imdb_id"`
		} `json:"external_ids"`
		ReleaseDates struct {
			Results []struct {
				ISO31661     string `json:"iso_3166_1"`
				ReleaseDates []struct {
					Certification string `json:"certification"`
				} `json:"release_dates"`
			} `json:"results"`
		} `json:"release_dates"`
	}
	params := url.Values{"append_to_response": {"credits,release_dates,external_ids"}}
	if err := t.get(ctx, "/movie/"+id, params, &m); err != nil {
		return nil, err
	}
	if m.ID == 0 {
		return nil, ErrNotFound
	}
	d := &Draft{
		Source:        "tmdb",
		SourceID:      fmt.Sprintf("movie:%d", m.ID),
		URL:           fmt.Sprintf("https://www.themoviedb.org/movie/%d", m.ID),
		Title:         m.Title,
		OriginalTitle: m.OriginalTitle,
		ReleaseDate:   m.ReleaseDate,
		Synopsis:      m.Overview,
		Tagline:       m.Tagline,
		HomepageURL:   m.Homepage,
		CriticRating:  m.VoteAverage,
		TMDBID:        fmt.Sprintf("movie:%d", m.ID),
		ExternalIDs:   map[string]string{"tmdb": fmt.Sprintf("movie:%d", m.ID)},
		CoverURL:      t.imgURL(m.PosterPath),
	}
	if d.Title == "" {
		d.Title = m.OriginalTitle
	}
	if m.Runtime > 0 {
		d.DurationSec = int64(m.Runtime) * 60
	}
	if m.IMDbID != "" {
		d.IMDbID = m.IMDbID
	} else if m.ExternalIDs.IMDbID != "" {
		d.IMDbID = m.ExternalIDs.IMDbID
	}
	if d.IMDbID != "" {
		d.ExternalIDs["imdb"] = d.IMDbID
	}
	for _, g := range m.Genres {
		if g.Name != "" {
			d.Genres = append(d.Genres, g.Name)
		}
	}
	for _, p := range m.ProductionCompanies {
		if p.Name != "" {
			d.ProductionCompanies = append(d.ProductionCompanies, p.Name)
		}
	}
	for _, p := range m.ProductionCountries {
		if p.ISO31661 != "" {
			d.ProductionCountries = append(d.ProductionCountries, p.ISO31661)
		}
	}
	d.OfficialRating = pickCertification(m.ReleaseDates.Results)
	d.Actors = append(d.Actors, creditsActors(m.Credits, "actor")...)
	return d, nil
}

func (t *TMDB) fetchTV(ctx context.Context, id string) (*Draft, error) {
	var m struct {
		ID             int64   `json:"id"`
		Name           string  `json:"name"`
		OriginalName   string  `json:"original_name"`
		Overview       string  `json:"overview"`
		Tagline        string  `json:"tagline"`
		Homepage       string  `json:"homepage"`
		FirstAirDate   string  `json:"first_air_date"`
		LastAirDate    string  `json:"last_air_date"`
		Status         string  `json:"status"`
		VoteAverage    float64 `json:"vote_average"`
		PosterPath     string  `json:"poster_path"`
		EpisodeRunTime []int   `json:"episode_run_time"`
		Genres         []struct {
			Name string `json:"name"`
		} `json:"genres"`
		Networks []struct {
			Name string `json:"name"`
		} `json:"networks"`
		ProductionCompanies []struct {
			Name string `json:"name"`
		} `json:"production_companies"`
		ProductionCountries []struct {
			ISO31661 string `json:"iso_3166_1"`
		} `json:"production_countries"`
		// aggregate_credits is the TV cast/crew across all seasons;
		// credits.cast only lists the latest season's regulars.
		AggregateCredits tmdbAggregateCredits `json:"aggregate_credits"`
		ExternalIDs      struct {
			IMDbID string `json:"imdb_id"`
		} `json:"external_ids"`
		ContentRatings struct {
			Results []struct {
				ISO31661 string `json:"iso_3166_1"`
				Rating   string `json:"rating"`
			} `json:"results"`
		} `json:"content_ratings"`
		Seasons []struct {
			SeasonNumber int    `json:"season_number"`
			Name         string `json:"name"`
			Overview     string `json:"overview"`
			AirDate      string `json:"air_date"`
			EpisodeCount int    `json:"episode_count"`
			PosterPath   string `json:"poster_path"`
		} `json:"seasons"`
	}
	params := url.Values{"append_to_response": {"aggregate_credits,content_ratings,external_ids"}}
	if err := t.get(ctx, "/tv/"+id, params, &m); err != nil {
		return nil, err
	}
	if m.ID == 0 {
		return nil, ErrNotFound
	}
	d := &Draft{
		Source:        "tmdb",
		SourceID:      fmt.Sprintf("tv:%d", m.ID),
		URL:           fmt.Sprintf("https://www.themoviedb.org/tv/%d", m.ID),
		Title:         m.Name,
		OriginalTitle: m.OriginalName,
		ReleaseDate:   m.FirstAirDate,
		Synopsis:      m.Overview,
		Tagline:       m.Tagline,
		HomepageURL:   m.Homepage,
		CriticRating:  m.VoteAverage,
		TMDBID:        fmt.Sprintf("tv:%d", m.ID),
		ExternalIDs:   map[string]string{"tmdb": fmt.Sprintf("tv:%d", m.ID)},
		CoverURL:      t.imgURL(m.PosterPath),
		Status:        mapTVStatus(m.Status),
	}
	if d.Title == "" {
		d.Title = m.OriginalName
	}
	if len(m.EpisodeRunTime) > 0 && m.EpisodeRunTime[0] > 0 {
		d.DurationSec = int64(m.EpisodeRunTime[0]) * 60
	}
	if m.ExternalIDs.IMDbID != "" {
		d.IMDbID = m.ExternalIDs.IMDbID
		d.ExternalIDs["imdb"] = d.IMDbID
	}
	if d.Status == "ended" && m.LastAirDate != "" {
		d.EndDate = m.LastAirDate
	}
	for _, g := range m.Genres {
		if g.Name != "" {
			d.Genres = append(d.Genres, g.Name)
		}
	}
	for _, n := range m.Networks {
		if n.Name != "" {
			d.ProductionCompanies = append(d.ProductionCompanies, n.Name)
		}
	}
	if len(d.ProductionCompanies) == 0 {
		for _, p := range m.ProductionCompanies {
			if p.Name != "" {
				d.ProductionCompanies = append(d.ProductionCompanies, p.Name)
			}
		}
	}
	for _, p := range m.ProductionCountries {
		if p.ISO31661 != "" {
			d.ProductionCountries = append(d.ProductionCountries, p.ISO31661)
		}
	}
	d.OfficialRating = pickContentRating(m.ContentRatings.Results)
	d.Actors = append(d.Actors, aggregateCreditsActors(m.AggregateCredits)...)
	for _, s := range m.Seasons {
		if s.SeasonNumber <= 0 {
			continue
		}
		d.Seasons = append(d.Seasons, Season{
			Number:       s.SeasonNumber,
			Name:         s.Name,
			Overview:     s.Overview,
			AirDate:      s.AirDate,
			EpisodeCount: s.EpisodeCount,
			PosterURL:    t.imgURL(s.PosterPath),
		})
	}
	for i := range d.Seasons {
		if d.Seasons[i].EpisodeCount <= 0 {
			continue
		}
		eps, err := t.fetchSeasonEpisodes(ctx, id, d.Seasons[i].Number)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		d.Seasons[i].Episodes = eps
	}
	return d, nil
}

// fetchSeasonEpisodes lists one season's episodes (TMDB seasons/{n}), the
// batch episode-skeleton source: one request per season, never one per episode.
func (t *TMDB) fetchSeasonEpisodes(ctx context.Context, id string, season int) ([]Episode, error) {
	var doc struct {
		Episodes []struct {
			EpisodeNumber int    `json:"episode_number"`
			Name          string `json:"name"`
			Overview      string `json:"overview"`
			AirDate       string `json:"air_date"`
			StillPath     string `json:"still_path"`
			Runtime       int    `json:"runtime"`
		} `json:"episodes"`
	}
	if err := t.get(ctx, fmt.Sprintf("/tv/%s/season/%d", id, season), url.Values{}, &doc); err != nil {
		return nil, err
	}
	out := make([]Episode, 0, len(doc.Episodes))
	for _, e := range doc.Episodes {
		if e.EpisodeNumber <= 0 {
			continue
		}
		out = append(out, Episode{
			Number:     e.EpisodeNumber,
			Title:      e.Name,
			Overview:   e.Overview,
			AirDate:    e.AirDate,
			StillURL:   t.imgURL(e.StillPath),
			RuntimeSec: int64(e.Runtime) * 60,
		})
	}
	return out, nil
}

func (t *TMDB) imgURL(path string) string {
	if path == "" {
		return ""
	}
	if strings.HasPrefix(path, "http") {
		return path
	}
	return t.images() + path
}

func mapTVStatus(s string) string {
	switch s {
	case "Returning Series", "In Production", "Pilot":
		return "continuing"
	case "Ended", "Canceled":
		return "ended"
	case "Planned":
		return "upcoming"
	}
	return ""
}

func pickCertification(results []struct {
	ISO31661     string `json:"iso_3166_1"`
	ReleaseDates []struct {
		Certification string `json:"certification"`
	} `json:"release_dates"`
}) string {
	for _, country := range []string{"CN", "US"} {
		for _, r := range results {
			if r.ISO31661 != country {
				continue
			}
			for _, rd := range r.ReleaseDates {
				if rd.Certification != "" {
					return rd.Certification
				}
			}
		}
	}
	return ""
}

func pickContentRating(results []struct {
	ISO31661 string `json:"iso_3166_1"`
	Rating   string `json:"rating"`
}) string {
	for _, country := range []string{"CN", "US"} {
		for _, r := range results {
			if r.ISO31661 == country && r.Rating != "" {
				return r.Rating
			}
		}
	}
	return ""
}

// tmdbAggregateCredits is TMDB's aggregate_credits block (TV): the cast and
// crew across every season, with per-person roles/jobs lists.
type tmdbAggregateCredits struct {
	Cast []struct {
		Name  string `json:"name"`
		Order int    `json:"order"`
		Roles []struct {
			Character string `json:"character"`
		} `json:"roles"`
	} `json:"cast"`
	Crew []struct {
		Name string `json:"name"`
		Jobs []struct {
			Job string `json:"job"`
		} `json:"jobs"`
	} `json:"crew"`
}

// aggregateCreditsActors maps aggregate_credits the same way creditsActors
// maps credits: first 20 cast plus director / writer crew. For TV this is the
// whole-run cast (credits.cast only lists the latest season's regulars).
func aggregateCreditsActors(c tmdbAggregateCredits) []Actor {
	var out []Actor
	for i, a := range c.Cast {
		if i >= 20 {
			break
		}
		if strings.TrimSpace(a.Name) == "" {
			continue
		}
		character := ""
		if len(a.Roles) > 0 {
			character = a.Roles[0].Character
		}
		out = append(out, Actor{Name: a.Name, Character: character, Role: "actor", Order: a.Order})
	}
	writers := 0
	for _, cw := range c.Crew {
		if strings.TrimSpace(cw.Name) == "" {
			continue
		}
		director, writer := false, false
		for _, j := range cw.Jobs {
			switch j.Job {
			case "Director":
				director = true
			case "Writer", "Screenplay":
				writer = true
			}
		}
		switch {
		case director:
			out = append(out, Actor{Name: cw.Name, Role: "director", Order: 1000})
		case writer && writers < 3:
			out = append(out, Actor{Name: cw.Name, Role: "writer", Order: 1100 + writers})
			writers++
		}
	}
	return out
}

// creditsActors maps TMDB credits: cast (first 20) plus director / writer crew.
func creditsActors(c tmdbCredits, castRole string) []Actor {
	var out []Actor
	for i, a := range c.Cast {
		if i >= 20 {
			break
		}
		if strings.TrimSpace(a.Name) == "" {
			continue
		}
		out = append(out, Actor{
			Name: a.Name, Gender: "", Character: a.Character,
			Role: castRole, Order: a.Order,
		})
	}
	writers := 0
	for _, cw := range c.Crew {
		if strings.TrimSpace(cw.Name) == "" {
			continue
		}
		switch cw.Job {
		case "Director":
			out = append(out, Actor{Name: cw.Name, Role: "director", Order: 1000})
		case "Writer", "Screenplay":
			if writers < 3 {
				out = append(out, Actor{Name: cw.Name, Role: "writer", Order: 1100 + writers})
				writers++
			}
		}
	}
	return out
}
