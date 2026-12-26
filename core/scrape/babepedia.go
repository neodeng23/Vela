package scrape

import (
	"context"
	"fmt"
	"html"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// babepediaPolicy is babepedia.com's own pacing (a performer-profile site,
// same shape as the javdb work source: one page per person, polite spacing,
// refusal cooldowns).
var babepediaPolicy = Policy{
	HostInterval:   3 * time.Second,
	RefusePause:    15 * time.Minute,
	RefuseCap:      6 * time.Hour,
	RateLimitPause: 15 * time.Minute,
	MaxRequests:    2,
}

// Babepedia fetches western performer profiles from babepedia.com profile
// pages (`/babe/<Name_With_Underscores>`), parsed exactly like Peach's
// western_profiles.profile: identity check on h1#babename / h2#aka, the
// personal-info-block items (Born / Height / Measurements / Bra/cup JP /
// Years active / Birthplace) and the primary portrait.
type Babepedia struct {
	HTTP *http.Client
	Base string // default https://www.babepedia.com
	slot *Slot
}

// NewBabepedia builds the performer-profile source; its slot is shared
// through dataDir so the server and CLI keep one cadence on babepedia.com.
func NewBabepedia(dataDir string) *Babepedia {
	return &Babepedia{
		HTTP: newSourceHTTPClient(),
		slot: NewSlot(dataDir, "babepedia.com", babepediaPolicy.HostInterval),
	}
}

func (b *Babepedia) Name() string { return "babepedia" }

func (b *Babepedia) Policy() Policy { return babepediaPolicy }

func (b *Babepedia) base() string {
	if b.Base != "" {
		return strings.TrimRight(b.Base, "/")
	}
	return "https://www.babepedia.com"
}

var babepediaURLRe = regexp.MustCompile(`(?i)^https?://(?:www\.)?babepedia\.com/babe/([^/?#]+)`)

func (b *Babepedia) profileURL(q PersonQuery) (string, error) {
	if u := strings.TrimSpace(q.URL); u != "" {
		if !babepediaURLRe.MatchString(u) {
			return "", fmt.Errorf("babepedia url mismatch: %s", u)
		}
		return u, nil
	}
	name := strings.TrimSpace(q.Name)
	if name == "" {
		return "", fmt.Errorf("babepedia: empty performer name")
	}
	return b.base() + "/babe/" + url.PathEscape(strings.ReplaceAll(name, " ", "_")), nil
}

func (b *Babepedia) get(ctx context.Context, u string) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	if err := spendRequest(ctx); err != nil {
		return "", "", err
	}
	if b.slot != nil {
		if err := b.slot.Wait(ctx); err != nil {
			return "", "", err
		}
	}
	resp, err := b.HTTP.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	if resp.Request != nil && resp.Request.URL != nil {
		final := resp.Request.URL
		host := strings.ToLower(final.Hostname())
		baseHost := strings.ToLower(req.URL.Hostname())
		if host != "babepedia.com" && host != "www.babepedia.com" && host != baseHost {
			return "", "", &RateLimitError{Status: http.StatusForbidden, Reason: "babepedia redirected to " + final.Path}
		}
		if strings.HasPrefix(final.Path, "/search/") {
			// unknown performer name: babepedia bounces to its search page
			return "", "", ErrNotFound
		}
		if !strings.HasPrefix(final.Path, "/babe/") {
			// login / verification redirects are refusals, not "no such person"
			return "", "", &RateLimitError{Status: http.StatusForbidden, Reason: "babepedia redirected to " + final.Path}
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", "", err
	}
	text := string(body)
	switch resp.StatusCode {
	case http.StatusNotFound:
		return "", "", ErrNotFound
	case http.StatusUnauthorized:
		return "", "", &RateLimitError{Status: http.StatusUnauthorized, Reason: "babepedia login required"}
	case http.StatusForbidden, http.StatusTooManyRequests:
		return "", "", &RateLimitError{
			Status:     resp.StatusCode,
			RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
			Reason:     fmt.Sprintf("babepedia HTTP %d", resp.StatusCode),
		}
	case http.StatusOK:
	default:
		return "", "", fmt.Errorf("babepedia HTTP %d", resp.StatusCode)
	}
	if strings.Contains(text, "Just a moment") || strings.Contains(text, "cf-challenge") ||
		strings.Contains(text, "challenge-platform") || strings.Contains(text, "__cf_chl") {
		return "", "", &RateLimitError{Status: http.StatusForbidden, Reason: "babepedia cloudflare challenge"}
	}
	final := u
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	return text, final, nil
}

// babeNameKey folds a performer name for identity comparison (Peach's
// `_name`: keep letters and digits only, casefolded).
func babeNameKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var (
	babeTitleRe = regexp.MustCompile(`(?s)<h1[^>]*id=["']babename["'][^>]*>(.*?)</h1>`)
	babeAkaRe   = regexp.MustCompile(`(?s)<h2[^>]*id=["']aka["'][^>]*>(.*?)</h2>`)
	babeSmallRe = regexp.MustCompile(`(?s)<small[^>]*>.*?</small>`)
	babeTagRe   = regexp.MustCompile(`<[^>]+>`)
	babeInfoRe  = regexp.MustCompile(`(?s)<span[^>]*class=["']label["'][^>]*>(.*?)</span>\s*<span[^>]*class=["']value["'][^>]*>(.*?)</span>`)
	babeBornRe  = regexp.MustCompile(`(\d{1,2})(?:st|nd|rd|th)\s+of\s+([A-Za-z]+)\s+(\d{4})`)
	babeHgtRe   = regexp.MustCompile(`(\d{2,3})\s*cm\b`)
	babeMeasRe  = regexp.MustCompile(`(\d+(?:\.\d+)?)\s*[–-]\s*(\d+(?:\.\d+)?)\s*[–-]\s*(\d+(?:\.\d+)?)\s*(in|cm)\b`)
	babeCupRe   = regexp.MustCompile(`\bJP:\s*\d+([A-Z]+)`)
	babeSpansRe = regexp.MustCompile(`(\d{4})\s*[-–]\s*(present|\d{4})\b`)
	babeRefRe   = regexp.MustCompile(`\s*\(#\d+\)`)
	babeAnchor  = regexp.MustCompile(`(?s)<a\s[^>]*>.*?</a>`)
	babeHrefRe  = regexp.MustCompile(`href=["']([^"']+)["']`)
	babeClassRe = regexp.MustCompile(`class=["']([^"']*)["']`)
)

// babeUnquotedClassRe handles class=img (unquoted attribute): live babepedia
// pages write the primary portrait anchor as
// `<a href="/pics/Name.jpg" class=img rel=gallery>`.
var babeUnquotedClassRe = regexp.MustCompile(`class=([^\s>"']+)`)

var babeMonths = map[string]int{
	"january": 1, "february": 2, "march": 3, "april": 4, "may": 5, "june": 6,
	"july": 7, "august": 8, "september": 9, "october": 10, "november": 11, "december": 12,
}

func babeText(s string) string {
	s = babeTagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.TrimSpace(jdbSpace.ReplaceAllString(s, " "))
}

// FetchPerson fetches one babepedia profile page and parses it into a
// PersonDraft. Identity must match the requested name (or one of its
// aliases) on the page's name heading or aka list, like Peach requires.
func (b *Babepedia) FetchPerson(ctx context.Context, q PersonQuery) (*PersonDraft, error) {
	u, err := b.profileURL(q)
	if err != nil {
		return nil, err
	}
	page, finalURL, err := b.get(ctx, u)
	if err != nil {
		return nil, err
	}
	found := ""
	if m := babeTitleRe.FindStringSubmatch(page); m != nil {
		found = babeText(m[1])
	}
	var aka []string
	if m := babeAkaRe.FindStringSubmatch(page); m != nil {
		raw := babeSmallRe.ReplaceAllString(m[1], " ")
		raw = babeTagRe.ReplaceAllString(raw, " ")
		raw = html.UnescapeString(raw)
		for _, part := range strings.Split(raw, " - ") {
			if p := strings.TrimSpace(jdbSpace.ReplaceAllString(part, " ")); p != "" {
				aka = append(aka, p)
			}
		}
	}
	known := map[string]bool{babeNameKey(q.Name): true}
	for _, a := range q.Aliases {
		known[babeNameKey(a)] = true
	}
	matched := found != "" && known[babeNameKey(found)]
	listed := false
	for _, a := range aka {
		if known[babeNameKey(a)] {
			listed = true
			break
		}
	}
	if !matched && !listed {
		if found != "" && babeNameKey(found) != babeNameKey(q.Name) && finalURL != u {
			return nil, fmt.Errorf("babepedia redirects to a different performer (%q); identity not verified", found)
		}
		return nil, fmt.Errorf("babepedia profile identity mismatch: %q", found)
	}
	d := &PersonDraft{
		Source:           "babepedia",
		SourceID:         strings.TrimPrefix(babepediaURLRe.FindString(finalURL), b.base()+"/babe/"),
		URL:              finalURL,
		MatchedName:      found,
		Aliases:          aka,
		PortraitHeadCrop: true,
	}
	if d.SourceID == "" {
		d.SourceID = found
	}
	if found != "" && babeNameKey(found) != babeNameKey(q.Name) {
		d.Aliases = append([]string{found}, d.Aliases...)
	}

	fields := map[string]string{}
	for _, m := range babeInfoRe.FindAllStringSubmatch(page, 40) {
		label := strings.TrimRight(strings.TrimSpace(babeText(m[1])), ":：")
		if label != "" {
			fields[label] = babeText(m[2])
		}
	}
	if v := fields["Born"]; v != "" {
		if mm := babeBornRe.FindStringSubmatch(v); mm != nil {
			if mon, ok := babeMonths[strings.ToLower(mm[2])]; ok {
				day, _ := strconv.Atoi(mm[1])
				year, _ := strconv.Atoi(mm[3])
				t := time.Date(year, time.Month(mon), day, 0, 0, 0, 0, time.UTC)
				if t.Year() == year && int(t.Month()) == mon && t.Day() == day {
					d.BirthDate = t.Format("2006-01-02")
				}
			}
		}
	}
	if v := fields["Height"]; v != "" {
		if mm := babeHgtRe.FindStringSubmatch(v); mm != nil {
			if n, err := strconv.Atoi(mm[1]); err == nil {
				d.HeightCm = int64(n)
			}
		}
	}
	if v := fields["Measurements"]; v != "" {
		if mm := babeMeasRe.FindStringSubmatch(v); mm != nil {
			factor := 1.0
			if mm[4] == "in" {
				factor = 2.54
			}
			for i, dst := range []*int64{&d.BustCm, &d.WaistCm, &d.HipCm} {
				if f, err := strconv.ParseFloat(mm[i+1], 64); err == nil {
					*dst = int64(math.Round(f * factor))
				}
			}
		}
	}
	if v := fields["Bra/cup size"]; v != "" {
		if mm := babeCupRe.FindStringSubmatch(v); mm != nil {
			d.Cup = mm[1]
		}
	}
	if v := fields["Years active"]; v != "" {
		if spans := babeSpansRe.FindAllStringSubmatch(v, 8); len(spans) > 0 {
			if n, err := strconv.Atoi(spans[0][1]); err == nil {
				d.DebutYear = int64(n)
			}
		}
	}
	if v := fields["Birthplace"]; v != "" {
		d.Birthplace = strings.TrimSpace(babeRefRe.ReplaceAllString(v, ""))
	}
	if p := babePrimaryPortrait(page, u, b.base()); p != "" {
		d.PortraitURL = p
	}
	return d, nil
}

// babePrimaryPortrait finds the primary profile picture (Peach selects
// `#profbox2 a.img[href]` with a /pics/ path, i.e. the page's main portrait).
func babePrimaryPortrait(page, pageURL, base string) string {
	for _, a := range babeAnchor.FindAllString(page, -1) {
		// Only look at the anchor's own opening tag: the nested <img> carries its
		// own quoted class ("thumbnail thumb1") which must not be mistaken for it.
		open := a
		if i := strings.Index(open, ">"); i >= 0 {
			open = open[:i]
		}
		cls := ""
		if cm := babeClassRe.FindStringSubmatch(open); cm != nil {
			cls = " " + cm[1] + " "
		} else if cm := babeUnquotedClassRe.FindStringSubmatch(open); cm != nil {
			cls = " " + cm[1] + " "
		}
		if !strings.Contains(cls, " img ") && !strings.Contains(cls, "image") {
			continue
		}
		hm := babeHrefRe.FindStringSubmatch(open)
		if hm == nil {
			continue
		}
		ref := html.UnescapeString(hm[1])
		abs, err := url.Parse(pageURL)
		if err != nil {
			continue
		}
		rel, err := url.Parse(ref)
		if err != nil {
			continue
		}
		res := abs.ResolveReference(rel)
		host := strings.ToLower(res.Hostname())
		baseHost := ""
		if bu, err := url.Parse(base); err == nil {
			baseHost = strings.ToLower(bu.Hostname())
		}
		if host != "babepedia.com" && host != "www.babepedia.com" && host != baseHost {
			continue
		}
		if !strings.HasPrefix(res.Path, "/pics/") {
			continue
		}
		return res.String()
	}
	return ""
}
