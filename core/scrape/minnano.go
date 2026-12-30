package scrape

import (
	"context"
	"errors"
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

// minnanoPolicy is minnano-av.com's own pacing (Peach's performer-profile
// main source: 3 s per host, refusal cooldown 15 min doubling to 6 h).
var minnanoPolicy = Policy{
	HostInterval:   3 * time.Second,
	RefusePause:    15 * time.Minute,
	RefuseCap:      6 * time.Hour,
	RateLimitPause: 15 * time.Minute,
	MaxRequests:    8,
}

// Minnano fetches Japanese performer profiles from minnano-av.com (the
// main source of Peach's performer-profile follow-up, ADR-0067): the search
// page only counts when it lands on an actress page (unique hit redirect),
// then the profile table (生年月日 / サイズ / 血液型 / 出身地 / AV出演期間 / 別名)
// is parsed.
type Minnano struct {
	HTTP    *http.Client
	Base    string // default https://www.minnano-av.com
	DataDir string
	slot    *Slot
}

// NewMinnano builds the minnano-av performer-profile source; its slot is
// shared through dataDir so the server and CLI keep one cadence.
func NewMinnano(dataDir string) *Minnano {
	return &Minnano{
		HTTP:    newSourceHTTPClient(),
		DataDir: dataDir,
		slot:    NewSlot(dataDir, "minnano-av.com", minnanoPolicy.HostInterval),
	}
}

func (m *Minnano) Name() string { return "minnano-av" }

func (m *Minnano) Policy() Policy { return minnanoPolicy }

func (m *Minnano) base() string {
	if m.Base != "" {
		return strings.TrimRight(m.Base, "/")
	}
	return "https://www.minnano-av.com"
}

// minnanoSearchURL is the performer search endpoint. The search only counts
// when the site redirects a unique hit to /actressNNN.html; the links in the
// result body are "related actresses" and must not be trusted.
func minnanoSearchURL(base, name string) string {
	return base + "/search_result.php?search_scope=actress&search_word=" + url.QueryEscape(name)
}

var (
	mnH1Re         = regexp.MustCompile(`(?s)<h1[^>]*>(.*?)</h1>`)
	mnSpanRe       = regexp.MustCompile(`(?s)<span[^>]*>(.*?)</span>`)
	mnProfileRe    = regexp.MustCompile(`(?s)<div[^>]+class="[^"]*act-profile[^"]*"[^>]*>(.*?)</table>`)
	mnFieldRe      = regexp.MustCompile(`(?s)<td[^>]*>\s*<span[^>]*>(.*?)</span>(.*?)</td>`)
	mnTagRe        = regexp.MustCompile(`<[^>]+>`)
	mnSpaceRe      = regexp.MustCompile(`\s+`)
	mnDateRe       = regexp.MustCompile(`(\d{4})\D+(\d{1,2})\D+(\d{1,2})`)
	mnSizeRe       = regexp.MustCompile(`([TBWH])\s*[-－]?\s*(\d{1,3})`)
	mnCupRe        = regexp.MustCompile(`([A-Za-z])\s*カップ`)
	mnPeriodRe     = regexp.MustCompile(`(\d{4})`)
	mnBloodRe      = regexp.MustCompile(`^(AB|A|B|O)型?$`)
	mnActressRe    = regexp.MustCompile(`/actress(\d+)\.html`)
	mnParenRe      = regexp.MustCompile(`[（(][^（()）]*[）)]`)
	mnAliasSplitRe = regexp.MustCompile(`[、&／/]+`)
)

func mnText(s string) string {
	s = mnTagRe.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	return strings.TrimSpace(mnSpaceRe.ReplaceAllString(s, " "))
}

// minnanoProfile is the parsed performer page. Only the columns Vela stores
// are kept (Peach's full table also has agency, career period end, debut
// work, blog and tags, which Vela has no columns for).
type minnanoProfile struct {
	Name       string
	Kana       string
	Romaji     string
	Aliases    []string
	BirthDate  string
	HeightCm   int64
	BustCm     int64
	WaistCm    int64
	HipCm      int64
	Cup        string
	BloodType  string
	Birthplace string
	DebutYear  int64
}

func parseMinnanoProfile(page string) (*minnanoProfile, bool) {
	h1 := mnH1Re.FindStringSubmatch(page)
	if h1 == nil {
		return nil, false
	}
	heading := h1[1]
	kana, romaji := "", ""
	if sp := mnSpanRe.FindStringSubmatch(heading); sp != nil {
		reading := mnText(sp[1])
		if left, right, ok := strings.Cut(reading, "/"); ok {
			kana, romaji = strings.TrimSpace(left), strings.TrimSpace(right)
		} else {
			kana = reading
		}
	}
	name := mnText(mnSpanRe.ReplaceAllString(heading, " "))
	block := mnProfileRe.FindStringSubmatch(page)
	if name == "" || block == nil {
		return nil, false
	}
	cells := map[string]string{}
	for _, m := range mnFieldRe.FindAllStringSubmatch(block[1], 60) {
		label := mnText(m[1])
		if label == "" {
			continue
		}
		if _, seen := cells[label]; !seen {
			cells[label] = m[2]
		}
	}
	p := &minnanoProfile{Name: name, Kana: kana, Romaji: romaji}
	if raw, ok := cells["別名"]; ok {
		p.Aliases = minnanoAliases(raw, name)
	}
	if raw, ok := cells["生年月日"]; ok {
		if m := mnDateRe.FindStringSubmatch(mnText(raw)); m != nil {
			y, _ := strconv.Atoi(m[1])
			mo, _ := strconv.Atoi(m[2])
			d, _ := strconv.Atoi(m[3])
			if t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC); t.Year() == y && int(t.Month()) == mo && t.Day() == d {
				p.BirthDate = t.Format("2006-01-02")
			}
		}
	}
	if raw, ok := cells["サイズ"]; ok {
		text := mnText(raw)
		for _, m := range mnSizeRe.FindAllStringSubmatch(text, 8) {
			n, _ := strconv.Atoi(m[2])
			switch m[1] {
			case "T":
				p.HeightCm = int64(n)
			case "B":
				p.BustCm = int64(n)
			case "W":
				p.WaistCm = int64(n)
			case "H":
				p.HipCm = int64(n)
			}
		}
		if m := mnCupRe.FindStringSubmatch(text); m != nil {
			p.Cup = strings.ToUpper(m[1])
		}
	}
	if raw, ok := cells["血液型"]; ok {
		if m := mnBloodRe.FindStringSubmatch(mnText(raw)); m != nil {
			p.BloodType = m[1]
		}
	}
	if raw, ok := cells["出身地"]; ok {
		p.Birthplace = mnText(raw)
	}
	if raw, ok := cells["AV出演期間"]; ok {
		years := mnPeriodRe.FindAllString(mnText(raw), -1)
		for _, y := range years {
			n, _ := strconv.Atoi(y)
			if n > 0 && (p.DebutYear == 0 || int64(n) < p.DebutYear) {
				p.DebutYear = int64(n)
			}
		}
	}
	return p, true
}

