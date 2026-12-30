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

// avbasePolicy is avbase.net's own pacing. Peach measured one page per
// 4 seconds with no refusal; Vela keeps the same 3 s tier as minnano-av.
var avbasePolicy = Policy{
	HostInterval:   3 * time.Second,
	RefusePause:    15 * time.Minute,
	RefuseCap:      6 * time.Hour,
	RateLimitPause: 15 * time.Minute,
	MaxRequests:    8,
}

// Avbase fetches Japanese performer profiles from my.avbase.net's talent
// pages (Peach's performer-profile backup, ADR-0136): `/talents/<name>` is a
// Next.js page whose `__NEXT_DATA__` carries `props.pageProps.talent` — the
// `actors[]` names, the `primary` name/reading and `meta.basic_info` (the
// community profile table). Only `meta.basic_info` is used, never the
// per-alias `meta.fanza` copy (the two can disagree; fanza can be stale).
type Avbase struct {
	HTTP    *http.Client
	Base    string // default https://www.avbase.net
	DataDir string
	slot    *Slot
}

// NewAvbase builds the avbase performer-profile source.
func NewAvbase(dataDir string) *Avbase {
	return &Avbase{
		HTTP:    newSourceHTTPClient(),
		DataDir: dataDir,
		slot:    NewSlot(dataDir, "avbase.net", avbasePolicy.HostInterval),
	}
}

func (a *Avbase) Name() string { return "avbase" }

func (a *Avbase) Policy() Policy { return avbasePolicy }

func (a *Avbase) base() string {
	if a.Base != "" {
		return strings.TrimRight(a.Base, "/")
	}
	return "https://www.avbase.net"
}

func avbaseTalentURL(base, name string) string {
	return base + "/talents/" + url.PathEscape(name)
}

var (
	avNextDataRe = regexp.MustCompile(`(?s)<script id="__NEXT_DATA__" type="application/json">(.*?)</script>`)
	avCupRe      = regexp.MustCompile(`^[A-Z]{1,2}$`)
	avIntRe      = regexp.MustCompile(`\d+`)
)

type avTalent struct {
	ID   json.RawMessage `json:"id"`
	Meta struct {
		BasicInfo map[string]json.RawMessage `json:"basic_info"`
	} `json:"meta"`
	Actors []struct {
		Name string `json:"name"`
	} `json:"actors"`
	Primary struct {
		Name string `json:"name"`
		Ruby string `json:"ruby"`
	} `json:"primary"`
}

func avRawString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return strings.TrimSpace(n.String())
	}
	return ""
}

func avCentimetres(raw json.RawMessage) int64 {
	m := avIntRe.FindString(avRawString(raw))
	if m == "" {
		return 0
	}
	n, _ := strconv.ParseInt(m, 10, 64)
	return n
}

func avDate(raw json.RawMessage) string {
	s := avRawString(raw)
	if len(s) != 10 {
		return ""
	}
	if _, err := time.Parse("2006-01-02", s); err != nil {
		return ""
	}
	return s
}

// avbaseTalent holds the parsed talent page data plus the identity inputs.
type avbaseTalent struct {
	ID      string
	Names   []string
	Talents int
	Talent  *PersonDraft
}

