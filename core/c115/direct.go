package c115

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// DirectURL is a resolved 115 CDN download URL for one file.
type DirectURL struct {
	FileID    string
	FileName  string
	Size      int64
	SHA1      string
	Pickcode  string
	URL       string
	UserAgent string
	// IssuedAt is when the URL was resolved from 115 (zero on hand-built
	// values). The cache uses it to cap reuse regardless of the URL's own t=
	// expiry.
	IssuedAt  time.Time
	ExpiresAt time.Time
}

type directCacheItem struct {
	value     DirectURL
	expiresAt time.Time
}

type directCache struct {
	mu    sync.Mutex
	items map[string]directCacheItem
}

func newDirectCache() *directCache {
	return &directCache{items: map[string]directCacheItem{}}
}

const directCacheSafetyMargin = 30 * time.Second

// directCacheMaxTTL caps how long a resolved direct URL is reused. The URL's
// signed t= expiry is days out, but 115 links have been observed to fail much
// earlier (community reports ~1h) and an old link buys nothing — SakuraMedia
// caps its 115 link cache at 10 minutes the same way.
const directCacheMaxTTL = 10 * time.Minute

// downURLBatchSize is how many pickcodes go into one chrome downurl call.
// The chrome app accepts comma-joined pickcodes (about 50ms extra per extra
// pickcode); batching keeps API call count, and risk-control exposure, low.
const downURLBatchSize = 20

// LinkStale reports whether a resolved direct URL is older than the cache
// would reuse it for. A caller holding a link across a long stream (the
// relay rotates slices for an hour-long film) should re-resolve before
// opening a new slice on a stale one instead of waiting for 401/403.
func LinkStale(d *DirectURL) bool {
	return d != nil && !d.IssuedAt.IsZero() && time.Since(d.IssuedAt) >= directCacheMaxTTL
}

func (d *directCache) get(key string) (DirectURL, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	item, ok := d.items[key]
	if !ok {
		return DirectURL{}, false
	}
	if !item.expiresAt.IsZero() && time.Now().Add(directCacheSafetyMargin).After(item.expiresAt) {
		delete(d.items, key)
		return DirectURL{}, false
	}
	return item.value, true
}

