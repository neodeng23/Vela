package scrape

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// fc2cmadbPolicy is fc2cmadb's own pacing: 2s between requests (Peach's
// default host interval), a refusal (403 / anti-bot page) cools down from 15
// minutes doubling to 24 hours, a 429 pauses 15 minutes (or Retry-After), and
// one work gets 4 requests (article page + actress partial + slack).
var fc2cmadbPolicy = Policy{
	HostInterval:   2 * time.Second,
	RefusePause:    15 * time.Minute,
	RefuseCap:      24 * time.Hour,
	RateLimitPause: 15 * time.Minute,
	MaxRequests:    4,
}

// FC2CMADB reads fc2cmadb.com's work page, a mirror of delisted FC2 items.
// The page is a Laravel Inertia app: its data lives in a JSON <script>
// (component "Articles/Show", props.article). Actresses are a deferred prop:
// a second request with the Inertia partial headers (version taken from the
// page) asks for props.actresses alone.
type FC2CMADB struct {
	HTTP *http.Client
	Base string // default https://fc2cmadb.com
	slot *Slot
}

// NewFC2CMADB builds the fc2cmadb source; its host slot is shared through dataDir.
func NewFC2CMADB(dataDir string) *FC2CMADB {
	return &FC2CMADB{
		HTTP: newSourceHTTPClient(),
		slot: NewSlot(dataDir, "fc2cmadb.com", fc2cmadbPolicy.HostInterval),
	}
}

func (f *FC2CMADB) Name() string { return "fc2cmadb" }

func (f *FC2CMADB) Policy() Policy { return fc2cmadbPolicy }

func (f *FC2CMADB) base() string {
	if f.Base != "" {
		return strings.TrimRight(f.Base, "/")
	}
	return "https://fc2cmadb.com"
}

var (
	fc2VideoIDRe     = regexp.MustCompile(`(?i)^FC2(?:[-_. ]?PPV)?[-_. ]?(\d{5,})$`)
	fc2ThumbnailWrap = regexp.MustCompile(`(?i)^https?://contents-thumbnail\d*\.fc2\.com/w\d+/(storage[\w.-]+\.fc2\.com/.+)$`)
	fc2NoImage       = regexp.MustCompile(`(?i)/no-image\.\w+$`)
	fc2InertiaScript = regexp.MustCompile(`(?s)<script[^>]*type="application/json"[^>]*>(.*?)</script>`)
	fc2DurationRe    = regexp.MustCompile(`^(?:(\d{1,2}):)?(\d{1,2}):(\d{2})$`)
	fc2TitleCodeRe   = regexp.MustCompile(`(?i)^\s*\[?\s*FC2[-_. ]?(?:PPV)?[-_. ]?%s\s*\]?\s*[-—:：]?\s*`)
)

// fc2VideoID extracts the numeric FC2 item id from a code like
// "FC2-5006406" / "FC2-PPV-5006406" / "5006406".
func fc2VideoID(code string) string {
	if m := fc2VideoIDRe.FindStringSubmatch(strings.TrimSpace(code)); m != nil {
		return m[1]
	}
	if s := strings.TrimSpace(code); s != "" {
		if _, err := strconv.Atoi(s); err == nil && len(s) >= 5 {
			return s
		}
	}
	return ""
}

// fc2StorageOriginal unwraps FC2's thumbnail URL wrapper back to the storage
// original; the mirror's own placeholder image (…/no-image.jpg) means no cover.
func fc2StorageOriginal(u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return ""
	}
	if fc2NoImage.MatchString(u) {
		return ""
	}
	if m := fc2ThumbnailWrap.FindStringSubmatch(u); m != nil {
		return "https://" + m[1]
	}
	return u
}

// fc2DurationSec parses "01:13:57" / "41:50" into seconds.
func fc2DurationSec(s string) int64 {
	m := fc2DurationRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	sec, _ := strconv.Atoi(m[3])
	total := int64(h)*3600 + int64(mi)*60 + int64(sec)
	if total <= 0 {
		return 0
	}
	return total
}

// fc2StripTitleCode drops a leading "FC2-PPV-<id>" from a title.
func fc2StripTitleCode(title, id string) string {
	re := regexp.MustCompile(fmt.Sprintf(fc2TitleCodeRe.String(), regexp.QuoteMeta(id)))
	return strings.TrimSpace(re.ReplaceAllString(title, ""))
}

// jsonText accepts a JSON string or number as text.
type jsonText string

func (s *jsonText) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		*s = ""
		return nil
	}
	if b[0] == '"' {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		*s = jsonText(v)
		return nil
	}
	*s = jsonText(string(b))
	return nil
}

type fc2Article struct {
	VideoID     jsonText `json:"video_id"`
	Title       string   `json:"title"`
	ReleaseDate string   `json:"release_date"`
	Duration    string   `json:"duration"`
	ImageURL    string   `json:"image_url"`
	Writer      *struct {
		Slug string `json:"slug"`
		Name string `json:"name"`
	} `json:"writer"`
	Tags []struct {
		Name string `json:"name"`
	} `json:"tags"`
}

type fc2InertiaPage struct {
	Component string `json:"component"`
	Version   string `json:"version"`
	Props     struct {
		Article   *fc2Article `json:"article"`
		Actresses []struct {
			ID        jsonText `json:"id"`
			Name      string   `json:"name"`
			AliasName string   `json:"alias_name"`
		} `json:"actresses"`
	} `json:"props"`
}

