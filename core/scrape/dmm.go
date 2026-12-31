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
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// dmmPolicy is DMM's own pacing: 2s between GraphQL requests (Peach's
// default for DMM), a refusal cools down from 15 minutes doubling to 24
// hours, a 429 pauses 15 minutes (or Retry-After), and one work gets 6
// requests (guessed cid, search fallback, and a couple of detail checks).
var dmmPolicy = Policy{
	HostInterval:   2 * time.Second,
	RefusePause:    15 * time.Minute,
	RefuseCap:      24 * time.Hour,
	RateLimitPause: 15 * time.Minute,
	MaxRequests:    6,
}

// DMM queries the public FANZA/video GraphQL endpoint
// (api.video.dmm.co.jp/graphql). Protocol facts (endpoint, query fields,
// cid layout, search fallback) follow Peach's dmm-graphql source notes; no
// login or cookie is needed.
type DMM struct {
	HTTP *http.Client
	Base string
	slot *Slot

	mu    sync.Mutex
	cache map[string]*dmmContent
}

// NewDMM builds the DMM source; each instance owns its HTTP client and host
// slot (shared through dataDir across processes).
func NewDMM(dataDir string) *DMM {
	return &DMM{
		HTTP: newSourceHTTPClient(),
		slot: NewSlot(dataDir, "api.video.dmm.co.jp", dmmPolicy.HostInterval),
	}
}

func (d *DMM) Name() string { return "dmm" }

func (d *DMM) Policy() Policy { return dmmPolicy }

func (d *DMM) base() string {
	if d.Base != "" {
		return strings.TrimRight(d.Base, "/")
	}
	return "https://api.video.dmm.co.jp"
}

const dmmDetailQuery = `query PeachContent($id: ID!) { ppvContent(id: $id) { id title description makerContentId makerReleasedAt duration maker { id name } label { id name } series { id name } actresses { id name } directors { id name } genres { id name } packageImage { largeUrl mediumUrl } sampleImages { imageUrl } } }`
const dmmSearchQuery = `query PeachSearch($limit: Int!, $sort: ContentSearchPPVSort!, $queryWord: String) { legacySearchPPV(limit: $limit, sort: $sort, queryWord: $queryWord) { result { contents { id } } } }`

type dmmName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type dmmContent struct {
	ID              string          `json:"id"`
	Title           string          `json:"title"`
	Description     string          `json:"description"`
	MakerContentID  string          `json:"makerContentId"`
	MakerReleasedAt string          `json:"makerReleasedAt"`
	Duration        json.RawMessage `json:"duration"`
	Maker           *dmmName        `json:"maker"`
	Label           *dmmName        `json:"label"`
	Series          *dmmName        `json:"series"`
	Actresses       []dmmName       `json:"actresses"`
	Directors       []dmmName       `json:"directors"`
	Genres          []dmmName       `json:"genres"`
	PackageImage    struct {
		LargeURL  string `json:"largeUrl"`
		MediumURL string `json:"mediumUrl"`
	} `json:"packageImage"`
	SampleImages []struct {
		ImageURL string `json:"imageUrl"`
	} `json:"sampleImages"`
}

var (
	dmmCodeRe = regexp.MustCompile(`^(\d{3})?([A-Z]{2,8})-?(\d{1,5})([A-Z]{0,2})$`)
	dmmCIDRe  = regexp.MustCompile(`^(?:h_\d+|\d+)?([a-z]+)(\d+)([a-z]*)$`)
	// dmmURLIDRe extracts the content id from a DMM work page URL:
	// video.dmm.co.jp/av/content/?id=ssis00123 or …/detail/=/cid=ssis00123/.
	dmmURLIDRe = regexp.MustCompile(`(?i)^https?://(?:[a-z0-9-]+\.)*dmm\.co\.jp/\S*?(?:[?&]id=|[?&/]cid=)([a-z0-9_]+)`)
)

func dmmCodeParts(code string) (prefix, letters, num, suffix string, ok bool) {
	m := dmmCodeRe.FindStringSubmatch(strings.ToUpper(strings.TrimSpace(code)))
	if m == nil {
		return
	}
	serial := regexp.MustCompile(`^(\d+)([A-Z]*)$`).FindStringSubmatch(m[3] + m[4])
	if serial == nil {
		return
	}
	return m[1], m[2], serial[1], serial[2], true
}

