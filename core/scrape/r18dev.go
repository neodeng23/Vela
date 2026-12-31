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
	"strings"
	"time"
)

// r18devPolicy is r18.dev's own pacing: 2s between requests (Peach's default
// host interval for r18.dev), a refusal (403 / anti-bot page) cools down from
// 15 minutes doubling to 24 hours, a 429 pauses 15 minutes (or Retry-After),
// and one work gets 3 requests (detail + combined + slack).
var r18devPolicy = Policy{
	HostInterval:   2 * time.Second,
	RefusePause:    15 * time.Minute,
	RefuseCap:      24 * time.Hour,
	RateLimitPause: 15 * time.Minute,
	MaxRequests:    3,
}

// r18devUA is the honest client UA for r18.dev: its Cloudflare rule
// challenges browser-looking UAs without a matching TLS fingerprint
// (2026-12-24 measured: Chrome UA 403 challenge, "vela/0.1" / curl 200).
const r18devUA = "vela/0.1"

// R18Dev reads r18.dev's work JSON (a mirror of DMM's digital catalogue):
// dvd_id=<code> gives the entry (release date, maker, cover, genres, runtime
// in English), then combined=<content_id> gives the Japanese spellings
// (title_ja, series_name_ja, actresses name_kanji, categories name_ja).
//
// Per Peach's rules the Japanese-only fields (title, series, actresses) are
// not filled from the English side when combined is unavailable; release
// date, maker, label, cover and genres come from the dvd_id entry either way.
type R18Dev struct {
	HTTP *http.Client
	Base string // default https://r18.dev
	slot *Slot
}

// NewR18Dev builds the r18.dev source; its host slot is shared through dataDir.
func NewR18Dev(dataDir string) *R18Dev {
	return &R18Dev{
		HTTP: newSourceHTTPClient(),
		slot: NewSlot(dataDir, "r18.dev", r18devPolicy.HostInterval),
	}
}

func (r *R18Dev) Name() string { return "r18dev" }

func (r *R18Dev) Policy() Policy { return r18devPolicy }

func (r *R18Dev) base() string {
	if r.Base != "" {
		return strings.TrimRight(r.Base, "/")
	}
	return "https://r18.dev"
}

// r18URLCodeRe pulls dvd_id out of an r18.dev detail URL:
// https://r18.dev/videos/vod/movies/detail/-/dvd_id=SSIS-001/
var r18URLCodeRe = regexp.MustCompile(`(?i)^https?://(?:[a-z0-9-]+\.)*r18\.dev/\S*?dvd_id=([A-Za-z0-9_-]+)`)

// Search has no search endpoint: the dvd_id lookup is by code, so the query
// itself is the only candidate; Fetch decides whether the entry exists.
func (r *R18Dev) Search(ctx context.Context, q Query) ([]Candidate, error) {
	if u := strings.TrimSpace(q.URL); u != "" {
		m := r18URLCodeRe.FindStringSubmatch(u)
		if m == nil {
			return nil, nil
		}
		return []Candidate{{Source: "r18dev", ID: m[1], Title: m[1]}}, nil
	}
	code := strings.TrimSpace(q.Number)
	if code == "" {
		return nil, nil
	}
	return []Candidate{{Source: "r18dev", ID: code, Title: code}}, nil
}

type r18Detail struct {
	ContentID      string `json:"content_id"`
	Title          string `json:"title"`
	ReleaseDate    string `json:"release_date"`
	RuntimeMinutes int    `json:"runtime_minutes"`
	Director       string `json:"director"`
	Maker          struct {
		Name string `json:"name"`
	} `json:"maker"`
	Label struct {
		Name string `json:"name"`
	} `json:"label"`
	Series struct {
		Name string `json:"name"`
	} `json:"series"`
	Actresses []struct {
		Name string `json:"name"`
	} `json:"actresses"`
	Categories []struct {
		Name string `json:"name"`
	} `json:"categories"`
	Images struct {
		JacketImage struct {
			Large  string `json:"large"`
			Large2 string `json:"large2"`
		} `json:"jacket_image"`
	} `json:"images"`
}

func (d *r18Detail) cover() string {
	// {"large": " ", "large2": "https://…pl.jpg"}: an empty slot holds a space.
	for _, u := range []string{d.Images.JacketImage.Large, d.Images.JacketImage.Large2} {
		if u = strings.TrimSpace(u); u != "" {
			return u
		}
	}
	return ""
}