func (p *fc2InertiaPage) article() *fc2Article {
	if p.Props.Article != nil {
		return p.Props.Article
	}
	return nil
}

// parseFC2InertiaPage finds the Inertia JSON script on the page.
func parseFC2InertiaPage(text string) (*fc2InertiaPage, bool) {
	for _, m := range fc2InertiaScript.FindAllStringSubmatch(text, 10) {
		body := strings.TrimSpace(m[1])
		if !strings.Contains(body, `"props"`) {
			continue
		}
		var p fc2InertiaPage
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			continue
		}
		if p.Props.Article != nil || p.Component == "Articles/Show" {
			return &p, true
		}
	}
	return nil, false
}

func (f *FC2CMADB) do(ctx context.Context, req *http.Request) (int, []byte, http.Header, error) {
	if err := spendRequest(ctx); err != nil {
		return 0, nil, nil, err
	}
	if err := f.slot.Wait(ctx); err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("User-Agent", browserUA)
	resp, err := f.HTTP.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return 0, nil, nil, err
	}
	switch resp.StatusCode {
	case http.StatusNotFound:
		return resp.StatusCode, body, resp.Header, nil
	case http.StatusForbidden, http.StatusTooManyRequests:
		return resp.StatusCode, body, resp.Header, &RateLimitError{
			Status:     resp.StatusCode,
			RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
			Reason:     fmt.Sprintf("fc2cmadb HTTP %d", resp.StatusCode),
		}
	case http.StatusOK:
	default:
		return resp.StatusCode, body, resp.Header, fmt.Errorf("fc2cmadb HTTP %d", resp.StatusCode)
	}
	if strings.Contains(string(body), "Just a moment") || strings.Contains(string(body), "cf-challenge") {
		return resp.StatusCode, body, resp.Header, &RateLimitError{Status: http.StatusForbidden, Reason: "fc2cmadb anti-bot page"}
	}
	return resp.StatusCode, body, resp.Header, nil
}

func (f *FC2CMADB) Search(ctx context.Context, q Query) ([]Candidate, error) {
	id := fc2VideoID(q.Number)
	if id == "" {
		return nil, nil
	}
	return []Candidate{{Source: "fc2cmadb", ID: id, Title: q.Number}}, nil
}

func (f *FC2CMADB) Fetch(ctx context.Context, c Candidate) (*Draft, error) {
	want := fc2VideoID(c.ID)
	if want == "" {
		return nil, ErrNotFound
	}
	pageURL := f.base() + "/articles/" + want
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "ja,zh-CN;q=0.8")
	status, body, _, err := f.do(ctx, req)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, ErrNotFound
	}
	page, ok := parseFC2InertiaPage(string(body))
	if !ok || page.article() == nil {
		return nil, ErrNotFound
	}
	art := page.article()
	if got := strings.TrimSpace(string(art.VideoID)); got != "" && got != want {
		return nil, ErrNotFound
	}
	d := &Draft{
		Source:      "fc2cmadb",
		SourceID:    want,
		URL:         pageURL,
		Title:       fc2StripTitleCode(art.Title, want),
		ReleaseDate: strings.TrimSpace(art.ReleaseDate),
		DurationSec: fc2DurationSec(art.Duration),
		Maker:       "FC2-PPV",
		CoverURL:    fc2StorageOriginal(art.ImageURL),
		ExternalIDs: map[string]string{"fc2": want},
	}
	if art.Writer != nil {
		d.Label = strings.TrimSpace(art.Writer.Name)
	}
	for _, t := range art.Tags {
		if n := strings.TrimSpace(t.Name); n != "" {
			d.Tags = append(d.Tags, n)
		}
	}

	// Actresses are an Inertia deferred prop: ask for that one prop only.
	if actors, err := f.fetchActresses(ctx, pageURL, page.Version, page.Component); err != nil {
		return nil, err
	} else {
		d.Actors = actors
	}
	return d, nil
}

// fetchActresses performs the Inertia partial reload for props.actresses.
// A refusal error is returned so the caller's cooldown applies; any other
// failure just means the draft lands without actresses.
func (f *FC2CMADB) fetchActresses(ctx context.Context, pageURL, version, component string) ([]Actor, error) {
	if version == "" || component == "" {
		return nil, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return nil, nil
	}
	req.Header.Set("Accept", "text/html, application/xhtml+xml")
	req.Header.Set("X-Inertia", "true")
	req.Header.Set("X-Inertia-Version", version)
	req.Header.Set("X-Inertia-Partial-Component", component)
	req.Header.Set("X-Inertia-Partial-Data", "actresses")
	req.Header.Set("Referer", pageURL)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	status, body, _, err := f.do(ctx, req)
	if err != nil {
		var rl *RateLimitError
		if errors.As(err, &rl) {
			return nil, err
		}
		return nil, nil
	}
	if status != http.StatusOK {
		return nil, nil
	}
	var partial fc2InertiaPage
	if err := json.Unmarshal(body, &partial); err != nil {
		return nil, nil
	}
	var out []Actor
	seen := map[string]bool{}
	for _, a := range partial.Props.Actresses {
		name := strings.TrimSpace(a.Name)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, Actor{Name: name, Gender: "female", SourceID: strings.TrimSpace(string(a.ID))})
	}
	return out, nil
}
