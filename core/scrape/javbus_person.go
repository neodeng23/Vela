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

// javbusAgeCookie passes JavBus's age gate for star pages: the profile block
// (生日 / 身高 / 三围 / 罩杯 / 出生地) is only rendered once the browser has
// accepted the age check. It is sent only for performer pages; work pages
// answer without it when the browser Accept headers are present.
const javbusAgeCookie = "age=verified"

var (
	// Search results are avatar cards (<a class="avatar-box ..." href=".../star/<id>">).
	javbusStarCardRe  = regexp.MustCompile(`(?s)<a\b([^>]*)href="([^"]*/star/([A-Za-z0-9]+))"([^>]*)>(.*?)</a>`)
	javbusStarImgRe   = regexp.MustCompile(`(?s)<img[^>]+title="([^"]*)"`)
	javbusStarMleftRe = regexp.MustCompile(`(?s)<span[^>]+class="mleft"[^>]*>([^<]*)`)
	javbusAvatarBoxRe = regexp.MustCompile(`<div[^>]+class="avatar-box[^"]*"[^>]*>`)
	javbusStarNameRe  = regexp.MustCompile(`(?s)<span[^>]+class="pb10"[^>]*>([^<]*)</span>`)
	javbusStarFieldRe = regexp.MustCompile(`(?s)<p>\s*([^<:：]+?)\s*[:：]\s*([^<]*?)\s*</p>`)
	javbusStarCmRe    = regexp.MustCompile(`(\d{2,3})`)
	javbusStarDateRe  = regexp.MustCompile(`(\d{4})\D+(\d{1,2})\D+(\d{1,2})`)
	javbusStarCupRe   = regexp.MustCompile(`[A-Za-z]+`)
)

type javbusStarCard struct {
	ID   string
	Name string
}

// getPage is the shared GET for JavBus pages (work pages and performer
// pages): the browser Accept headers keep the age gate from bouncing the
// request, and spendRequest/slot apply the source's own pacing.
func (b *JavBus) getPage(ctx context.Context, pageURL string, withAgeCookie bool) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
	cookie := ""
	if b.Cookie != nil {
		cookie = strings.TrimSpace(b.Cookie(ctx))
	}
	if withAgeCookie && !strings.Contains(cookie, "age=") {
		if cookie != "" {
			cookie += "; "
		}
		cookie += javbusAgeCookie
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	if err := spendRequest(ctx); err != nil {
		return "", err
	}
	if err := b.slot.Wait(ctx); err != nil {
		return "", err
	}
	resp, err := b.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return "", ErrNotFound
	case http.StatusForbidden, http.StatusTooManyRequests:
		return "", &RateLimitError{
			Status:     resp.StatusCode,
			RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
			Reason:     fmt.Sprintf("javbus HTTP %d", resp.StatusCode),
		}
	case http.StatusOK:
	default:
		return "", fmt.Errorf("javbus HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// javbusPersonNames expands a performer name into lookup spellings: the name
// itself, the base name without the parenthetical alias Vela sometimes keeps
// ("河北彩花（河北彩伽）" → "河北彩花", "河北彩伽") and every known alias.
func javbusPersonNames(q PersonQuery) []string {
	var out []string
	seen := map[string]bool{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		k := normalizeName(s)
		if k == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, s)
	}
	addSplit := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		add(s)
		for _, open := range []string{"（", "("} {
			if i := strings.Index(s, open); i > 0 {
				add(strings.TrimSpace(s[:i]))
				rest := s[i+len(open):]
				rest = strings.TrimRight(rest, "）) ")
				add(rest)
			}
		}
	}
	addSplit(q.Name)
	for _, a := range q.Aliases {
		addSplit(a)
	}
	return out
}

// javbusSearchPath mirrors JavBus's own search input: trim, turn spaces into
// "+", then encode the path segment (a literal "%20" in the path is refused
// with HTTP 403 by the site).
func javbusSearchPath(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	name = strings.ReplaceAll(name, " ", "+")
	return url.PathEscape(name)
}

func parseJavbusStarCards(page string) []javbusStarCard {
	var out []javbusStarCard
	for _, m := range javbusStarCardRe.FindAllStringSubmatch(page, 40) {
		attrs := m[1] + " " + m[4]
		if !strings.Contains(attrs, "avatar-box") {
			continue
		}
		name := ""
		if mm := javbusStarImgRe.FindStringSubmatch(m[5]); mm != nil {
			name = strings.TrimSpace(javbusText(mm[1]))
		}
		if name == "" {
			if mm := javbusStarMleftRe.FindStringSubmatch(m[5]); mm != nil {
				name = strings.TrimSpace(javbusText(mm[1]))
			}
		}
		if name == "" {
			continue
		}
		out = append(out, javbusStarCard{ID: m[3], Name: name})
	}
	return out
}

