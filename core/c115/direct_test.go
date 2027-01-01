package c115

import (
	"context"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func TestDirectURLFromFixture(t *testing.T) {
	raw, err := os.ReadFile("testdata/downurl_response.txt")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	fixture := strings.TrimSpace(string(raw))
	var gotData, gotReferer, gotUA string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/app/chrome/downurl" || r.Method != http.MethodPost {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		_ = r.ParseForm()
		gotData = r.PostForm.Get("data")
		gotReferer = r.Header.Get("Referer")
		gotUA = r.Header.Get("User-Agent")
		writeJSON(w, map[string]any{"state": true, "data": fixture})
	})
	d, err := c.DirectURL(context.Background(), "requestedpc")
	if err != nil {
		t.Fatalf("DirectURL: %v", err)
	}
	if gotData == "" {
		t.Fatal("request missing encrypted data")
	}
	if !strings.Contains(gotReferer, "115.com") {
		t.Fatalf("Referer = %q", gotReferer)
	}
	if gotUA != c.ua {
		t.Fatalf("request UA = %q", gotUA)
	}
	if d.Size != 1522452804 {
		t.Fatalf("size = %d", d.Size)
	}
	if utf8.RuneCountInString(d.FileName) != 7 {
		t.Fatalf("file name rune count = %d", utf8.RuneCountInString(d.FileName))
	}
	if !strings.HasPrefix(d.URL, "http") || d.SHA1 == "" || d.Pickcode == "" {
		t.Fatalf("direct url struct incomplete: %+v", d)
	}
	if d.UserAgent != c.ua {
		t.Fatalf("direct user agent = %q", d.UserAgent)
	}
}

func TestDirectURLCacheHitAndInvalidate(t *testing.T) {
	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		writeJSON(w, map[string]any{"state": false, "errno": 20121, "message": "not found"})
	})
	key := c.directCacheKey("p1")
	c.direct.set(key, DirectURL{URL: "http://example.invalid/x", Pickcode: "p1", ExpiresAt: time.Now().Add(time.Hour)})

	d, err := c.DirectURL(context.Background(), "p1")
	if err != nil || d.URL != "http://example.invalid/x" {
		t.Fatalf("cache hit failed: %+v, %v", d, err)
	}
	if calls.Load() != 0 {
		t.Fatalf("cache hit made %d HTTP calls", calls.Load())
	}

	c.InvalidateDirect("p1")
	_, err = c.DirectURL(context.Background(), "p1")
	if !IsKind(err, KindNotFound) {
		t.Fatalf("after invalidate: want not_found, got %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d", calls.Load())
	}
}

func TestDirectURLCacheSafetyMargin(t *testing.T) {
	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		writeJSON(w, map[string]any{"state": false, "errno": 20121, "message": "not found"})
	})
	key := c.directCacheKey("p2")
	c.direct.set(key, DirectURL{URL: "http://example.invalid/x", ExpiresAt: time.Now().Add(10 * time.Second)})
	if _, err := c.DirectURL(context.Background(), "p2"); !IsKind(err, KindNotFound) {
		t.Fatalf("want cache miss -> not_found, got %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expiring entry was served from cache (calls=%d)", calls.Load())
	}
}

func TestDecodeDownURLEntriesBatch(t *testing.T) {
	c := &Client{ua: "UA"}
	decoded := map[string]any{
		"1001": map[string]any{"file_name": "a.mp4", "file_size": float64(123), "sha1": "AA", "pick_code": "p1",
			"url": map[string]any{"url": "https://cdn.example/1?t=1700000000&k=x"}},
		"1002": map[string]any{"file_name": "b.mp4", "file_size": "456", "pick_code": "p2",
			"url": map[string]any{"url": "https://cdn.example/2"}},
		"1003": map[string]any{"file_name": "c.mp4", "url": map[string]any{}},
	}
	out := c.decodeDownURLEntries(decoded)
	if len(out) != 2 {
		t.Fatalf("entries = %d: %+v", len(out), out)
	}
	if out["p1"].Size != 123 || out["p1"].URL != "https://cdn.example/1?t=1700000000&k=x" || out["p1"].ExpiresAt.Unix() != 1700000000 {
		t.Fatalf("p1 = %+v", out["p1"])
	}
	if out["p1"].IssuedAt.IsZero() {
		t.Fatal("decoded direct url must carry IssuedAt")
	}
	if out["p2"].Size != 456 || out["p2"].Pickcode != "p2" || out["p2"].URL != "https://cdn.example/2" {
		t.Fatalf("p2 = %+v", out["p2"])
	}
}

func TestDirectCacheTTLCap(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("cache test should not hit the API")
	})
	issued := time.Now()
	key := c.directCacheKey("p-cap")
	c.direct.set(key, DirectURL{
		URL: "https://cdn.example/f?t=9999999999", Pickcode: "p-cap",
		IssuedAt: issued, ExpiresAt: issued.Add(24 * time.Hour),
	})
	if _, ok := c.direct.get(key); !ok {
		t.Fatal("fresh entry should be a cache hit")
	}
	c.direct.mu.Lock()
	item := c.direct.items[key]
	c.direct.mu.Unlock()
	if !item.expiresAt.After(issued) || item.expiresAt.After(issued.Add(directCacheMaxTTL+time.Second)) {
		t.Fatalf("cache expiry %v should be capped at issued+%v", item.expiresAt, directCacheMaxTTL)
	}
	// A hand-built value without IssuedAt gets "issued now" (still capped).
	c.direct.set("k2", DirectURL{URL: "https://cdn.example/g", ExpiresAt: time.Now().Add(24 * time.Hour)})
	c.direct.mu.Lock()
	item2 := c.direct.items["k2"]
	c.direct.mu.Unlock()
	if item2.expiresAt.After(time.Now().Add(directCacheMaxTTL + 2*time.Second)) {
		t.Fatalf("zero-IssuedAt entry expiry %v not capped", item2.expiresAt)
	}
}

func TestDirectURLExpiryParse(t *testing.T) {
	got := directURLExpiry("https://cdn.example.com/f?t=1700000000&k=abc")
	if got.Unix() != 1700000000 {
		t.Fatalf("expiry = %v", got)
	}
	if !directURLExpiry("https://cdn.example.com/f").IsZero() {
		t.Fatal("missing t should be zero time")
	}
	if !directURLExpiry("https://cdn.example.com/f?t=notanumber").IsZero() {
		t.Fatal("non numeric t should be zero time")
	}
}

func TestLinkStale(t *testing.T) {
	if LinkStale(nil) {
		t.Fatal("nil link is not stale (nothing to compare)")
	}
	if LinkStale(&DirectURL{}) {
		t.Fatal("zero IssuedAt (hand-built) is not stale")
	}
	fresh := &DirectURL{IssuedAt: time.Now().Add(-directCacheMaxTTL + time.Minute)}
	if LinkStale(fresh) {
		t.Fatal("link younger than the cache TTL is not stale")
	}
	old := &DirectURL{IssuedAt: time.Now().Add(-directCacheMaxTTL - time.Second)}
	if !LinkStale(old) {
		t.Fatal("link older than the cache TTL is stale")
	}
	edge := &DirectURL{IssuedAt: time.Now().Add(-directCacheMaxTTL)}
	if !LinkStale(edge) {
		t.Fatal("exactly at the TTL counts as stale (>=, matches the cache's expiry cap)")
	}
}
