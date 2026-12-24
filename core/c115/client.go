package c115

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	defaultUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/125.0.0.0 Safari/537.36"
	riskBackoff      = 10 * time.Minute
)

// retryBackoff is a var so tests can shorten it.
var retryBackoff = 500 * time.Millisecond

// essentialCookies are the only cookie keys that matter for 115 API auth.
var essentialCookies = map[string]bool{
	"UID": true, "CID": true, "SEID": true, "KID": true, "acw_tc": true,
}

var uidPrefix = regexp.MustCompile(`^(\d+)_`)

type endpoints struct {
	webapi     string
	proapi     string
	my115      string
	qrcode     string
	passport   string
	uplb       string
	appversion string
}

func defaultEndpoints() endpoints {
	return endpoints{
		webapi:     "https://webapi.115.com",
		proapi:     "https://proapi.115.com",
		my115:      "https://my.115.com",
		qrcode:     "https://qrcodeapi.115.com",
		passport:   "https://passportapi.115.com",
		uplb:       "https://uplb.115.com",
		appversion: "https://appversion.115.com",
	}
}

// Client is the 115 API client for one account cookie.
type Client struct {
	ua     string
	userID string
	hc     *http.Client
	lim    *Limiter
	ep     endpoints

	mu      sync.Mutex
	cookies map[string]string

	direct *directCache
	xfer   *transferState
}

// Option customises a Client.
type Option func(*Client)

func WithUserAgent(ua string) Option {
	return func(c *Client) {
		if ua != "" {
			c.ua = ua
		}
	}
}

func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		if hc != nil {
			c.hc = hc
		}
	}
}

// WithoutLimiter detaches the client from the account-wide pacer and its
// risk-control backoff. Playback uses it (SakuraMedia's pace_webapi=False):
// start-of-play direct-URL resolution must never queue behind a scan or batch
// pacing slot.
func WithoutLimiter() Option {
	return func(c *Client) { c.lim = nil }
}

func WithLimiter(l *Limiter) Option {
	return func(c *Client) {
		if l != nil {
			c.lim = l
		}
	}
}

// New creates a Client from a cookie string ("UID=...; CID=...; ...").
// Only the five essential cookie keys are kept.
func New(cookie string, opts ...Option) (*Client, error) {
	all := parseCookies(cookie)
	kept := make(map[string]string, len(essentialCookies))
	for k, v := range all {
		if essentialCookies[k] {
			kept[k] = v
		}
	}
	uid := kept["UID"]
	m := uidPrefix.FindStringSubmatch(uid)
	if m == nil {
		return nil, newError(KindAuth, "115 cookie missing valid UID")
	}
	c := &Client{
		ua:      defaultUserAgent,
		userID:  m[1],
		hc:      &http.Client{Timeout: 30 * time.Second},
		lim:     defaultLimiter,
		ep:      defaultEndpoints(),
		cookies: kept,
		direct:  newDirectCache(),
		xfer:    newTransferState(),
	}
	for _, o := range opts {
		o(c)
	}
	return c, nil
}

// UserID returns the numeric 115 user id parsed from the cookie.
func (c *Client) UserID() string { return c.userID }

// UserAgent returns the UA used for every request (and for CDN downloads).
func (c *Client) UserAgent() string { return c.ua }

// Cookies returns a copy of the essential cookie map.
func (c *Client) Cookies() map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]string, len(c.cookies))
	for k, v := range c.cookies {
		out[k] = v
	}
	return out
}

// CookieString renders the cookies as a "k=v; ..." header value.
func (c *Client) CookieString() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cookieHeaderLocked()
}

func (c *Client) cookieHeaderLocked() string {
	keys := make([]string, 0, len(c.cookies))
	for k := range c.cookies {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+c.cookies[k])
	}
	return strings.Join(parts, "; ")
}

func (c *Client) mergeSetCookies(resp *http.Response) {
	cks := resp.Cookies()
	if len(cks) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, ck := range cks {
		if !essentialCookies[ck.Name] {
			continue
		}
		if ck.Value == "" {
			delete(c.cookies, ck.Name)
			continue
		}
		c.cookies[ck.Name] = ck.Value
	}
}