// guessedCID applies DMM's common cid layout: lowercase letters + 5-digit
// serial (prefix preserved) + lowercase suffix.
func guessedCID(code string) string {
	prefix, letters, num, suffix, ok := dmmCodeParts(code)
	if !ok {
		return ""
	}
	n, err := strconv.Atoi(num)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s%s%05d%s", prefix, strings.ToLower(letters), n, strings.ToLower(suffix))
}

func dmmMatchingCIDs(code string, cids []string) []string {
	prefix, letters, num, suffix, ok := dmmCodeParts(code)
	if !ok {
		return nil
	}
	want, _ := strconv.Atoi(num)
	type hit struct {
		hasSuffix bool
		cid       string
	}
	var found []hit
	for _, cid := range cids {
		text := strings.ToLower(cid)
		m := dmmCIDRe.FindStringSubmatch(text)
		if m == nil || m[1] != strings.ToLower(letters) {
			continue
		}
		n, err := strconv.Atoi(m[2])
		if err != nil || n != want {
			continue
		}
		if suffix != "" && m[3] != strings.ToLower(suffix) {
			continue
		}
		if prefix != "" && !strings.HasPrefix(text, prefix) {
			continue
		}
		found = append(found, hit{m[3] != "", cid})
	}
	sort.SliceStable(found, func(i, j int) bool { return !found[i].hasSuffix && found[j].hasSuffix })
	out := make([]string, 0, len(found))
	for _, h := range found {
		out = append(out, h.cid)
	}
	return out
}

func dmmReleaseDate(v string) string {
	// makerReleasedAt is an ISO timestamp; its date is JST (+09:00).
	if v == "" {
		return ""
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.In(time.FixedZone("JST", 9*3600)).Format("2006-01-02")
	}
	if len(v) >= 10 {
		return v[:10]
	}
	return v
}

func (d *DMM) graphql(ctx context.Context, query string, vars map[string]any) (map[string]json.RawMessage, error) {
	body, _ := json.Marshal(map[string]any{"query": query, "variables": vars})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.base()+"/graphql", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if err := spendRequest(ctx); err != nil {
		return nil, err
	}
	if err := d.slot.Wait(ctx); err != nil {
		return nil, err
	}
	resp, err := d.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusForbidden, http.StatusTooManyRequests:
		return nil, &RateLimitError{
			Status:     resp.StatusCode,
			RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
			Reason:     fmt.Sprintf("dmm HTTP %d", resp.StatusCode),
		}
	case http.StatusOK:
	default:
		return nil, fmt.Errorf("dmm HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	var doc struct {
		Data   map[string]json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("dmm decode: %w", err)
	}
	if len(doc.Data) == 0 {
		msg := "no data"
		if len(doc.Errors) > 0 {
			msg = doc.Errors[0].Message
		}
		return nil, fmt.Errorf("dmm graphql refused: %s", msg)
	}
	return doc.Data, nil
}

func (d *DMM) detail(ctx context.Context, cid string) (*dmmContent, error) {
	d.mu.Lock()
	if c, ok := d.cache[cid]; ok {
		d.mu.Unlock()
		return c, nil
	}
	d.mu.Unlock()
	data, err := d.graphql(ctx, dmmDetailQuery, map[string]any{"id": cid})
	if err != nil {
		return nil, err
	}
	raw, ok := data["ppvContent"]
	if !ok || string(raw) == "null" {
		return nil, ErrNotFound
	}
	var c dmmContent
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("dmm decode content: %w", err)
	}
	if c.ID == "" {
		return nil, ErrNotFound
	}
	d.mu.Lock()
	if d.cache == nil {
		d.cache = map[string]*dmmContent{}
	}
	d.cache[cid] = &c
	d.mu.Unlock()
	return &c, nil
}

func dmmContentNumber(c *dmmContent) string {
	if c.MakerContentID != "" {
		return c.MakerContentID
	}
	if m := dmmCIDRe.FindStringSubmatch(strings.ToLower(c.ID)); m != nil {
		if n, err := strconv.Atoi(m[2]); err == nil {
			return fmt.Sprintf("%s-%s%03d%s", strings.ToUpper(m[1]), "", n, strings.ToUpper(m[3]))
		}
	}
	return ""
}