type r18Combined struct {
	ContentID    string `json:"content_id"`
	TitleJa      string `json:"title_ja"`
	SeriesNameJa string `json:"series_name_ja"`
	Directors    []struct {
		NameKanji string `json:"name_kanji"`
	} `json:"directors"`
	Actresses []struct {
		NameKanji string `json:"name_kanji"`
	} `json:"actresses"`
	Actors []struct {
		NameKanji string `json:"name_kanji"`
	} `json:"actors"`
	Categories []struct {
		NameJa string `json:"name_ja"`
		NameEn string `json:"name_en"`
	} `json:"categories"`
}

func collapseSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

func (r *R18Dev) getJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.base()+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", r18devUA)
	req.Header.Set("Accept", "application/json")
	if err := spendRequest(ctx); err != nil {
		return err
	}
	if err := r.slot.Wait(ctx); err != nil {
		return err
	}
	resp, err := r.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusForbidden, http.StatusTooManyRequests:
		return &RateLimitError{
			Status:     resp.StatusCode,
			RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
			Reason:     fmt.Sprintf("r18dev HTTP %d", resp.StatusCode),
		}
	case http.StatusOK:
	default:
		return fmt.Errorf("r18dev HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("r18dev decode: %w", err)
	}
	return nil
}

func (r *R18Dev) Fetch(ctx context.Context, c Candidate) (*Draft, error) {
	code := strings.TrimSpace(c.ID)
	if code == "" {
		return nil, ErrNotFound
	}
	var detail r18Detail
	if err := r.getJSON(ctx, "/videos/vod/movies/detail/-/dvd_id="+url.PathEscape(code)+"/json", &detail); err != nil {
		return nil, err
	}
	if detail.ContentID == "" {
		return nil, ErrNotFound
	}
	if len(dmmMatchingCIDs(code, []string{detail.ContentID})) == 0 {
		return nil, fmt.Errorf("r18dev: content_id %q does not identify %q", detail.ContentID, code)
	}
	d := &Draft{
		Source:      "r18dev",
		SourceID:    detail.ContentID,
		URL:         r.base() + "/videos/vod/movies/detail/-/dvd_id=" + url.PathEscape(code) + "/",
		ReleaseDate: detail.ReleaseDate,
		Maker:       strings.TrimSpace(detail.Maker.Name),
		Label:       strings.TrimSpace(detail.Label.Name),
		Director:    strings.TrimSpace(detail.Director),
		CoverURL:    detail.cover(),
	}
	if detail.RuntimeMinutes > 0 {
		d.DurationSec = int64(detail.RuntimeMinutes) * 60
	}
	for _, c := range detail.Categories {
		if n := strings.TrimSpace(c.Name); n != "" {
			d.Tags = append(d.Tags, n)
		}
	}

	var comb r18Combined
	err := r.getJSON(ctx, "/videos/vod/movies/detail/-/combined="+url.PathEscape(detail.ContentID)+"/json", &comb)
	var rl *RateLimitError
	switch {
	case err == nil && comb.ContentID == detail.ContentID:
		d.Title = collapseSpace(comb.TitleJa)
		d.SeriesName = collapseSpace(comb.SeriesNameJa)
		for _, dr := range comb.Directors {
			if n := collapseSpace(dr.NameKanji); n != "" {
				d.Director = n
				break
			}
		}
		d.Actors = nil
		for _, a := range comb.Actresses {
			if n := collapseSpace(a.NameKanji); n != "" {
				d.Actors = append(d.Actors, Actor{Name: n, Gender: "female"})
			}
		}
		for _, a := range comb.Actors {
			if n := collapseSpace(a.NameKanji); n != "" {
				d.Actors = append(d.Actors, Actor{Name: n, Gender: "male"})
			}
		}
		var jaTags []string
		for _, cat := range comb.Categories {
			if n := strings.TrimSpace(cat.NameJa); n != "" {
				jaTags = append(jaTags, n)
			}
		}
		if len(jaTags) > 0 {
			d.Tags = jaTags
		}
	case errors.As(err, &rl):
		// A refusal must cool the host down instead of hiding behind a partial draft.
		return nil, err
	default:
		// combined unavailable or for another work: keep the dvd_id fields,
		// leave the Japanese-only fields (title, series, actresses) empty.
	}
	return d, nil
}