// minnanoAliases pulls the alternate names out of the 別名 cell: the cell
// writes "名前（よみ / Romaji）" per name, several names separated by 、/&//.
// Parenthesised reading / notes are dropped.
func minnanoAliases(raw, mainName string) []string {
	text := mnText(raw)
	if text == "" || strings.HasPrefix(text, "注") {
		return nil
	}
	text = mnParenRe.ReplaceAllString(text, " ")
	var out []string
	seen := map[string]bool{normalizeName(mainName): true}
	for _, part := range mnAliasSplitRe.Split(text, -1) {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		k := normalizeName(name)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, name)
	}
	return out
}

// FetchPerson resolves one Japanese performer through minnano-av: try each
// spelling of her name, take the search only when it redirects straight to
// an actress page, then require the page to carry her name (main or alias).
func (m *Minnano) FetchPerson(ctx context.Context, q PersonQuery) (*PersonDraft, error) {
	names := personNameVariants(q)
	if len(names) == 0 {
		return nil, fmt.Errorf("minnano-av: empty performer name")
	}
	want := map[string]bool{}
	for _, n := range append([]string{q.Name}, q.Aliases...) {
		if k := normalizeName(n); k != "" {
			want[k] = true
		}
	}
	var bs browserSession
	bs.DataDir = m.DataDir
	defer bs.Close()
	for _, name := range names {
		finalURL, page, err := m.getPage(ctx, minnanoSearchURL(m.base(), name), &bs)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return nil, err
		}
		if mnActressRe.FindString(finalURL) == "" {
			continue // stayed on the search page: no unique hit
		}
		prof, ok := parseMinnanoProfile(page)
		if !ok {
			continue
		}
		if !minnanoNameMatches(prof, want) {
			continue
		}
		return &PersonDraft{
			Source: "minnano-av", URL: finalURL, MatchedName: prof.Name,
			Kana: prof.Kana, Romaji: prof.Romaji,
			BirthDate: prof.BirthDate, HeightCm: prof.HeightCm, BustCm: prof.BustCm,
			WaistCm: prof.WaistCm, HipCm: prof.HipCm, Cup: prof.Cup,
			BloodType: prof.BloodType, Birthplace: prof.Birthplace, DebutYear: prof.DebutYear,
			Aliases: prof.Aliases,
		}, nil
	}
	return nil, ErrNotFound
}