func (d *DMM) Search(ctx context.Context, q Query) ([]Candidate, error) {
	if u := strings.TrimSpace(q.URL); u != "" {
		// Link scrape: a DMM work page (video.dmm.co.jp/av/content/?id=… or the
		// legacy dmm.co.jp/…/detail/=/cid=…) names the content id directly.
		m := dmmURLIDRe.FindStringSubmatch(u)
		if m == nil {
			return nil, nil
		}
		return []Candidate{{Source: "dmm", ID: m[1]}}, nil
	}
	if strings.TrimSpace(q.Number) == "" {
		return nil, nil
	}
	want := numberKey(q.Number)
	if guess := guessedCID(q.Number); guess != "" {
		if c, err := d.detail(ctx, guess); err == nil {
			if numberKey(dmmContentNumber(c)) == want {
				return []Candidate{{Source: "dmm", ID: c.ID, Title: q.Number}}, nil
			}
		} else if !isNotFound(err) {
			return nil, err
		}
	}
	_, letters, num, _, ok := dmmCodeParts(q.Number)
	if !ok {
		return nil, nil
	}
	data, err := d.graphql(ctx, dmmSearchQuery, map[string]any{
		"limit": 30, "sort": "RELEASE_DATE", "queryWord": letters + " " + num,
	})
	if err != nil {
		return nil, err
	}
	var sr struct {
		Contents []struct {
			ID string `json:"id"`
		} `json:"contents"`
	}
	if raw, ok := data["legacySearchPPV"]; ok {
		var outer struct {
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(raw, &outer); err == nil && len(outer.Result) > 0 {
			_ = json.Unmarshal(outer.Result, &sr)
		}
	}
	cids := make([]string, 0, len(sr.Contents))
	for _, c := range sr.Contents {
		cids = append(cids, c.ID)
	}
	for _, cid := range dmmMatchingCIDs(q.Number, cids) {
		c, err := d.detail(ctx, cid)
		if err != nil {
			if isNotFound(err) {
				continue
			}
			return nil, err
		}
		if numberKey(dmmContentNumber(c)) == want {
			return []Candidate{{Source: "dmm", ID: c.ID, Title: q.Number}}, nil
		}
	}
	return nil, nil
}

func isNotFound(err error) bool {
	return errors.Is(err, ErrNotFound)
}

func (d *DMM) Fetch(ctx context.Context, c Candidate) (*Draft, error) {
	item, err := d.detail(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	if c.Title != "" && numberKey(dmmContentNumber(item)) != numberKey(c.Title) {
		return nil, ErrNotFound
	}
	draft := &Draft{
		Source:      "dmm",
		SourceID:    item.ID,
		URL:         "https://video.dmm.co.jp/av/content/?id=" + item.ID,
		Title:       strings.TrimSpace(item.Title),
		Synopsis:    strings.TrimSpace(item.Description),
		CoverURL:    item.PackageImage.LargeURL,
		ReleaseDate: dmmReleaseDate(item.MakerReleasedAt),
	}
	if item.Maker != nil {
		draft.Maker = strings.TrimSpace(item.Maker.Name)
	}
	if item.Label != nil {
		draft.Label = strings.TrimSpace(item.Label.Name)
	}
	if item.Series != nil {
		draft.SeriesName = strings.TrimSpace(item.Series.Name)
	}
	if item.Duration != nil {
		var dur float64
		if err := json.Unmarshal(item.Duration, &dur); err != nil {
			var s string
			if json.Unmarshal(item.Duration, &s) == nil {
				dur, _ = strconv.ParseFloat(s, 64)
			}
		}
		if dur > 0 {
			draft.DurationSec = int64(dur)
		}
	}
	for _, a := range item.Actresses {
		if n := strings.TrimSpace(a.Name); n != "" {
			draft.Actors = append(draft.Actors, Actor{Name: n, Gender: "female", SourceID: a.ID})
		}
	}
	for _, dr := range item.Directors {
		if n := strings.TrimSpace(dr.Name); n != "" {
			if draft.Director == "" {
				draft.Director = n
			}
		}
	}
	for _, g := range item.Genres {
		if n := strings.TrimSpace(g.Name); n != "" {
			draft.Tags = append(draft.Tags, n)
		}
	}
	return draft, nil
}