func javbusText(s string) string {
	s = html.UnescapeString(s)
	return strings.TrimSpace(strings.ReplaceAll(s, "\u00a0", " "))
}

// parseJavbusStarProfile parses the star page's own avatar-box block:
// <span class="pb10">name</span> plus <p>label: value</p> rows.
func parseJavbusStarProfile(page string) (string, map[string]string, bool) {
	loc := javbusAvatarBoxRe.FindStringIndex(page)
	if loc == nil {
		return "", nil, false
	}
	block := page[loc[1]:]
	if end := strings.Index(block, `id="waterfall"`); end > 0 {
		block = block[:end]
	}
	name := ""
	if m := javbusStarNameRe.FindStringSubmatch(block); m != nil {
		name = strings.TrimSpace(javbusText(m[1]))
	}
	fields := map[string]string{}
	for _, m := range javbusStarFieldRe.FindAllStringSubmatch(block, 20) {
		label := strings.TrimSpace(javbusText(m[1]))
		if label != "" {
			fields[label] = strings.TrimSpace(javbusText(m[2]))
		}
	}
	if name == "" || len(fields) == 0 {
		return "", nil, false
	}
	return name, fields, true
}

func javbusInt(s string) int64 {
	if m := javbusStarCmRe.FindString(s); m != "" {
		if n, err := strconv.Atoi(m); err == nil && n > 0 {
			return int64(n)
		}
	}
	return 0
}

func javbusDate(s string) string {
	m := javbusStarDateRe.FindStringSubmatch(s)
	if m == nil {
		return ""
	}
	y, _ := strconv.Atoi(m[1])
	mo, _ := strconv.Atoi(m[2])
	d, _ := strconv.Atoi(m[3])
	t := time.Date(y, time.Month(mo), d, 0, 0, 0, 0, time.UTC)
	if t.Year() != y || int(t.Month()) != mo || t.Day() != d {
		return ""
	}
	return t.Format("2006-01-02")
}

// FetchPerson resolves a Japanese performer profile through JavBus's star
// directory: /searchstar/<name> finds the star id (the displayed name must
// fold to the requested name or one of its aliases), then /star/<id> carries
// the profile table (生日 / 身高 / 罩杯 / 胸圍 / 腰圍 / 臀圍 / 出生地).
func (b *JavBus) FetchPerson(ctx context.Context, q PersonQuery) (*PersonDraft, error) {
	names := javbusPersonNames(q)
	if len(names) == 0 {
		return nil, fmt.Errorf("javbus: empty performer name")
	}
	var starID string
	for _, name := range names {
		page, err := b.getPage(ctx, b.base()+"/searchstar/"+javbusSearchPath(name), false)
		if err != nil {
			if isNotFound(err) {
				continue
			}
			return nil, err
		}
		if strings.Contains(page, "driver-verify") || strings.Contains(page, "年齡測驗") {
			return nil, fmt.Errorf("javbus age gate: no star results")
		}
		want := normalizeName(name)
		for _, c := range parseJavbusStarCards(page) {
			if normalizeName(c.Name) == want {
				starID = c.ID
				break
			}
		}
		if starID != "" {
			break
		}
	}
	if starID == "" {
		return nil, ErrNotFound
	}
	page, err := b.getPage(ctx, b.base()+"/star/"+url.PathEscape(starID), true)
	if err != nil {
		return nil, err
	}
	name, fields, ok := parseJavbusStarProfile(page)
	if !ok {
		if strings.Contains(page, "driver-verify") || strings.Contains(page, "年齡測驗") {
			return nil, fmt.Errorf("javbus age gate: star profile hidden")
		}
		if strings.Contains(page, `class="avatar-box"`) {
			// The star page exists but JavBus has no profile rows for her.
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("javbus star page has no profile block")
	}
	d := &PersonDraft{
		Source:      "javbus",
		SourceID:    starID,
		URL:         b.base() + "/star/" + url.PathEscape(starID),
		MatchedName: name,
		BirthDate:   javbusDate(fields["生日"]),
		HeightCm:    javbusInt(fields["身高"]),
		BustCm:      javbusInt(fields["胸圍"]),
		WaistCm:     javbusInt(fields["腰圍"]),
		HipCm:       javbusInt(fields["臀圍"]),
		Birthplace:  strings.TrimSpace(fields["出生地"]),
	}
	if cup := javbusStarCupRe.FindString(fields["罩杯"]); cup != "" {
		d.Cup = strings.ToUpper(cup)
	}
	return d, nil
}