func (d *directCache) set(key string, value DirectURL) {
	if value.IssuedAt.IsZero() {
		value.IssuedAt = time.Now()
	}
	expiry := value.ExpiresAt
	if max := value.IssuedAt.Add(directCacheMaxTTL); expiry.IsZero() || expiry.After(max) {
		expiry = max
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.items[key] = directCacheItem{value: value, expiresAt: expiry}
}

func (d *directCache) invalidatePickcode(pickcode string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	prefix := pickcode + "|"
	for k := range d.items {
		if strings.HasPrefix(k, prefix) {
			delete(d.items, k)
		}
	}
}

func (c *Client) directCacheKey(pickcode string) string {
	fp := sha256.Sum256([]byte(c.CookieString()))
	return pickcode + "|" + c.ua + "|" + hex.EncodeToString(fp[:8])
}

// InvalidateDirect drops cached direct URLs for pickcode (after 401/403).
func (c *Client) InvalidateDirect(pickcode string) {
	c.direct.invalidatePickcode(pickcode)
}

// CachedDirectURL returns a still-valid cached CDN URL for pickcode without
// contacting 115. A coalescing caller (server directURLBatcher) uses it so
// cache hits are served immediately instead of waiting behind a paced batch
// queue.
func (c *Client) CachedDirectURL(pickcode string) (DirectURL, bool) {
	if pickcode == "" {
		return DirectURL{}, false
	}
	return c.direct.get(c.directCacheKey(pickcode))
}

// DirectURL resolves (and caches) the CDN URL for one pickcode.
func (c *Client) DirectURL(ctx context.Context, pickcode string) (*DirectURL, error) {
	if pickcode == "" {
		return nil, newError(KindRequest, "pickcode is required")
	}
	got, err := c.DirectURLs(ctx, []string{pickcode})
	if err != nil {
		return nil, err
	}
	d, ok := got[pickcode]
	if !ok {
		return nil, newError(KindNotFound, "115 direct url payload has no url")
	}
	return &d, nil
}

// DirectURLs resolves CDN URLs for a batch of pickcodes. Cached entries are
// reused; the missing pickcodes are requested from the chrome downurl API in
// chunks of downURLBatchSize. Returned map is keyed by pickcode (only
// resolved entries are present).
func (c *Client) DirectURLs(ctx context.Context, pickcodes []string) (map[string]DirectURL, error) {
	out := make(map[string]DirectURL, len(pickcodes))
	var missing []string
	seen := make(map[string]bool, len(pickcodes))
	for _, pc := range pickcodes {
		if pc == "" || seen[pc] {
			continue
		}
		seen[pc] = true
		if v, ok := c.direct.get(c.directCacheKey(pc)); ok {
			out[pc] = v
			continue
		}
		missing = append(missing, pc)
	}
	for i := 0; i < len(missing); i += downURLBatchSize {
		end := i + downURLBatchSize
		if end > len(missing) {
			end = len(missing)
		}
		got, err := c.fetchDirectBatch(ctx, missing[i:end])
		if err != nil {
			return out, err
		}
		for pc, d := range got {
			out[pc] = d
			c.direct.set(c.directCacheKey(pc), d)
		}
	}
	return out, nil
}

// fetchDirectBatch calls /app/chrome/downurl for one chunk of pickcodes.
func (c *Client) fetchDirectBatch(ctx context.Context, pickcodes []string) (map[string]DirectURL, error) {
	encoded, err := encryptDownURLPayload(map[string]any{
		"pickcode": strings.Join(pickcodes, ","),
		"user_id":  c.userID,
	})
	if err != nil {
		return nil, err
	}
	payload, err := c.jsonCall(ctx, apiRequest{
		method:  http.MethodPost,
		url:     c.ep.proapi + "/app/chrome/downurl",
		form:    url.Values{"data": {encoded}},
		headers: map[string]string{"User-Agent": c.ua, "Referer": "https://115.com/"},
	}, false)
	if err != nil {
		return nil, err
	}
	encrypted := asString(payload["data"])
	if encrypted == "" {
		return nil, newError(KindNotFound, "115 returned no direct url")
	}
	decoded, err := decryptDownURLPayload(encrypted)
	if err != nil {
		return nil, err
	}
	out := c.decodeDownURLEntries(decoded)
	if len(pickcodes) == 1 && len(out) == 1 {
		if _, ok := out[pickcodes[0]]; !ok {
			// Single-pick response whose payload does not repeat the pickcode
			// we asked for: attribute it to the request.
			for _, d := range out {
				d.Pickcode = pickcodes[0]
				return map[string]DirectURL{pickcodes[0]: d}, nil
			}
		}
	}
	return out, nil
}

// decodeDownURLEntries maps a decrypted downurl payload (fileID → info) to
// entries keyed by pickcode.
func (c *Client) decodeDownURLEntries(decoded map[string]any) map[string]DirectURL {
	out := make(map[string]DirectURL, len(decoded))
	for fileID, raw := range decoded {
		value, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		urlValue, ok := value["url"].(map[string]any)
		if !ok {
			continue
		}
		link := asString(urlValue["url"])
		if link == "" {
			continue
		}
		d := DirectURL{
			FileID:    fileID,
			FileName:  asString(value["file_name"]),
			Size:      asInt64(value["file_size"]),
			SHA1:      asString(value["sha1"]),
			Pickcode:  asString(value["pick_code"]),
			URL:       link,
			UserAgent: c.ua,
			IssuedAt:  time.Now(),
			ExpiresAt: directURLExpiry(link),
		}
		pc := d.Pickcode
		if pc == "" {
			pc = fileID
		}
		out[pc] = d
	}
	return out
}

func directURLExpiry(link string) time.Time {
	u, err := url.Parse(link)
	if err != nil {
		return time.Time{}
	}
	t := u.Query().Get("t")
	if t == "" {
		return time.Time{}
	}
	sec, err := strconv.ParseInt(t, 10, 64)
	if err != nil || sec <= 0 || !allDigits(t) {
		return time.Time{}
	}
	return time.Unix(sec, 0)
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
