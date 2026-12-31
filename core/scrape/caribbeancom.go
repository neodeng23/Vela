package scrape

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"
)

// caribbeancomPolicy is Caribbeancom's own pacing: 2s between requests
// (Peach's default host interval), a refusal cools down from 15 minutes
// doubling to 24 hours, a 429 pauses 15 minutes (or Retry-After), and one
// work gets 3 requests.
var caribbeancomPolicy = Policy{
	HostInterval:   2 * time.Second,
	RefusePause:    15 * time.Minute,
	RefuseCap:      24 * time.Hour,
	RateLimitPause: 15 * time.Minute,
	MaxRequests:    3,
}

// Caribbeancom reads caribbeancom.com's server-rendered work page
// (moviepages/<code>/index.html, EUC-JP): h1 title, movie-spec items
// (出演 / 再生時間 / シリーズ / タグ), cover images/l_l.jpg. Only date codes
// with the "-" separator belong to Caribbeancom; the release date is written
// in the code itself (MMDDYY -> 20YY-MM-DD).
type Caribbeancom struct {
	HTTP *http.Client
	Base string // default https://www.caribbeancom.com
	slot *Slot
}

// NewCaribbeancom builds the Caribbeancom source; its host slot is shared
// through dataDir.
func NewCaribbeancom(dataDir string) *Caribbeancom {
	return &Caribbeancom{
		HTTP: newSourceHTTPClient(),
		slot: NewSlot(dataDir, "www.caribbeancom.com", caribbeancomPolicy.HostInterval),
	}
}

func (c *Caribbeancom) Name() string { return "caribbeancom" }

func (c *Caribbeancom) Policy() Policy { return caribbeancomPolicy }

func (c *Caribbeancom) base() string {
	if c.Base != "" {
		return strings.TrimRight(c.Base, "/")
	}
	return "https://www.caribbeancom.com"
}

var (
	caribCodeRe  = regexp.MustCompile(`^(?:0[1-9]|1[0-2])(?:0[1-9]|[12][0-9]|3[01])[0-9]{2}-[0-9]{2,4}$`)
	caribH1Re    = regexp.MustCompile(`(?s)<h1[^>]*>(.*?)</h1>`)
	caribSpecRe  = regexp.MustCompile(`(?s)<li class="movie-spec"[^>]*>\s*<span class="spec-title">(.*?)</span>(.*?)</li>`)
	caribLinkRe  = regexp.MustCompile(`(?s)<a\s[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	caribTagRe   = regexp.MustCompile(`<[^>]+>`)
	caribSpaceRe = regexp.MustCompile(`\s+`)
	caribRelRe   = regexp.MustCompile(`^(\d{2})(\d{2})(\d{2})-`)
)

// caribReleaseDate recovers the release date from a date code (MMDDYY-nnn).
func caribReleaseDate(code string) string {
	m := caribRelRe.FindStringSubmatch(code)
	if m == nil {
		return ""
	}
	return fmt.Sprintf("20%s-%s-%s", m[3], m[1], m[2])
}

// caribText strips tags and collapses whitespace.
func caribText(s string) string {
	s = caribTagRe.ReplaceAllString(s, " ")
	return strings.TrimSpace(caribSpaceRe.ReplaceAllString(s, " "))
}

// decodeCaribBody decodes the EUC-JP page (or passes UTF-8 through).
func decodeCaribBody(body []byte) string {
	if utf8.Valid(body) {
		return string(body)
	}
	if out, err := japanese.EUCJP.NewDecoder().Bytes(body); err == nil && utf8.Valid(out) {
		return string(out)
	}
	return string(body)
}

// Search has no search endpoint: the page URL is built from the code, and
// only "-" date codes belong to this studio.
func (c *Caribbeancom) Search(ctx context.Context, q Query) ([]Candidate, error) {
	if u := strings.TrimSpace(q.URL); u != "" {
		// Link scrape: https://www.caribbeancom.com/moviepages/<code>/index.html
		if m := caribURLCodeRe.FindStringSubmatch(u); m != nil {
			code := strings.TrimSpace(m[1])
			if caribCodeRe.MatchString(code) {
				return []Candidate{{Source: "caribbeancom", ID: code, Title: code}}, nil
			}
		}
		return nil, nil
	}
	code := strings.TrimSpace(q.Number)
	if !caribCodeRe.MatchString(code) {
		return nil, nil
	}
	return []Candidate{{Source: "caribbeancom", ID: code, Title: code}}, nil
}

var caribURLCodeRe = regexp.MustCompile(`(?i)^https?://(?:[a-z0-9-]+\.)*caribbeancom\.com/moviepages/([A-Za-z0-9_-]+)`)

func (c *Caribbeancom) Fetch(ctx context.Context, cand Candidate) (*Draft, error) {
	code := strings.TrimSpace(cand.ID)
	if !caribCodeRe.MatchString(code) {
		return nil, ErrNotFound
	}
	url := c.base() + "/moviepages/" + code + "/index.html"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	if err := spendRequest(ctx); err != nil {
		return nil, err
	}
	if err := c.slot.Wait(ctx); err != nil {
		return nil, err
	}
	resp, err := c.HTTP.Do(req)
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
			Reason:     fmt.Sprintf("caribbeancom HTTP %d", resp.StatusCode),
		}
	case http.StatusOK:
	default:
		return nil, fmt.Errorf("caribbeancom HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	page := decodeCaribBody(raw)
	if !strings.Contains(page, `"movie_id":"`+code+`"`) && !strings.Contains(page, "/moviepages/"+code+"/") {
		return nil, ErrNotFound
	}
	d := &Draft{
		Source:      "caribbeancom",
		SourceID:    code,
		URL:         c.base() + "/moviepages/" + code + "/",
		ReleaseDate: caribReleaseDate(code),
		Maker:       "カリビアンコム",
	}
	if m := caribH1Re.FindStringSubmatch(page); m != nil {
		d.Title = caribText(m[1])
	}
	for _, m := range caribSpecRe.FindAllStringSubmatch(page, 12) {
		label := caribText(m[1])
		body := m[2]
		text := caribText(body)
		switch label {
		case "出演":
			for _, l := range caribLinkRe.FindAllStringSubmatch(body, 30) {
				if !strings.Contains(l[1], "/search_act/") {
					continue
				}
				if name := caribText(l[2]); name != "" {
					d.Actors = append(d.Actors, Actor{Name: name, Gender: "female"})
				}
			}
			if len(d.Actors) == 0 && text != "" {
				for _, name := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == '、' || r == '/' }) {
					if n := strings.TrimSpace(name); n != "" {
						d.Actors = append(d.Actors, Actor{Name: n, Gender: "female"})
					}
				}
			}
		case "再生時間":
			d.DurationSec = parseClockSeconds(text)
		case "シリーズ":
			if l := caribLinkRe.FindStringSubmatch(body); l != nil {
				d.SeriesName = caribText(l[2])
			} else {
				d.SeriesName = text
			}
		case "タグ":
			for _, l := range caribLinkRe.FindAllStringSubmatch(body, 30) {
				if name := caribText(l[2]); name != "" {
					d.Tags = append(d.Tags, name)
				}
			}
		}
	}
	if strings.Contains(page, "/moviepages/"+code+"/images/l_l.jpg") {
		d.CoverURL = c.base() + "/moviepages/" + code + "/images/l_l.jpg"
	}
	if d.Title == "" {
		return nil, ErrNotFound
	}
	return d, nil
}
