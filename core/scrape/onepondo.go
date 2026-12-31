package scrape

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// onepondoPolicy is 1pondo.tv's own pacing: 2s between requests (Peach's
// default host interval), a refusal cools down from 15 minutes doubling to 24
// hours, a 429 pauses 15 minutes (or Retry-After), and one work gets 3 requests.
var onepondoPolicy = Policy{
	HostInterval:   2 * time.Second,
	RefusePause:    15 * time.Minute,
	RefuseCap:      24 * time.Hour,
	RateLimitPause: 15 * time.Minute,
	MaxRequests:    3,
}

// OnePondo reads 1pondo.tv's public work JSON
// (dyn/phpauto/movie_details/movie_id/<id>.json): one request gives title,
// description, actresses (Japanese + romaji), series, release date, runtime
// (seconds), tags and the 16:9 still used as cover. Delisted works answer 404.
// Only date codes with the "_" separator belong to 1pondo's family.
type OnePondo struct {
	HTTP *http.Client
	Base string // default https://www.1pondo.tv
	slot *Slot
}

// NewOnePondo builds the 1pondo source; its host slot is shared through dataDir.
func NewOnePondo(dataDir string) *OnePondo {
	return &OnePondo{
		HTTP: newSourceHTTPClient(),
		slot: NewSlot(dataDir, "www.1pondo.tv", onepondoPolicy.HostInterval),
	}
}

func (o *OnePondo) Name() string { return "1pondo" }

func (o *OnePondo) Policy() Policy { return onepondoPolicy }

func (o *OnePondo) base() string {
	if o.Base != "" {
		return strings.TrimRight(o.Base, "/")
	}
	return "https://www.1pondo.tv"
}

var onePondoCodeRe = regexp.MustCompile(`^(?:0[1-9]|1[0-2])(?:0[1-9]|[12][0-9]|3[01])[0-9]{2}_[0-9]{2,4}$`)

// Search has no search endpoint: the JSON lookup is by code, and only "_"
// date codes belong to this studio, so the query itself is the candidate.
func (o *OnePondo) Search(ctx context.Context, q Query) ([]Candidate, error) {
	if u := strings.TrimSpace(q.URL); u != "" {
		// Link scrape: https://www.1pondo.tv/movies/<code>/ names the code.
		if m := onepondoURLCodeRe.FindStringSubmatch(u); m != nil {
			code := strings.TrimSpace(m[1])
			if onePondoCodeRe.MatchString(code) {
				return []Candidate{{Source: "1pondo", ID: code, Title: code}}, nil
			}
		}
		return nil, nil
	}
	code := strings.TrimSpace(q.Number)
	if !onePondoCodeRe.MatchString(code) {
		return nil, nil
	}
	return []Candidate{{Source: "1pondo", ID: code, Title: code}}, nil
}

var onepondoURLCodeRe = regexp.MustCompile(`(?i)^https?://(?:[a-z0-9-]+\.)*1pondo\.tv/movies/([A-Za-z0-9_]+)`)

// flexFloat accepts a JSON number or a numeric string.
type flexFloat float64

func (f *flexFloat) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" {
		*f = 0
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return err
	}
	*f = flexFloat(v)
	return nil
}

type onePondoWork struct {
	MovieID     string    `json:"MovieID"`
	Title       string    `json:"Title"`
	Desc        string    `json:"Desc"`
	Release     string    `json:"Release"`
	Duration    flexFloat `json:"Duration"` // seconds
	Series      string    `json:"Series"`
	ActressesJa []string  `json:"ActressesJa"`
	Actors      string    `json:"Actor"`
	Tags        []string  `json:"UCNAME"`
	ThumbUltra  string    `json:"ThumbUltra"`
	ThumbHigh   string    `json:"ThumbHigh"`
	ThumbMed    string    `json:"ThumbMed"`
	ThumbLow    string    `json:"ThumbLow"`
	MovieThumb  string    `json:"MovieThumb"`
}

func (w *onePondoWork) cover() string {
	for _, u := range []string{w.ThumbUltra, w.ThumbHigh, w.ThumbMed, w.ThumbLow, w.MovieThumb} {
		if u = strings.TrimSpace(u); u != "" {
			return u
		}
	}
	return ""
}

func (o *OnePondo) Fetch(ctx context.Context, c Candidate) (*Draft, error) {
	code := strings.TrimSpace(c.ID)
	if !onePondoCodeRe.MatchString(code) {
		return nil, ErrNotFound
	}
	url := o.base() + "/dyn/phpauto/movie_details/movie_id/" + code + ".json"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "application/json")
	if err := spendRequest(ctx); err != nil {
		return nil, err
	}
	if err := o.slot.Wait(ctx); err != nil {
		return nil, err
	}
	resp, err := o.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return nil, ErrNotFound
	case http.StatusForbidden, http.StatusTooManyRequests:
		return nil, &RateLimitError{
			Status:     resp.StatusCode,
			RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
			Reason:     fmt.Sprintf("1pondo HTTP %d", resp.StatusCode),
		}
	case http.StatusOK:
	default:
		return nil, fmt.Errorf("1pondo HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var w onePondoWork
	if err := json.Unmarshal(body, &w); err != nil {
		return nil, fmt.Errorf("1pondo decode: %w", err)
	}
	if strings.TrimSpace(w.MovieID) != code {
		return nil, ErrNotFound
	}
	d := &Draft{
		Source:      "1pondo",
		SourceID:    code,
		URL:         o.base() + "/movies/" + code + "/",
		Title:       strings.TrimSpace(w.Title),
		Synopsis:    strings.TrimSpace(w.Desc),
		ReleaseDate: strings.TrimSpace(w.Release),
		DurationSec: int64(w.Duration),
		SeriesName:  strings.TrimSpace(w.Series),
		Maker:       "一本道",
		CoverURL:    w.cover(),
		Tags:        cleanNames(w.Tags),
	}
	for _, name := range w.ActressesJa {
		if n := strings.TrimSpace(name); n != "" {
			d.Actors = append(d.Actors, Actor{Name: n, Gender: "female"})
		}
	}
	if len(d.Actors) == 0 && strings.TrimSpace(w.Actors) != "" {
		for _, name := range strings.FieldsFunc(w.Actors, func(r rune) bool { return r == ',' || r == '、' || r == '，' }) {
			if n := strings.TrimSpace(name); n != "" {
				d.Actors = append(d.Actors, Actor{Name: n, Gender: "female"})
			}
		}
	}
	return d, nil
}

func cleanNames(in []string) []string {
	var out []string
	for _, s := range in {
		if n := strings.TrimSpace(s); n != "" {
			out = append(out, n)
		}
	}
	return out
}