func minnanoNameMatches(prof *minnanoProfile, want map[string]bool) bool {
	if want[normalizeName(prof.Name)] {
		return true
	}
	for _, a := range prof.Aliases {
		if want[normalizeName(a)] {
			return true
		}
	}
	return false
}

// getPage fetches one URL over HTTP and falls back to the local browser
// when the site answers with a Cloudflare check (403 / challenge page).
func (m *Minnano) getPage(ctx context.Context, u string, bs *browserSession) (string, string, error) {
	if err := spendRequest(ctx); err != nil {
		return "", "", err
	}
	if m.slot != nil {
		if err := m.slot.Wait(ctx); err != nil {
			return "", "", err
		}
	}
	if browserPinned(m.DataDir, "minnano-av") {
		if final, page, err := bs.page(ctx, u); err == nil && !cloudflareChallengeHTML(page) {
			return final, page, nil
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", "", err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "ja,en-US;q=0.9,en;q=0.8")
	resp, err := m.HTTP.Do(req)
	if err != nil {
		return "", "", err
	}
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	resp.Body.Close()
	if rerr != nil {
		return "", "", rerr
	}
	final := u
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.String()
	}
	switch resp.StatusCode {
	case http.StatusNotFound:
		return "", "", ErrNotFound
	case http.StatusForbidden, http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return m.browserPage(ctx, u, bs, &RateLimitError{Status: resp.StatusCode, Reason: fmt.Sprintf("minnano-av HTTP %d", resp.StatusCode)})
	case http.StatusOK:
	default:
		return "", "", fmt.Errorf("minnano-av HTTP %d", resp.StatusCode)
	}
	text := string(body)
	if cloudflareChallengeHTML(text) {
		return m.browserPage(ctx, u, bs, &RateLimitError{Status: http.StatusForbidden, Reason: "minnano-av cloudflare challenge"})
	}
	return final, text, nil
}

// browserPage is the browser fallback after an HTTP refusal: when the local
// browser gets through, its page wins; otherwise the original refusal is
// returned so the source cools down as before.
func (m *Minnano) browserPage(ctx context.Context, u string, bs *browserSession, refusal error) (string, string, error) {
	final, page, err := bs.page(ctx, u)
	if err != nil {
		return "", "", refusal
	}
	if cloudflareChallengeHTML(page) {
		return "", "", refusal
	}
	pinBrowserSource(m.DataDir, "minnano-av")
	return final, page, nil
}
