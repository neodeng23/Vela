package c115

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func testContent(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte((i*31 + i/251) % 251)
	}
	return b
}

func TestRangeReaderReadAtAcrossBlocks(t *testing.T) {
	content := testContent((2 << 20) + 123456)
	var fileReqs atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected 115 api call: %s", r.URL.Path)
	})
	fs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fileReqs.Add(1)
		if r.URL.Path != "/file" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Range") == "" {
			t.Errorf("missing Range header")
		}
		if got := r.Header.Get("User-Agent"); got != c.ua {
			t.Errorf("CDN UA = %q", got)
		}
		http.ServeContent(w, r, "f.bin", time.Time{}, bytes.NewReader(content))
	}))
	t.Cleanup(fs.Close)
	c.direct.set(c.directCacheKey("pc1"), DirectURL{
		URL: fs.URL + "/file", Size: int64(len(content)), Pickcode: "pc1",
		UserAgent: c.ua, ExpiresAt: time.Now().Add(time.Hour),
	})
	r, err := c.NewRangeReader(context.Background(), "pc1")
	if err != nil {
		t.Fatalf("NewRangeReader: %v", err)
	}
	buf := make([]byte, 1_500_000)
	n, err := r.ReadAt(buf, 300_000)
	if err != nil || n != len(buf) {
		t.Fatalf("ReadAt = %d, %v", n, err)
	}
	if !bytes.Equal(buf, content[300_000:300_000+len(buf)]) {
		t.Fatal("ReadAt content mismatch")
	}
	if got := fileReqs.Load(); got != 2 {
		t.Fatalf("expected 2 block requests, got %d", got)
	}
	// A second identical ReadAt is served entirely from the block cache.
	if _, err := r.ReadAt(buf, 300_000); err != nil {
		t.Fatalf("second ReadAt: %v", err)
	}
	if got := fileReqs.Load(); got != 2 {
		t.Fatalf("block cache miss: requests = %d", got)
	}
}

func TestRangeReaderReadSeek(t *testing.T) {
	content := testContent(3_000_100)
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected 115 api call: %s", r.URL.Path)
	})
	fs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "f.bin", time.Time{}, bytes.NewReader(content))
	}))
	t.Cleanup(fs.Close)
	c.direct.set(c.directCacheKey("pc1"), DirectURL{
		URL: fs.URL + "/file", Size: int64(len(content)), Pickcode: "pc1",
		UserAgent: c.ua, ExpiresAt: time.Now().Add(time.Hour),
	})
	r, err := c.NewRangeReader(context.Background(), "pc1")
	if err != nil {
		t.Fatalf("NewRangeReader: %v", err)
	}
	if r.Size() != int64(len(content)) {
		t.Fatalf("Size = %d", r.Size())
	}
	head := make([]byte, 100)
	if n, err := r.Read(head); err != nil || n != 100 || !bytes.Equal(head, content[:100]) {
		t.Fatalf("Read head = %d, %v", n, err)
	}
	if pos, err := r.Seek(0, io.SeekEnd); err != nil || pos != int64(len(content)) {
		t.Fatalf("Seek end = %d, %v", pos, err)
	}
	if n, err := r.Read(head); n != 0 || err != io.EOF {
		t.Fatalf("Read at EOF = %d, %v", n, err)
	}
	if pos, err := r.Seek(-10, io.SeekEnd); err != nil || pos != int64(len(content)-10) {
		t.Fatalf("Seek -10 = %d, %v", pos, err)
	}
	tail := make([]byte, 10)
	if n, err := r.Read(tail); err != nil || n != 10 || !bytes.Equal(tail, content[len(content)-10:]) {
		t.Fatalf("Read tail = %d, %v", n, err)
	}
	if _, err := r.Seek(5, io.SeekStart); err != nil {
		t.Fatalf("Seek start: %v", err)
	}
	if pos, err := r.Seek(10, io.SeekCurrent); err != nil || pos != 15 {
		t.Fatalf("Seek current = %d, %v", pos, err)
	}
	mid := make([]byte, 3)
	if _, err := r.Read(mid); err != nil || !bytes.Equal(mid, content[15:18]) {
		t.Fatalf("Read mid = %q, %v", mid, err)
	}
	if _, err := r.Seek(-1, io.SeekStart); err == nil {
		t.Fatal("negative seek should fail")
	}
}

func TestRangeReaderBoundaries(t *testing.T) {
	content := testContent(100)
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {})
	fs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "f.bin", time.Time{}, bytes.NewReader(content))
	}))
	t.Cleanup(fs.Close)
	c.direct.set(c.directCacheKey("pc1"), DirectURL{
		URL: fs.URL + "/file", Size: 100, Pickcode: "pc1",
		UserAgent: c.ua, ExpiresAt: time.Now().Add(time.Hour),
	})
	r, err := c.NewRangeReader(context.Background(), "pc1")
	if err != nil {
		t.Fatalf("NewRangeReader: %v", err)
	}
	buf := make([]byte, 10)
	n, err := r.ReadAt(buf, 95)
	if n != 5 || err != io.EOF || !bytes.Equal(buf[:5], content[95:]) {
		t.Fatalf("ReadAt tail = %d, %v", n, err)
	}
	if n, err := r.ReadAt(buf, 100); n != 0 || err != io.EOF {
		t.Fatalf("ReadAt at EOF = %d, %v", n, err)
	}
	if _, err := r.ReadAt(buf, -1); err == nil {
		t.Fatal("negative offset should fail")
	}
}

func TestRangeReaderServerIgnoresRange(t *testing.T) {
	content := testContent(1_500_000)
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {})
	fs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Always 200 with the full body, ignoring Range.
		w.Header().Set("Content-Length", strconv.Itoa(len(content)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(content)
	}))
	t.Cleanup(fs.Close)
	c.direct.set(c.directCacheKey("pc1"), DirectURL{
		URL: fs.URL + "/file", Size: int64(len(content)), Pickcode: "pc1",
		UserAgent: c.ua, ExpiresAt: time.Now().Add(time.Hour),
	})
	r, err := c.NewRangeReader(context.Background(), "pc1")
	if err != nil {
		t.Fatalf("NewRangeReader: %v", err)
	}
	buf := make([]byte, 1000)
	n, err := r.ReadAt(buf, 1_234_567)
	if err != nil || n != 1000 {
		t.Fatalf("ReadAt = %d, %v", n, err)
	}
	if !bytes.Equal(buf, content[1_234_567:1_235_567]) {
		t.Fatal("ReadAt mismatch for 200 full-body response")
	}
}

func TestRangeReaderRefreshesOn401(t *testing.T) {
	var downCalls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/app/chrome/downurl" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		downCalls.Add(1)
		writeJSON(w, map[string]any{"state": false, "errno": 20121, "message": "not found"})
	})
	fs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(fs.Close)
	key := c.directCacheKey("pc1")
	c.direct.set(key, DirectURL{
		URL: fs.URL + "/file", Size: 100, Pickcode: "pc1",
		UserAgent: c.ua, ExpiresAt: time.Now().Add(time.Hour),
	})
	r, err := c.NewRangeReader(context.Background(), "pc1")
	if err != nil {
		t.Fatalf("NewRangeReader: %v", err)
	}
	if _, err := r.ReadAt(make([]byte, 10), 0); err == nil {
		t.Fatal("ReadAt should fail after CDN 401 and failed refresh")
	}
	if downCalls.Load() == 0 {
		t.Fatal("401 did not trigger a direct-url refresh")
	}
	if _, ok := c.direct.get(key); ok {
		t.Fatal("stale direct url should have been invalidated")
	}
}