func parseAvbaseTalent(page string) (*avbaseTalent, bool) {
	m := avNextDataRe.FindStringSubmatch(page)
	if m == nil {
		return nil, false
	}
	var doc struct {
		Props struct {
			PageProps struct {
				Talent  *avTalent         `json:"talent"`
				Talents []json.RawMessage `json:"talents"`
			} `json:"pageProps"`
		} `json:"props"`
	}
	if err := json.Unmarshal([]byte(m[1]), &doc); err != nil {
		return nil, false
	}
	t := doc.Props.PageProps.Talent
	if t == nil || len(t.ID) == 0 || string(t.ID) == "null" {
		return nil, false
	}
	out := &avbaseTalent{ID: avRawString(t.ID), Talents: len(doc.Props.PageProps.Talents)}
	seen := map[string]bool{}
	for _, actor := range t.Actors {
		if n := strings.TrimSpace(actor.Name); n != "" && !seen[normalizeName(n)] {
			seen[normalizeName(n)] = true
			out.Names = append(out.Names, n)
		}
	}
	if n := strings.TrimSpace(t.Primary.Name); n != "" && !seen[normalizeName(n)] {
		seen[normalizeName(n)] = true
		out.Names = append(out.Names, n)
	}
	basic := t.Meta.BasicInfo
	d := &PersonDraft{Source: "avbase"}
	if raw, ok := basic["birthday"]; ok {
		d.BirthDate = avDate(raw)
	}
	if raw, ok := basic["height"]; ok {
		d.HeightCm = avCentimetres(raw)
	}
	if raw, ok := basic["bust"]; ok {
		d.BustCm = avCentimetres(raw)
	}
	if raw, ok := basic["waist"]; ok {
		d.WaistCm = avCentimetres(raw)
	}
	if raw, ok := basic["hip"]; ok {
		d.HipCm = avCentimetres(raw)
	}
	if raw, ok := basic["cup"]; ok {
		if cup := strings.ToUpper(avRawString(raw)); avCupRe.MatchString(cup) {
			d.Cup = cup
		}
	}
	if raw, ok := basic["blood_type"]; ok {
		if bt := strings.ToUpper(avRawString(raw)); bt == "A" || bt == "B" || bt == "O" || bt == "AB" {
			d.BloodType = bt
		}
	}
	if raw, ok := basic["prefectures"]; ok {
		d.Birthplace = avRawString(raw)
	}
	d.Kana = strings.TrimSpace(t.Primary.Ruby)
	out.Talent = d
	return out, true
}

// FetchPerson resolves one Japanese performer through avbase's talent pages:
// try up to three accepted spellings, require the page's names to include
// her name and the page to list exactly one same-name talent.
func (a *Avbase) FetchPerson(ctx context.Context, q PersonQuery) (*PersonDraft, error) {
	names := personNameVariants(q)
	if len(names) == 0 {
		return nil, fmt.Errorf("avbase: empty performer name")
	}
	if len(names) > 3 {
		names = names[:3]
	}
	want := map[string]bool{}
	for _, n := range append([]string{q.Name}, q.Aliases...) {
		if k := normalizeName(n); k != "" {
			want[k] = true
		}
	}
	var bs browserSession
	bs.DataDir = a.DataDir
	defer bs.Close()
	for _, name := range names {
		u := avbaseTalentURL(a.base(), name)
		finalURL, page, err := a.getPage(ctx, u, &bs)
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return nil, err
		}
		parsed, ok := parseAvbaseTalent(page)
		if !ok {
			continue
		}
		if !avbaseNameMatches(parsed.Names, want) || parsed.Talents > 1 {
			continue
		}
		d := parsed.Talent
		d.SourceID = parsed.ID
		d.URL = finalURL
		d.MatchedName = parsed.Names[0]
		return d, nil
	}
	return nil, ErrNotFound
}

func avbaseNameMatches(names []string, want map[string]bool) bool {
	for _, n := range names {
		if want[normalizeName(n)] {
			return true
		}
	}
	return false
}

// getPage fetches one talent page over HTTP and falls back to the local
// browser when Cloudflare answers with a challenge.
func (a *Avbase) getPage(ctx context.Context, u string, bs *browserSession) (string, string, error) {
	if err := spendRequest(ctx); err != nil {
		return "", "", err
	}
	if a.slot != nil {
		if err := a.slot.Wait(ctx); err != nil {
			return "", "", err
		}
	}
	if browserPinned(a.DataDir, "avbase") {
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
	resp, err := a.HTTP.Do(req)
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
		return a.browserPage(ctx, u, bs, &RateLimitError{Status: resp.StatusCode, Reason: fmt.Sprintf("avbase HTTP %d", resp.StatusCode)})
	case http.StatusOK:
	default:
		return "", "", fmt.Errorf("avbase HTTP %d", resp.StatusCode)
	}
	text := string(body)
	if cloudflareChallengeHTML(text) {
		return a.browserPage(ctx, u, bs, &RateLimitError{Status: http.StatusForbidden, Reason: "avbase cloudflare challenge"})
	}
	return final, text, nil
}

func (a *Avbase) browserPage(ctx context.Context, u string, bs *browserSession, refusal error) (string, string, error) {
	final, page, err := bs.page(ctx, u)
	if err != nil {
		return "", "", refusal
	}
	if cloudflareChallengeHTML(page) {
		return "", "", refusal
	}
	pinBrowserSource(a.DataDir, "avbase")
	return final, page, nil
}
