package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Storage view (plan §8.2): the two derived caches are reported by size and
// emptied on request; user data (DB, originals) is never under these roots.
func TestCacheStatsAndClean(t *testing.T) {
	s, _ := newTestServer(t)
	s.dataDir = t.TempDir()
	mk := func(rel string, n int) {
		p := filepath.Join(s.dataDir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mk("cache/hls/a/seg1.ts", 1000)
	mk("cache/hls/a/seg2.ts", 1500)
	mk("cache/remux/f1.mp4", 5000)
	mk("image-thumbs/ab/cd.jpg", 300)
	mk("vela.db", 99999) // user data next to the caches: must not be counted or touched
	h := s.routes()

	// Missing caches report zeros, not an error.
	s2, _ := newTestServer(t)
	s2.dataDir = t.TempDir()
	rec := doRequest(s2.routes(), http.MethodGet, "/api/cache/stats", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("stats on empty dir = %d", rec.Code)
	}

	rec = doRequest(h, http.MethodGet, "/api/cache/stats", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("stats = %d %s", rec.Code, rec.Body.String())
	}
	var st cacheStats
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.PlaybackBytes != 7500 || st.PlaybackFiles != 3 {
		t.Fatalf("playback stats = %+v, want 7500/3", st)
	}
	if st.ImageThumbs != 300 || st.ImageThumbCnt != 1 {
		t.Fatalf("thumb stats = %+v, want 300/1", st)
	}
	if st.PlaybackMax != playbackCacheMaxBytes || st.ImageThumbMax != imageThumbCacheMaxBytes {
		t.Fatalf("caps = %+v", st)
	}
	for _, k := range []string{`"playback_bytes"`, `"image_thumbs_bytes"`, `"max_bytes"`} {
		if !strings.Contains(rec.Body.String(), k) {
			t.Fatalf("stats missing %s", k)
		}
	}

	// Bad target → 400, nothing deleted.
	rec = doRequest(h, http.MethodPost, "/api/cache/clean", `{"target":"db"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad target = %d", rec.Code)
	}
	if _, err := os.Stat(filepath.Join(s.dataDir, "cache/hls/a/seg1.ts")); err != nil {
		t.Fatal("bad target must not delete anything")
	}
	rec = doRequest(h, http.MethodPost, "/api/cache/clean", `not json`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json = %d", rec.Code)
	}

	// Clean playback: cache/ emptied, image-thumbs and vela.db untouched.
	rec = doRequest(h, http.MethodPost, "/api/cache/clean", `{"target":"playback"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("clean playback = %d %s", rec.Code, rec.Body.String())
	}
	var res cacheCleanResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.Target != "playback" || res.RemovedFiles != 3 || res.FreedBytes != 7500 || res.RemainingBytes != 0 {
		t.Fatalf("clean result = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(s.dataDir, "cache/hls/a/seg1.ts")); !os.IsNotExist(err) {
		t.Fatal("playback file still there")
	}
	if _, err := os.Stat(filepath.Join(s.dataDir, "image-thumbs/ab/cd.jpg")); err != nil {
		t.Fatal("image_thumbs must survive a playback clean")
	}
	if _, err := os.Stat(filepath.Join(s.dataDir, "vela.db")); err != nil {
		t.Fatal("vela.db must survive")
	}

	// Clean image_thumbs.
	rec = doRequest(h, http.MethodPost, "/api/cache/clean", `{"target":"image_thumbs"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("clean thumbs = %d", rec.Code)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if res.RemovedFiles != 1 || res.FreedBytes != 300 {
		t.Fatalf("thumb clean result = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(s.dataDir, "image-thumbs/ab/cd.jpg")); !os.IsNotExist(err) {
		t.Fatal("thumb file still there")
	}

	// Stats after: zeros.
	rec = doRequest(h, http.MethodGet, "/api/cache/stats", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &st)
	if st.PlaybackBytes != 0 || st.ImageThumbs != 0 {
		t.Fatalf("stats after clean = %+v", st)
	}

	// Cleaning an already-empty cache is a 200 no-op.
	rec = doRequest(h, http.MethodPost, "/api/cache/clean", `{"target":"playback"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"removed_files":0`) {
		t.Fatalf("clean empty = %d %s", rec.Code, rec.Body.String())
	}
}
