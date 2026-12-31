package scrape

import (
	"context"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// javdbPolicy is javdb.com's own pacing, following what Peach measured:
// 3s between pages on javdb.com, searches are counted harder (12s between
// searches), a 403 / anti-bot refusal cools down from 15 minutes doubling up
// to 6 hours, a 429 pauses 15 minutes (or Retry-After), and one work gets
// 4 requests (search + detail + slack).
var javdbPolicy = Policy{
	HostInterval:   3 * time.Second,
	SearchInterval: 12 * time.Second,
	RefusePause:    15 * time.Minute,
	RefuseCap:      6 * time.Hour,
	RateLimitPause: 15 * time.Minute,
	MaxRequests:    4,
}

// JavDB scrapes javdb.com's server-rendered pages (search + detail), no
// cookie needed. host is rate-limited hard (Peach ADR notes: 403 means a 3–7
// day block counted per exit IP), so the source cools down through its policy.
type JavDB struct {
	HTTP *http.Client
	Base string // default https://javdb.com
	// Cookie supplies the "javdb.cookie" setting at request time (logged-in
	// session). Optional: empty keeps the anonymous fetch.
	Cookie     func(ctx context.Context) string
	slot       *Slot // javdb.com page cadence
	searchSlot *Slot // extra cadence for search pages only
}

// NewJavDB builds the JavDB source; its slots are shared through dataDir so
// the server and CLI keep one cadence on javdb.com. cookie supplies the
// "javdb.cookie" setting at request time.
func NewJavDB(dataDir string, cookie func(context.Context) string) *JavDB {
	return &JavDB{
		HTTP:       newSourceHTTPClient(),
		Cookie:     cookie,
		slot:       NewSlot(dataDir, "javdb.com", javdbPolicy.HostInterval),
		searchSlot: NewSlot(dataDir, "javdb.com-search", javdbPolicy.SearchInterval),
	}
}

func (j *JavDB) Name() string { return "javdb" }

func (j *JavDB) Policy() Policy { return javdbPolicy }

func (j *JavDB) base() string {
	if j.Base != "" {
		return strings.TrimRight(j.Base, "/")
	}
	return "https://javdb.com"
}

func (j *JavDB) get(ctx context.Context, path string, search bool) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, j.base()+path, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	if j.Cookie != nil {
		if ck := strings.TrimSpace(j.Cookie(ctx)); ck != "" {
			req.Header.Set("Cookie", ck)
		}
	}
	if err := spendRequest(ctx); err != nil {
		return "", err
	}
	if search {
		if err := j.searchSlot.Wait(ctx); err != nil {
			return "", err
		}
	}
	if err := j.slot.Wait(ctx); err != nil {
		return "", err
	}
	resp, err := j.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	// JavDB throttles search with a redirect to the login page or a 401
	// {"ok":false,"login_required":true}; following the redirect would parse a
	// login page as "no results" and record a false not_found, so any redirect
	// off the requested path is a refusal (cooldown) instead.
	if resp.Request != nil && resp.Request.URL != nil {
		want := path
		if i := strings.IndexByte(want, '?'); i >= 0 {
			want = want[:i]
		}
		if got := strings.TrimSuffix(resp.Request.URL.Path, "/"); got != strings.TrimSuffix(want, "/") {
			return "", &RateLimitError{Status: http.StatusForbidden, Reason: "javdb redirected to " + resp.Request.URL.Path}
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	text := string(body)
	switch resp.StatusCode {
	case http.StatusNotFound:
		return "", ErrNotFound
	case http.StatusUnauthorized:
		return "", &RateLimitError{Status: http.StatusUnauthorized, Reason: "javdb login required"}
	case http.StatusForbidden, http.StatusTooManyRequests:
		return "", &RateLimitError{
			Status:     resp.StatusCode,
			RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
			Reason:     fmt.Sprintf("javdb HTTP %d", resp.StatusCode),
		}
	case http.StatusOK:
	default:
		return "", fmt.Errorf("javdb HTTP %d", resp.StatusCode)
	}
	if strings.Contains(text, "Just a moment") || strings.Contains(text, "cf-challenge") || strings.Contains(text, `"login_required"`) {
		return "", &RateLimitError{Status: http.StatusForbidden, Reason: "javdb anti-bot page"}
	}
	// A real page carries its structure: search results live in .movie-list,
	// work pages have .panel-block / .current-title. Anything else is an
	// anti-bot interstitial, not a legitimately empty result.
	if search && !strings.Contains(text, `class="movie-list`) && !strings.Contains(text, `class='movie-list`) {
		return "", &RateLimitError{Status: http.StatusForbidden, Reason: "javdb search page without results list"}
	}
	if !search && !strings.Contains(text, "panel-block") && !strings.Contains(text, "current-title") {
		return "", &RateLimitError{Status: http.StatusForbidden, Reason: "javdb work page without detail fields"}
	}
	return text, nil
}

var (
	jdbSearchItem = regexp.MustCompile(`(?s)<a href="/v/([A-Za-z0-9]+)" class="box"[^>]*title="([^"]*)"[\s\S]*?<div class="video-title">\s*<strong>([^<]*)</strong>`)
	jdbCurrent    = regexp.MustCompile(`(?s)<strong class="current-title">([\s\S]*?)</strong>`)
	jdbOrigin     = regexp.MustCompile(`(?s)<span class="origin-title">([\s\S]*?)</span>`)
	jdbPanel      = regexp.MustCompile(`(?s)<div class="panel-block[^"]*">\s*<strong>([^<]+)</strong>([\s\S]*?)</div>`)
	jdbLink       = regexp.MustCompile(`(?s)<a [^>]*href="([^"]+)"[^>]*>([\s\S]*?)</a>`)
	jdbActorLink  = regexp.MustCompile(`(?s)<a ([^>]*)href="/actors/([A-Za-z0-9]+)"[^>]*>([\s\S]*?)</a>`)
	jdbCoverImg   = regexp.MustCompile(`(?s)<img[^>]*class="[^"]*video-cover[^"]*"[^>]*>`)
	jdbSrcAttr    = regexp.MustCompile(`src="([^"]+)"`)
	jdbDuration   = regexp.MustCompile(`(\d+)\s*(?:分|分钟|min)`)
	jdbTag        = regexp.MustCompile(`<[^>]+>`)
	jdbSpace      = regexp.MustCompile(`\s+`)
)

func stripTags(s string) string {
	s = jdbTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.TrimSpace(jdbSpace.ReplaceAllString(s, " "))
}

// numberKey folds a JAV number for identity comparison: separators dropped,
// uppercased, digit-run leading zeros trimmed (SSIS-0589 == SSIS-589).
func numberKey(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		switch r {
		case ' ', '\t', '\n', '\r', '\u3000', '-', '_', '.':
			continue
		}
		b.WriteRune(r)
	}
	compact := b.String()
	var out strings.Builder
	i := 0
	for i < len(compact) {
		j := i + 1
		if compact[i] >= '0' && compact[i] <= '9' {
			for j < len(compact) && compact[j] >= '0' && compact[j] <= '9' {
				j++
			}
			digits := strings.TrimLeft(compact[i:j], "0")
			if digits == "" {
				digits = "0"
			}
			out.WriteString(digits)
		} else {
			for j < len(compact) && !(compact[j] >= '0' && compact[j] <= '9') {
				j++
			}
			out.WriteString(compact[i:j])
		}
		i = j
	}
	return out.String()
}

var javdbWorkURLRe = regexp.MustCompile(`(?i)^https?://(?:[a-z0-9-]+\.)*javdb\.com/v/([A-Za-z0-9]+)`)

func (j *JavDB) Search(ctx context.Context, q Query) ([]Candidate, error) {
	if u := strings.TrimSpace(q.URL); u != "" {
		m := javdbWorkURLRe.FindStringSubmatch(u)
		if m == nil {
			return nil, nil
		}
		return []Candidate{{Source: "javdb", ID: m[1], Title: m[1]}}, nil
	}
	term := strings.TrimSpace(q.Number)
	want := numberKey(q.Number)
	if q.Manual {
		// Interactive search from the scrape dialog: the user may type a
		// free-text title instead of a number; all hits are offered and the
		// user picks one (no number filter, no auto-pick).
		if t := strings.TrimSpace(q.Title); t != "" {
			term = t
		}
		want = ""
	}
	if term == "" {
		return nil, nil
	}
	page, err := j.get(ctx, "/search?"+url.Values{"q": {term}, "f": {"all"}}.Encode(), true)
	if err != nil {
		return nil, err
	}
	var out []Candidate
	for _, m := range jdbSearchItem.FindAllStringSubmatch(page, 20) {
		id, title, number := m[1], stripTags(m[2]), strings.TrimSpace(m[3])
		if want != "" && numberKey(number) != want {
			continue
		}
		out = append(out, Candidate{Source: "javdb", ID: id, Title: title, Year: 0})
	}
	return out, nil
}

func (j *JavDB) Fetch(ctx context.Context, c Candidate) (*Draft, error) {
	page, err := j.get(ctx, "/v/"+url.PathEscape(c.ID), false)
	if err != nil {
		return nil, err
	}
	d := &Draft{
		Source:   "javdb",
		SourceID: c.ID,
		URL:      j.base() + "/v/" + c.ID,
	}
	if m := jdbCurrent.FindStringSubmatch(page); m != nil {
		d.Title = stripTags(m[1])
	}
	if m := jdbOrigin.FindStringSubmatch(page); m != nil {
		if orig := stripTags(m[1]); orig != "" {
			if d.Title == "" {
				d.Title = orig
			} else {
				d.OriginalTitle = orig
			}
		}
	}
	if m := jdbCoverImg.FindStringSubmatch(page); m != nil {
		if sm := jdbSrcAttr.FindStringSubmatch(m[0]); sm != nil {
			d.CoverURL = html.UnescapeString(sm[1])
		}
	}
	for _, m := range jdbPanel.FindAllStringSubmatch(page, 40) {
		label := strings.TrimRight(strings.TrimSpace(stripTags(m[1])), ":：")
		body := m[2]
		text := stripTags(body)
		switch label {
		case "番號", "番号":
			// identity, already matched during Search
		case "日期":
			d.ReleaseDate = firstDate(text)
		case "時長", "时长":
			if mm := jdbDuration.FindStringSubmatch(text); mm != nil {
				if mins, err := strconv.Atoi(mm[1]); err == nil && mins > 0 {
					d.DurationSec = int64(mins) * 60
				}
			}
		case "導演", "导演":
			if l := jdbLink.FindStringSubmatch(body); l != nil {
				d.Director = stripTags(l[2])
			}
		case "片商":
			if l := jdbLink.FindStringSubmatch(body); l != nil {
				d.Maker = stripTags(l[2])
			} else {
				d.Maker = text
			}
		case "發行商", "发行商":
			if l := jdbLink.FindStringSubmatch(body); l != nil {
				d.Label = stripTags(l[2])
			} else {
				d.Label = text
			}
		case "系列":
			if l := jdbLink.FindStringSubmatch(body); l != nil {
				d.SeriesName = stripTags(l[2])
			} else {
				d.SeriesName = text
			}
		case "演員", "演员":
			for _, l := range jdbActorLink.FindAllStringSubmatch(body, 40) {
				name := stripTags(l[3])
				if name == "" {
					continue
				}
				gender := "male"
				if strings.Contains(l[1], "actor-female") {
					gender = "female"
				}
				d.Actors = append(d.Actors, Actor{Name: name, Gender: gender, SourceID: l[2]})
			}
		case "類別", "类别":
			for _, l := range jdbLink.FindAllStringSubmatch(body, 40) {
				if !strings.Contains(l[1], "/tags") {
					continue
				}
				if name := stripTags(l[2]); name != "" {
					d.Tags = append(d.Tags, name)
				}
			}
		}
	}
	if d.Title == "" {
		return nil, ErrNotFound
	}
	return d, nil
}

func firstDate(s string) string {
	// take a YYYY-MM-DD looking token if present, else the trimmed text
	for i := 0; i+10 <= len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' && s[i+4] == '-' && s[i+7] == '-' {
			return s[i : i+10]
		}
	}
	return strings.TrimSpace(s)
}
