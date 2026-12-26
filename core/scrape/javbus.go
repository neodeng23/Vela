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

// javbusPolicy is javbus.com's own pacing (Peach: default 2s host interval;
// JavBus does not count per exit IP, the age gate is passed by the saved
// cookie): refusal 15m doubling to 24h, 429 15m (or Retry-After). The budget
// of 8 covers a work lookup and a performer lookup that may try several
// alias spellings (name + aliases + search + star page).
var javbusPolicy = Policy{
	HostInterval:   2 * time.Second,
	RefusePause:    15 * time.Minute,
	RefuseCap:      24 * time.Hour,
	RateLimitPause: 15 * time.Minute,
	MaxRequests:    8,
}

// JavBus scrapes javbus.com work pages (URL is /<code>). The work page sits
// behind an age-verification door that needs a browser cookie (setting
// "javbus.cookie"); without it every fetch reports the missing cookie.
// Fields sit in <p><span class="header">label:</span>value</p> rows (Peach's
// JavBus source-page map); the stored number must match the page's 識別碼.
type JavBus struct {
	HTTP   *http.Client
	Base   string // default https://www.javbus.com
	Cookie func(ctx context.Context) string
	slot   *Slot
}

// NewJavBus builds the JavBus source; cookie supplies the "javbus.cookie"
// setting at request time.
func NewJavBus(dataDir string, cookie func(context.Context) string) *JavBus {
	return &JavBus{
		HTTP:   newSourceHTTPClient(),
		Cookie: cookie,
		slot:   NewSlot(dataDir, "www.javbus.com", javbusPolicy.HostInterval),
	}
}

func (b *JavBus) Name() string { return "javbus" }

func (b *JavBus) Policy() Policy { return javbusPolicy }

func (b *JavBus) base() string {
	if b.Base != "" {
		return strings.TrimRight(b.Base, "/")
	}
	return "https://www.javbus.com"
}

var (
	javbusWorkURLRe    = regexp.MustCompile(`(?i)^https?://(?:[a-z0-9-]+\.)*javbus\.com/(?:[a-z]{2}/)?([A-Za-z0-9]+-\d+[A-Za-z]?)(?:[/?#]|$)`)
	javbusCodeRe       = regexp.MustCompile(`(?i)^[A-Za-z0-9]+-\d+[A-Za-z]?$`)
	javbusFieldRe      = regexp.MustCompile(`(?s)<p><span class="header">([^<:：]+)[:：]</span>(.*?)</p>`)
	javbusTitleRe      = regexp.MustCompile(`<h3>([^<]*)</h3>`)
	javbusCoverRe      = regexp.MustCompile(`<a class="bigImage" href="([^"]+)"`)
	javbusActressRe    = regexp.MustCompile(`<div class="star-name"><a[^>]*>([^<]+)</a>`)
	javbusActressAltRe = regexp.MustCompile(`<a[^>]*href="[^"]*/star/[^"]*"[^>]*>([^<]+)</a>`)
	javbusRuntimeRe    = regexp.MustCompile(`\d+`)
)

// Search handles both link scraping (a javbus.com work URL) and normal
// number lookup (JavBus work pages are addressed by the code itself), so it
// never issues an HTTP request.
func (b *JavBus) Search(ctx context.Context, q Query) ([]Candidate, error) {
	if u := strings.TrimSpace(q.URL); u != "" {
		m := javbusWorkURLRe.FindStringSubmatch(u)
		if m == nil {
			return nil, nil
		}
		code := strings.ToUpper(m[1])
		return []Candidate{{Source: "javbus", ID: code, Title: code}}, nil
	}
	code := strings.TrimSpace(q.Number)
	if code == "" || !javbusCodeRe.MatchString(code) {
		return nil, nil
	}
	return []Candidate{{Source: "javbus", ID: strings.ToUpper(code), Title: code}}, nil
}

func (b *JavBus) Fetch(ctx context.Context, cand Candidate) (*Draft, error) {
	code := strings.TrimSpace(cand.ID)
	if !javbusCodeRe.MatchString(code) {
		return nil, ErrNotFound
	}
	pageURL := b.base() + "/" + url.PathEscape(code)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	if b.Cookie != nil {
		if ck := strings.TrimSpace(b.Cookie(ctx)); ck != "" {
			req.Header.Set("Cookie", ck)
		}
	}
	if err := spendRequest(ctx); err != nil {
		return nil, err
	}
	if err := b.slot.Wait(ctx); err != nil {
		return nil, err
	}
	resp, err := b.HTTP.Do(req)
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
			Reason:     fmt.Sprintf("javbus HTTP %d", resp.StatusCode),
		}
	case http.StatusOK:
	default:
		return nil, fmt.Errorf("javbus HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	page := string(body)
	if strings.Contains(page, "Age Verification") || strings.Contains(page, "/doc/driver-verify") {
		return nil, fmt.Errorf("javbus age gate: set the javbus.cookie setting")
	}
	fields := map[string]string{}
	for _, m := range javbusFieldRe.FindAllStringSubmatch(page, 20) {
		label := strings.TrimRight(strings.TrimSpace(stripTags(m[1])), ":：")
		fields[label] = strings.TrimSpace(stripTags(m[2]))
	}
	shown := strings.ReplaceAll(fields["識別碼"], " ", "")
	if shown == "" {
		return nil, fmt.Errorf("javbus page has no work fields (age gate or unexpected layout)")
	}
	if numberKey(shown) != numberKey(code) {
		return nil, ErrNotFound
	}
	d := &Draft{
		Source:      "javbus",
		SourceID:    shown,
		URL:         pageURL,
		ReleaseDate: fields["發行日期"],
		Maker:       fields["製作商"],
		Label:       fields["發行商"],
		SeriesName:  fields["系列"],
		Director:    fields["導演"],
	}
	if m := javbusTitleRe.FindStringSubmatch(page); m != nil {
		title := strings.TrimSpace(html.UnescapeString(m[1]))
		title = strings.TrimSpace(strings.TrimPrefix(title, shown))
		d.Title = title
	}
	if m := javbusCoverRe.FindStringSubmatch(page); m != nil {
		cover := html.UnescapeString(m[1])
		switch {
		case strings.HasPrefix(cover, "//"):
			cover = "https:" + cover
		case strings.HasPrefix(cover, "/"):
			cover = b.base() + cover
		}
		d.CoverURL = cover
	}
	if m := javbusRuntimeRe.FindString(fields["長度"]); m != "" {
		if mins, err := strconv.Atoi(m); err == nil && mins > 0 {
			d.DurationSec = int64(mins) * 60
		}
	}
	matches := javbusActressRe.FindAllStringSubmatch(page, 40)
	if len(matches) == 0 {
		matches = javbusActressAltRe.FindAllStringSubmatch(page, 40)
	}
	seen := map[string]bool{}
	for _, m := range matches {
		name := strings.TrimSpace(html.UnescapeString(m[1]))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		d.Actors = append(d.Actors, Actor{Name: name, Gender: "female"})
	}
	if d.Title == "" && d.ReleaseDate == "" && d.CoverURL == "" {
		return nil, ErrNotFound
	}
	return d, nil
}