func parseCookies(raw string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(raw, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		out[strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	return out
}

type apiRequest struct {
	method  string
	url     string
	params  url.Values
	form    url.Values
	body    []byte
	headers map[string]string
}

func (c *Client) wait(ctx context.Context) error {
	if c.lim == nil {
		return nil
	}
	return c.lim.Wait(ctx)
}

func (c *Client) blockRisk(d time.Duration) {
	if c.lim != nil {
		c.lim.Block(d)
	}
}

// do sends one API request with pacing, retry (idempotent methods only) and
// status handling. Callers own the returned body.
func (c *Client) do(ctx context.Context, r apiRequest) (*http.Response, error) {
	u := r.url
	if len(r.params) > 0 {
		u += "?" + r.params.Encode()
	}
	method := r.method
	if method == "" {
		method = http.MethodGet
	}
	retryable := method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
	attempts := 1
	if retryable {
		attempts = 3
	}

	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		if err := c.wait(ctx); err != nil {
			return nil, err
		}
		var body io.Reader
		switch {
		case r.body != nil:
			body = bytes.NewReader(r.body)
		case r.form != nil:
			body = strings.NewReader(r.form.Encode())
		}
		req, err := http.NewRequestWithContext(ctx, method, u, body)
		if err != nil {
			return nil, newError(KindRequest, err.Error())
		}
		req.Header.Set("User-Agent", c.ua)
		c.mu.Lock()
		if ck := c.cookieHeaderLocked(); ck != "" {
			req.Header.Set("Cookie", ck)
		}
		c.mu.Unlock()
		if r.form != nil {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		for k, v := range r.headers {
			req.Header.Set(k, v)
		}
		resp, err := c.hc.Do(req)
		if err != nil {
			lastErr = newError(KindRequest, "115 network error: "+err.Error())
			if attempt < attempts {
				time.Sleep(retryBackoff * time.Duration(attempt))
				continue
			}
			return nil, lastErr
		}
		c.mergeSetCookies(resp)

		switch {
		case resp.StatusCode >= 200 && resp.StatusCode < 300:
			return resp, nil
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			resp.Body.Close()
			return nil, newError(KindAuth, "115 login expired (HTTP "+fmt.Sprint(resp.StatusCode)+")")
		case resp.StatusCode == http.StatusMethodNotAllowed:
			resp.Body.Close()
			c.blockRisk(riskBackoff)
			return nil, &Error{Kind: KindRisk, Msg: "115 risk control (HTTP 405) host=" + urlHost(u), RetryAfter: riskBackoff}
		case resp.StatusCode == http.StatusBadRequest:
			snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			if bytes.Contains(snippet, []byte("Request Header Or Cookie Too Large")) {
				return nil, newError(KindRequest, "115 cookie header too large")
			}
			if strings.HasPrefix(u, c.ep.webapi) {
				c.blockRisk(riskBackoff)
				return nil, &Error{Kind: KindRisk, Msg: "115 risk control (HTTP 400) host=" + urlHost(u), RetryAfter: riskBackoff}
			}
			return nil, newError(KindRequest, "115 request rejected (HTTP 400)")
		default:
			status := resp.StatusCode
			resp.Body.Close()
			if status >= 500 && status < 600 && attempt < attempts {
				time.Sleep(retryBackoff * time.Duration(attempt))
				continue
			}
			return nil, newError(KindRequest, fmt.Sprintf("115 request failed (HTTP %d)", status))
		}
	}
	return nil, lastErr
}

// jsonCall performs a request and decodes its JSON object body.
func (c *Client) jsonCall(ctx context.Context, r apiRequest, allowMissingState bool) (map[string]any, error) {
	resp, err := c.do(ctx, r)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, newError(KindRequest, "115 response read failed: "+err.Error())
	}
	payload, err := decodeJSONObject(body)
	if err != nil {
		return nil, err
	}
	if st, ok := payload["state"]; ok {
		if !truthy(st) {
			return nil, errorFromPayload(payload, r.url)
		}
	} else if !allowMissingState {
		return nil, newError(KindRequest, "115 response missing state")
	}
	return payload, nil
}

func decodeJSONObject(body []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var payload map[string]any
	if err := dec.Decode(&payload); err != nil {
		return nil, newError(KindRequest, "115 returned invalid JSON")
	}
	return payload, nil
}

var (
	authErrnos      = map[int]bool{99: true, 911: true, 50003: true, 50004: true, 99999: true, 990009: true, 990017: true, 20130827: true}
	notFoundErrnos  = map[int]bool{20121: true, 20125: true, 990002: true, 4100003: true, 4100008: true}
	duplicateErrnos = map[int]bool{20004: true}
)

// errorFromPayload maps a state=false payload to a typed *Error.
func errorFromPayload(payload map[string]any, endpoint string) error {
	errno := asInt(firstPresent(payload, "errno", "errNo", "code"))
	msg := asString(firstPresent(payload, "error", "error_msg", "message", "msg"))
	if msg == "" {
		msg = "115 request rejected"
	}
	// 115's async file-operation lock ("删除[...]操作尚未执行完成") can carry an
	// errno that overlaps the auth set; it is transient, not an auth failure.
	if strings.Contains(msg, "操作尚未执行完成") {
		return newErrno(KindRequest, msg, errno)
	}
	if authErrnos[errno] {
		return newErrno(KindAuth, msg, errno)
	}
	path := ""
	if u, err := url.Parse(endpoint); err == nil {
		path = u.Path
	}
	if notFoundErrnos[errno] ||
		(path == "/category/get" && errno == 70005) ||
		(path == "/files/get_info" && (errno == 20018 || errno == 800001)) {
		return newErrno(KindNotFound, msg, errno)
	}
	if duplicateErrnos[errno] {
		return newErrno(KindDuplicate, msg, errno)
	}
	return newErrno(KindRequest, msg, errno)
}

func truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case json.Number:
		f, err := x.Float64()
		return err == nil && f != 0
	case float64:
		return x != 0
	case string:
		return x != "" && x != "0" && x != "false"
	}
	return false
}

