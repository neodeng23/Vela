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
const directCacheDefaultTTL = 30 * time.Minute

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
	expiry := value.ExpiresAt
	if expiry.IsZero() {
		expiry = time.Now().Add(directCacheDefaultTTL)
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

// DirectURL resolves (and caches) the CDN URL for a pickcode.
func (c *Client) DirectURL(ctx context.Context, pickcode string) (*DirectURL, error) {
	if pickcode == "" {
		return nil, newError(KindRequest, "pickcode is required")
	}
	key := c.directCacheKey(pickcode)
	if v, ok := c.direct.get(key); ok {
		return &v, nil
	}

	encoded, err := encryptDownURLPayload(map[string]any{
		"pickcode": pickcode,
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
	if len(decoded) == 0 {
		return nil, newError(KindNotFound, "115 returned no direct url")
	}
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
			ExpiresAt: directURLExpiry(link),
		}
		if d.Pickcode == "" {
			d.Pickcode = pickcode
		}
		c.direct.set(key, d)
		return &d, nil
	}
	return nil, newError(KindNotFound, "115 direct url payload has no url")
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