func firstPresent(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			return v
		}
	}
	return nil
}

func asString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(x)
	}
}

func asInt(v any) int {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return int(i)
		}
		if f, err := x.Float64(); err == nil {
			return int(f)
		}
		return 0
	case float64:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	case string:
		var i int
		if _, err := fmt.Sscanf(x, "%d", &i); err == nil {
			return i
		}
	}
	return 0
}

func asInt64(v any) int64 {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		if f, err := x.Float64(); err == nil {
			return int64(f)
		}
	case float64:
		return int64(x)
	case int64:
		return x
	case int:
		return int64(x)
	case string:
		var i int64
		if _, err := fmt.Sscanf(x, "%d", &i); err == nil {
			return i
		}
	}
	return 0
}

func urlHost(u string) string {
	if pu, err := url.Parse(u); err == nil {
		return pu.Host
	}
	return ""
}

// CheckAlive probes the login state via my.115.com (no redirects followed).
func (c *Client) CheckAlive(ctx context.Context) (bool, error) {
	if err := c.wait(ctx); err != nil {
		return false, err
	}
	hc := *c.hc
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	u := c.ep.my115 + "/?ct=guide&ac=status"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false, newError(KindRequest, err.Error())
	}
	req.Header.Set("User-Agent", c.ua)
	c.mu.Lock()
	req.Header.Set("Cookie", c.cookieHeaderLocked())
	c.mu.Unlock()
	resp, err := hc.Do(req)
	if err != nil {
		return false, newError(KindRequest, "115 login status probe failed: "+err.Error())
	}
	defer resp.Body.Close()
	c.mergeSetCookies(resp)
	switch resp.StatusCode {
	case http.StatusFound, http.StatusUnauthorized, http.StatusForbidden:
		return false, nil
	case http.StatusMethodNotAllowed:
		c.blockRisk(riskBackoff)
		return false, &Error{Kind: KindRisk, Msg: "115 risk control (HTTP 405) host=" + urlHost(u), RetryAfter: riskBackoff}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, newError(KindRequest, fmt.Sprintf("115 login status probe failed (HTTP %d)", resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return false, newError(KindRequest, "115 login status probe read failed")
	}
	payload, err := decodeJSONObject(body)
	if err != nil {
		return false, newError(KindRequest, "115 login status probe returned invalid JSON")
	}
	st, ok := payload["state"]
	if !ok {
		return false, newError(KindRequest, "115 login status probe returned invalid data")
	}
	return truthy(st), nil
}

// SpaceUsage is the account-level storage usage.
type SpaceUsage struct {
	TotalBytes int64
	UsedBytes  int64
	FreeBytes  int64
}

// SpaceUsage queries the account's storage usage.
func (c *Client) SpaceUsage(ctx context.Context) (*SpaceUsage, error) {
	payload, err := c.jsonCall(ctx, apiRequest{url: c.ep.webapi + "/user/space"}, false)
	if err != nil {
		return nil, err
	}
	data, ok := payload["data"].(map[string]any)
	if !ok {
		return nil, newError(KindRequest, "115 space data invalid")
	}
	return &SpaceUsage{
		TotalBytes: spaceSize(data["all_total"]),
		UsedBytes:  spaceSize(data["all_use"]),
		FreeBytes:  spaceSize(data["all_remain"]),
	}, nil
}

func spaceSize(v any) int64 {
	m, ok := v.(map[string]any)
	if !ok {
		return 0
	}
	n, ok := m["size"].(json.Number)
	if !ok {
		return 0
	}
	f, err := n.Float64()
	if err != nil || f < 0 {
		return 0
	}
	return int64(f)
}
