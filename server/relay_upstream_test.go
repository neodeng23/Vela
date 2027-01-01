package main

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/neodeng23/Vela/core/c115"
	"github.com/neodeng23/Vela/core/model"
)

// fastRelayTimings shrinks the watchdog clocks so rotation tests run in a few
// hundred milliseconds instead of seconds.
func fastRelayTimings(t *testing.T) {
	t.Helper()
	saved := []time.Duration{upstreamTick, upstreamWindow, upstreamMinConnAge, upstreamMinSpan, upstreamHealthyFor, upstreamBackoffMin, upstreamBackoffMax}
	upstreamTick = 20 * time.Millisecond
	upstreamWindow = 120 * time.Millisecond
	upstreamMinConnAge = 60 * time.Millisecond
	upstreamMinSpan = 100 * time.Millisecond
	upstreamHealthyFor = 600 * time.Millisecond
	upstreamBackoffMin = 60 * time.Millisecond
	upstreamBackoffMax = 240 * time.Millisecond
	t.Cleanup(func() {
		upstreamTick, upstreamWindow, upstreamMinConnAge, upstreamMinSpan = saved[0], saved[1], saved[2], saved[3]
		upstreamHealthyFor, upstreamBackoffMin, upstreamBackoffMax = saved[4], saved[5], saved[6]
	})
}

func relayPattern(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*31 + 7)
	}
	return b
}

// fakeRelay115 is a directURLer whose URL is chosen by an index that
// InvalidateDirect advances (to simulate re-resolving a broken link).
type fakeRelay115 struct {
	mu          sync.Mutex
	urls        []string
	idx         int
	resolves    int
	invalidates int
	// issuedAt, when non-zero, is stamped on every resolved link (tests
	// that need a link older than the cache TTL).
	issuedAt time.Time
}

func newFakeRelay115(urls ...string) *fakeRelay115 {
	return &fakeRelay115{urls: urls}
}

func (f *fakeRelay115) DirectURL(_ context.Context, pickcode string) (*c115.DirectURL, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resolves++
	i := f.idx
	if i >= len(f.urls) {
		i = len(f.urls) - 1
	}
	issued := time.Now()
	if !f.issuedAt.IsZero() {
		issued = f.issuedAt
	}
	return &c115.DirectURL{Pickcode: pickcode, URL: f.urls[i], UserAgent: "test-ua", IssuedAt: issued}, nil
}

func (f *fakeRelay115) InvalidateDirect(string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invalidates++
	if f.idx+1 < len(f.urls) {
		f.idx++
	}
}

func (f *fakeRelay115) counts() (resolves, invalidates int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.resolves, f.invalidates
}

func insertRelay115File(t *testing.T, db *sql.DB, size, bitrate int64) int64 {
	t.Helper()
	now := model.Now()
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('L','movie','115','cid',?)`, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	fileRes, err := db.Exec(`INSERT INTO media_file (library_id, file_kind, cid, pickcode, parent_cid, size_bytes, relative_path, file_name, match_status, valid, bitrate, created_at)
		VALUES (?, 'video', 'fid1', 'pc1', 'pcid', ?, 'a.mp4', 'a.mp4', 'matched', 1, ?, ?)`, libID, size, bitrate, now)
	if err != nil {
		t.Fatal(err)
	}
	fid, _ := fileRes.LastInsertId()
	return fid
}

// cdnSliceRange parses the bounded "bytes=a-b" Range header the relay sends.
func cdnSliceRange(r *http.Request, size int64) (start, end int64, ok bool) {
	h := r.Header.Get("Range")
	if !strings.HasPrefix(h, "bytes=") {
		return 0, 0, false
	}
	a, b, found := strings.Cut(strings.TrimPrefix(h, "bytes="), "-")
	if !found {
		return 0, 0, false
	}
	start, errA := strconv.ParseInt(a, 10, 64)
	end, errB := strconv.ParseInt(b, 10, 64)
	if errA != nil || errB != nil || start < 0 || end < start || end >= size {
		return 0, 0, false
	}
	return start, end, true
}

func writeCDNSliceHeaders(w http.ResponseWriter, start, end int64, size int64) {
	w.Header().Set("Content-Type", "video/x-matroska")
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
	w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	w.WriteHeader(http.StatusPartialContent)
}

func serveCDNSlice(w http.ResponseWriter, r *http.Request, data []byte) {
	start, end, ok := cdnSliceRange(r, int64(len(data)))
	if !ok {
		http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
		return
	}
	writeCDNSliceHeaders(w, start, end, int64(len(data)))
	_, _ = w.Write(data[start : end+1])
}

// trickle writes the requested range one KiB at a time, 150 ms apart
// (~7 KB/s) until the client cancels: a collapsed 115 connection.
func trickle(w http.ResponseWriter, r *http.Request, data []byte) {
	start, end, ok := cdnSliceRange(r, int64(len(data)))
	if !ok {
		http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
		return
	}
	writeCDNSliceHeaders(w, start, end, int64(len(data)))
	f, _ := w.(http.Flusher)
	for i := start; i <= end; {
		n := min(int64(1024), end-i+1)
		if _, err := w.Write(data[i : i+n]); err != nil {
			return
		}
		if f != nil {
			f.Flush()
		}
		i += n
		select {
		case <-r.Context().Done():
			return
		case <-time.After(150 * time.Millisecond):
		}
	}
}

type slowResponseWriter struct {
	header http.Header
	code   int
	buf    bytes.Buffer
	delay  time.Duration
}

func (w *slowResponseWriter) Header() http.Header {
	if w.header == nil {
		w.header = http.Header{}
	}
	return w.header
}

func (w *slowResponseWriter) WriteHeader(code int) { w.code = code }

func (w *slowResponseWriter) Write(p []byte) (int, error) {
	time.Sleep(w.delay)
	return w.buf.Write(p)
}

func (w *slowResponseWriter) Flush() {}

func TestRelay115SlicesOnFreshConnections(t *testing.T) {
	s, db := newTestServer(t)
	data := relayPattern(17 << 20) // 17 MiB → 16 MiB slice + 1 MiB tail
	var mu sync.Mutex
	var ranges []string
	remotes := map[string]bool{}
	closeReqs := 0
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ranges = append(ranges, r.Header.Get("Range"))
		remotes[r.RemoteAddr] = true
		if r.Close {
			closeReqs++
		}
		mu.Unlock()
		serveCDNSlice(w, r, data)
	}))
	defer cdn.Close()
	direct := newFakeRelay115(cdn.URL + "/f")
	s.play = direct
	fid := insertRelay115File(t, db, int64(len(data)), 1_600_000) // need 200 KB/s
	h := s.routes()
	base := "/api/files/" + strconv.FormatInt(fid, 10) + "/stream"

	rec := doRequest(h, http.MethodGet, base, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("stream = %d %s", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != len(data) || !bytes.Equal(rec.Body.Bytes(), data) {
		t.Fatalf("body mismatch: len=%d", rec.Body.Len())
	}
	if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(len(data)) {
		t.Fatalf("content-length = %q", got)
	}
	if cr := rec.Header().Get("Content-Range"); cr != "" {
		t.Fatalf("full response must not carry Content-Range: %q", cr)
	}
	mu.Lock()
	got := append([]string(nil), ranges...)
	conns := len(remotes)
	closed := closeReqs
	mu.Unlock()
	want := []string{
		fmt.Sprintf("bytes=0-%d", upstreamSliceBytes-1),
		fmt.Sprintf("bytes=%d-%d", upstreamSliceBytes, len(data)-1),
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("upstream ranges = %v, want %v", got, want)
	}
	if conns != 2 || closed != 2 {
		t.Fatalf("upstream connections = %d (req.Close=%d), want 2 fresh connections", conns, closed)
	}

	// Bounded Range from the client → 206 with Content-Range.
	rngReq := httptest.NewRequest(http.MethodGet, base, nil)
	rngReq.Header.Set("Range", "bytes=100-199")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, rngReq)
	if rr.Code != http.StatusPartialContent || !bytes.Equal(rr.Body.Bytes(), data[100:200]) {
		t.Fatalf("range stream = %d len=%d", rr.Code, rr.Body.Len())
	}
	if cr := rr.Header().Get("Content-Range"); cr != fmt.Sprintf("bytes 100-199/%d", len(data)) {
		t.Fatalf("content-range = %q", cr)
	}
	if cl := rr.Header().Get("Content-Length"); cl != "100" {
		t.Fatalf("range content-length = %q", cl)
	}

	// Suffix Range: last 10 bytes.
	sufReq := httptest.NewRequest(http.MethodGet, base, nil)
	sufReq.Header.Set("Range", "bytes=-10")
	sr := httptest.NewRecorder()
	h.ServeHTTP(sr, sufReq)
	if sr.Code != http.StatusPartialContent || !bytes.Equal(sr.Body.Bytes(), data[len(data)-10:]) {
		t.Fatalf("suffix stream = %d bodylen=%d", sr.Code, sr.Body.Len())
	}
	if cr := sr.Header().Get("Content-Range"); cr != fmt.Sprintf("bytes %d-%d/%d", len(data)-10, len(data)-1, len(data)) {
		t.Fatalf("suffix content-range = %q", cr)
	}
}

func TestRelay115RotatesOnSlowUpstream(t *testing.T) {
	fastRelayTimings(t)
	s, db := newTestServer(t)
	data := relayPattern(1 << 20) // 1 MiB, one slice
	var reqCount atomic.Int32
	var mu sync.Mutex
	var ranges []string
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := reqCount.Add(1)
		mu.Lock()
		ranges = append(ranges, r.Header.Get("Range"))
		mu.Unlock()
		if n == 1 {
			// First connection: fast first 8 KiB then collapse to ~7 KB/s.
			start, end, ok := cdnSliceRange(r, int64(len(data)))
			if !ok {
				http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
				return
			}
			writeCDNSliceHeaders(w, start, end, int64(len(data)))
			f, _ := w.(http.Flusher)
			_, _ = w.Write(data[start:min(start+8192, end+1)])
			if f != nil {
				f.Flush()
			}
			for i := min(start+8192, end+1); i <= end; {
				nn := min(int64(1024), end-i+1)
				if _, err := w.Write(data[i : i+nn]); err != nil {
					return
				}
				if f != nil {
					f.Flush()
				}
				i += nn
				select {
				case <-r.Context().Done():
					return
				case <-time.After(150 * time.Millisecond):
				}
			}
			return
		}
		serveCDNSlice(w, r, data)
	}))
	defer cdn.Close()
	direct := newFakeRelay115(cdn.URL + "/f")
	s.play = direct
	fid := insertRelay115File(t, db, int64(len(data)), 1_600_000) // need 200 KB/s
	h := s.routes()
	base := "/api/files/" + strconv.FormatInt(fid, 10)

	rec := doRequest(h, http.MethodGet, base+"/stream", "")
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), data) {
		t.Fatalf("stream = %d len=%d", rec.Code, rec.Body.Len())
	}
	if reqCount.Load() < 2 {
		t.Fatalf("upstream requests = %d, want a rotated retry", reqCount.Load())
	}
	mu.Lock()
	rs := append([]string(nil), ranges...)
	mu.Unlock()
	if len(rs) < 2 || !strings.HasPrefix(rs[1], "bytes=") || strings.HasPrefix(rs[1], "bytes=0-") {
		t.Fatalf("second upstream request must resume mid-file: %v", rs)
	}
	live, ok := s.relayLiveOf(fid)
	if !ok || live.Rotations < 1 {
		t.Fatalf("live stats rotations = %+v ok=%v", live, ok)
	}
	if live.NeedBps != 200000 {
		t.Fatalf("need bps = %v, want 200000", live.NeedBps)
	}
	statsRec := doRequest(h, http.MethodGet, base+"/stream-stats", "")
	for _, key := range []string{`"rotations"`, `"need_bps"`, `"upstream_bps"`, `"client_blocked_ms"`, `"read_wait_ms"`} {
		if !strings.Contains(statsRec.Body.String(), key) {
			t.Fatalf("stream-stats missing %s: %s", key, statsRec.Body.String())
		}
	}
}

func TestRelay115SlowClientDoesNotRotate(t *testing.T) {
	fastRelayTimings(t)
	s, db := newTestServer(t)
	data := relayPattern(512 << 10)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveCDNSlice(w, r, data)
	}))
	defer cdn.Close()
	s.play = newFakeRelay115(cdn.URL + "/f")
	fid := insertRelay115File(t, db, int64(len(data)), 1_600_000)
	h := s.routes()
	req := httptest.NewRequest(http.MethodGet, "/api/files/"+strconv.FormatInt(fid, 10)+"/stream", nil)
	w := &slowResponseWriter{delay: 30 * time.Millisecond}
	h.ServeHTTP(w, req)
	if w.code != http.StatusOK || w.buf.Len() != len(data) {
		t.Fatalf("slow client stream = %d len=%d", w.code, w.buf.Len())
	}
	live, ok := s.relayLiveOf(fid)
	if !ok {
		t.Fatal("no live stats published")
	}
	if live.Rotations != 0 {
		t.Fatalf("slow client must not trigger rotations: %d", live.Rotations)
	}
	if live.ClientBlockedMs <= 0 {
		t.Fatalf("client_blocked_ms = %d, want > 0 for a slow client", live.ClientBlockedMs)
	}
}

func TestRelay115RotationKeepsRangeEnd(t *testing.T) {
	fastRelayTimings(t)
	s, db := newTestServer(t)
	data := relayPattern(64 << 10)
	var mu sync.Mutex
	var ranges []string
	var reqCount int
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		ranges = append(ranges, r.Header.Get("Range"))
		n := reqCount
		reqCount++
		mu.Unlock()
		if n == 0 {
			trickle(w, r, data)
			return
		}
		serveCDNSlice(w, r, data)
	}))
	defer cdn.Close()
	s.play = newFakeRelay115(cdn.URL + "/f")
	fid := insertRelay115File(t, db, int64(len(data)), 1_600_000)
	h := s.routes()
	req := httptest.NewRequest(http.MethodGet, "/api/files/"+strconv.FormatInt(fid, 10)+"/stream", nil)
	req.Header.Set("Range", "bytes=1000-10099")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusPartialContent {
		t.Fatalf("status = %d %s", rr.Code, rr.Body.String())
	}
	if !bytes.Equal(rr.Body.Bytes(), data[1000:10100]) {
		t.Fatalf("range body mismatch: len=%d want 9100", rr.Body.Len())
	}
	if cr := rr.Header().Get("Content-Range"); cr != fmt.Sprintf("bytes 1000-10099/%d", len(data)) {
		t.Fatalf("content-range = %q", cr)
	}
	mu.Lock()
	rs := append([]string(nil), ranges...)
	mu.Unlock()
	if len(rs) < 2 {
		t.Fatalf("upstream requests = %v, want a rotated retry", rs)
	}
	for i, rg := range rs {
		if !strings.HasSuffix(rg, "-10099") {
			t.Fatalf("upstream request %d range = %q, must keep the requested end", i, rg)
		}
	}
}

func TestRelay115RefreshesLinkAfterBadRotations(t *testing.T) {
	fastRelayTimings(t)
	s, db := newTestServer(t)
	data := relayPattern(256 << 10)
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		trickle(w, r, data)
	}))
	defer slow.Close()
	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveCDNSlice(w, r, data)
	}))
	defer fast.Close()
	direct := newFakeRelay115(slow.URL+"/slow", fast.URL+"/fast")
	s.play = direct
	fid := insertRelay115File(t, db, int64(len(data)), 1_600_000)
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fid, 10)+"/stream", "")
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), data) {
		t.Fatalf("stream = %d len=%d", rec.Code, rec.Body.Len())
	}
	resolves, invalidates := direct.counts()
	if invalidates != 1 || resolves < 2 {
		t.Fatalf("resolves=%d invalidates=%d, want a link refresh after 2 bad rotations", resolves, invalidates)
	}
}

func TestRelay115HEADAndRangeErrors(t *testing.T) {
	s, db := newTestServer(t)
	data := relayPattern(100)
	var reqCount atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount.Add(1)
		serveCDNSlice(w, r, data)
	}))
	defer cdn.Close()
	s.play = newFakeRelay115(cdn.URL + "/f")
	fid := insertRelay115File(t, db, int64(len(data)), 1_600_000)
	h := s.routes()
	base := "/api/files/" + strconv.FormatInt(fid, 10) + "/stream"

	head := httptest.NewRequest(http.MethodHead, base, nil)
	hr := httptest.NewRecorder()
	h.ServeHTTP(hr, head)
	if hr.Code != http.StatusOK || hr.Body.Len() != 0 ||
		hr.Header().Get("Content-Length") != "100" || hr.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("HEAD = %d len=%d headers=%v", hr.Code, hr.Body.Len(), hr.Header())
	}
	if reqCount.Load() != 0 {
		t.Fatalf("HEAD must not open an upstream slice (requests=%d)", reqCount.Load())
	}

	for _, hdr := range []string{"bytes=500-600", "bytes=0-1,4-5", "bytes=50-10", "byte=1"} {
		req := httptest.NewRequest(http.MethodGet, base, nil)
		req.Header.Set("Range", hdr)
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		if rr.Code != http.StatusRequestedRangeNotSatisfiable {
			t.Fatalf("range %q = %d, want 416", hdr, rr.Code)
		}
		if cr := rr.Header().Get("Content-Range"); cr != "bytes */100" {
			t.Fatalf("range %q content-range = %q", hdr, cr)
		}
	}
	if reqCount.Load() != 0 {
		t.Fatalf("unsatisfiable ranges must not hit upstream (requests=%d)", reqCount.Load())
	}

	rec := doRequest(h, http.MethodGet, base, "")
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), data) {
		t.Fatalf("plain stream = %d %s", rec.Code, rec.Body.String())
	}
}

func TestRelay115RateLimited403(t *testing.T) {
	s, db := newTestServer(t)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("<html>115 pmt rate limited</html>"))
	}))
	defer cdn.Close()
	direct := newFakeRelay115(cdn.URL + "/f")
	s.play = direct
	fid := insertRelay115File(t, db, 1000, 1_600_000)
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fid, 10)+"/stream", "")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"code":"115_unavailable"`) {
		t.Fatalf("rate limited stream = %d %s", rec.Code, rec.Body.String())
	}
	if _, invalidates := direct.counts(); invalidates != 0 {
		t.Fatalf("rate-limited 403 must not invalidate the direct url (invalidates=%d)", invalidates)
	}
}

func TestUpstreamBackoffGapLadder(t *testing.T) {
	saved := [2]time.Duration{upstreamBackoffMin, upstreamBackoffMax}
	defer func() { upstreamBackoffMin, upstreamBackoffMax = saved[0], saved[1] }()
	upstreamBackoffMin = 2 * time.Second
	upstreamBackoffMax = 30 * time.Second
	got := []time.Duration{}
	g := time.Duration(0)
	for i := 0; i < 6; i++ {
		g = nextUpstreamGap(g)
		got = append(got, g)
	}
	want := []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("gap ladder = %v, want %v", got, want)
		}
	}
}

// TestRelay115RotatesOnStalledUpstream: the upstream sends its headers and
// the first 8 KiB, then never returns from the handler (Read blocks
// forever). The watchdog must count the time blocked inside Read and
// rotate; before the fix only completed Reads fed readWait, so a total
// stall never tripped and the client hung.
func TestRelay115RotatesOnStalledUpstream(t *testing.T) {
	fastRelayTimings(t)
	s, db := newTestServer(t)
	data := relayPattern(1 << 20)
	var reqCount atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if reqCount.Add(1) == 1 {
			start, end, ok := cdnSliceRange(r, int64(len(data)))
			if !ok {
				http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
				return
			}
			writeCDNSliceHeaders(w, start, end, int64(len(data)))
			f, _ := w.(http.Flusher)
			_, _ = w.Write(data[start : start+8192])
			if f != nil {
				f.Flush()
			}
			<-r.Context().Done() // stall: Read on our side never returns
			return
		}
		serveCDNSlice(w, r, data)
	}))
	defer cdn.Close()
	s.play = newFakeRelay115(cdn.URL + "/f")
	fid := insertRelay115File(t, db, int64(len(data)), 1_600_000)
	h := s.routes()
	base := "/api/files/" + strconv.FormatInt(fid, 10)

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- doRequest(h, http.MethodGet, base+"/stream", "")
	}()
	var rec *httptest.ResponseRecorder
	select {
	case rec = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stream handler still blocked on a stalled upstream: watchdog did not rotate")
	}
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), data) {
		t.Fatalf("stream = %d len=%d", rec.Code, rec.Body.Len())
	}
	if reqCount.Load() < 2 {
		t.Fatalf("upstream requests = %d, want a rotated retry", reqCount.Load())
	}
	live, ok := s.relayLiveOf(fid)
	if !ok || live.Rotations < 1 {
		t.Fatalf("live stats rotations = %+v ok=%v", live, ok)
	}
}

// TestRelay115HealthyStreamClearsBackoff drives watchTick directly: the
// backoff ladder (gap / badRot) must reset once the STREAM has been healthy
// for upstreamHealthyFor — counted across connections, not per connection.
// A 16 MiB slice at any sane rate lives well under the threshold, so with a
// per-connection clock the ladder could only ever climb.
func TestRelay115HealthyStreamClearsBackoff(t *testing.T) {
	fastRelayTimings(t)
	s, db := newTestServer(t)
	fid := insertRelay115File(t, db, 1<<20, 1_600_000)
	st := &relayStream{
		s: s, f: model.MediaFile{ID: fid}, need: 200_000,
		win: newByteWindow(), ctx: context.Background(),
	}
	// Pretend one rotation already happened.
	st.gap = upstreamBackoffMin
	st.badRot = 1

	// A fresh slice: full span of healthy window (bytes well above need,
	// no read wait) for several ticks across TWO connections.
	feed := func(connStart time.Time, ticks int) {
		st.win.resetConn(connStart)
		for i := 0; i < ticks; i++ {
			now := connStart.Add(time.Duration(i+1) * upstreamTick)
			// 1 MiB per tick at a 20 ms tick is far above need.
			st.win.endRead(1<<20, 0)
			st.watchTick(now)
		}
	}
	base := time.Now()
	feed(base, 8) // 160 ms healthy, one connection
	if st.gap == 0 || st.badRot == 0 {
		t.Fatalf("ladder cleared too early: gap=%v badRot=%d (healthyFor=%v)", st.gap, st.badRot, upstreamHealthyFor)
	}
	if st.healthySince.IsZero() {
		t.Fatal("healthy stretch did not start on a healthy window")
	}
	// Next slice opens: resetConn wipes the window but must NOT reset the
	// stream's healthy stretch.
	since := st.healthySince
	feed(base.Add(200*time.Millisecond), 8) // another 160 ms, new connection
	if !st.healthySince.Equal(since) {
		t.Fatalf("resetConn reset the stream-level healthy stretch: %v -> %v", since, st.healthySince)
	}
	if st.gap == 0 || st.badRot == 0 {
		t.Fatalf("ladder cleared before healthyFor: gap=%v badRot=%d since=%v", st.gap, st.badRot, st.healthySince)
	}
	// Keep going past healthyFor (600 ms): a third slice.
	feed(base.Add(400*time.Millisecond), 15) // +300 ms → 620 ms total
	if st.gap != 0 || st.badRot != 0 {
		t.Fatalf("ladder not cleared after a healthy stretch across connections: gap=%v badRot=%d since=%v", st.gap, st.badRot, st.healthySince)
	}
	// An unhealthy window restarts the stretch.
	st.healthySince = time.Time{}
	st.gap = upstreamBackoffMin
	st.badRot = 1
	st.win.resetConn(base.Add(time.Second))
	st.win.endRead(0, 0)
	st.watchTick(base.Add(time.Second + upstreamTick))
	if !st.healthySince.IsZero() {
		t.Fatal("unhealthy window must reset the healthy stretch")
	}
	if st.gap == 0 || st.badRot == 0 {
		t.Fatal("unhealthy window must not clear the ladder")
	}
}

// TestRelay115ErrRotationKeepsBackoff: a read-error rotation (upstream
// opens 206 then the body dies) must interrupt the healthy stretch like a
// slow trip does — otherwise the next healthy window on the new slice sees
// the old healthySince and clears the ladder at once (review 3.1).
func TestRelay115ErrRotationKeepsBackoff(t *testing.T) {
	fastRelayTimings(t)
	s, db := newTestServer(t)
	fid := insertRelay115File(t, db, 1<<20, 1_600_000)
	st := &relayStream{
		s: s, f: model.MediaFile{ID: fid}, need: 200_000,
		win: newByteWindow(), ctx: context.Background(),
		pli: newFakeRelay115("http://127.0.0.1:1/f"),
	}
	var d *c115.DirectURL
	base := time.Now()
	st.win.resetConn(base)
	for i := 0; i < 15; i++ { // 300 ms healthy, past healthyFor? no — need 600
		now := base.Add(time.Duration(i+1) * upstreamTick)
		st.win.endRead(1<<20, 0)
		st.watchTick(now)
	}
	for i := 0; i < 20; i++ { // +400 ms → 700 ms healthy
		now := base.Add(time.Duration(i+16) * upstreamTick)
		st.win.endRead(1<<20, 0)
		st.watchTick(now)
	}
	if st.healthySince.IsZero() {
		t.Fatal("expected a healthy stretch")
	}
	// A read error rotates. The direct URL is not stale and badRot < max,
	// so no refresh; the fake pli is only there for the signature.
	st.rotate("err", &d)
	st.mu.Lock()
	gap, bad := st.gap, st.badRot
	st.mu.Unlock()
	if gap == 0 || bad == 0 {
		t.Fatalf("rotation must set the ladder: gap=%v badRot=%d", gap, bad)
	}
	// New slice: one short healthy window (160 ms < healthyFor 600 ms).
	st.win.resetConn(base.Add(800 * time.Millisecond))
	for i := 0; i < 8; i++ {
		now := base.Add(800*time.Millisecond + time.Duration(i+1)*upstreamTick)
		st.win.endRead(1<<20, 0)
		st.watchTick(now)
	}
	st.mu.Lock()
	gap, bad = st.gap, st.badRot
	st.mu.Unlock()
	if gap == 0 || bad == 0 {
		t.Fatalf("ladder cleared right after an error rotation: gap=%v badRot=%d", gap, bad)
	}
	// And the stretch restarted on the new slice, not inherited.
	since := st.healthySince
	if since.Before(base.Add(800 * time.Millisecond)) {
		t.Fatalf("healthySince not reset by rotate: %v", since)
	}
}

// TestRelay115ErrRotationHonoursGap: an upstream that opens every slice and
// then drops the body at once must not be re-opened at RTT rate — each
// reopen waits for the remaining backoff gap (review 3.2).
func TestRelay115ErrRotationHonoursGap(t *testing.T) {
	fastRelayTimings(t)
	upstreamBackoffMin = 120 * time.Millisecond
	upstreamBackoffMax = 240 * time.Millisecond
	s, db := newTestServer(t)
	data := relayPattern(1 << 20)
	var mu sync.Mutex
	var opens []time.Time
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		opens = append(opens, time.Now())
		mu.Unlock()
		start, end, ok := cdnSliceRange(r, int64(len(data)))
		if !ok {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		writeCDNSliceHeaders(w, start, end, int64(len(data)))
		f, _ := w.(http.Flusher)
		if f != nil {
			f.Flush()
		}
		// Headers sent, body dies immediately.
		panic(http.ErrAbortHandler)
	}))
	defer cdn.Close()
	s.play = newFakeRelay115(cdn.URL + "/f")
	fid := insertRelay115File(t, db, int64(len(data)), 1_600_000)
	h := s.routes()
	base := "/api/files/" + strconv.FormatInt(fid, 10)

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- doRequest(h, http.MethodGet, base+"/stream", "") }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("stream did not give up")
	}
	mu.Lock()
	got := append([]time.Time(nil), opens...)
	mu.Unlock()
	// Each stalled rotation reopens once; the upstreamMaxStallRots-th
	// rotation gives up before reopening. So opens == rotations == max.
	if len(got) != upstreamMaxStallRots {
		t.Fatalf("opens = %d, want exactly %d (one per stalled rotation, then give up instead of reconnecting forever)", len(got), upstreamMaxStallRots)
	}
	for i := 1; i < len(got); i++ {
		if d := got[i].Sub(got[i-1]); d < 100*time.Millisecond {
			t.Fatalf("reopen #%d came %v after the previous one; backoff gap not honoured (opens=%d)", i, d, len(got))
		}
	}
	live, ok := s.relayLiveOf(fid)
	if !ok || live.Rotations != upstreamMaxStallRots {
		t.Fatalf("live rotations = %+v ok=%v, want %d", live, ok, upstreamMaxStallRots)
	}
}

// TestRelay115Deterministic4xxFailsFast: a 404 from the CDN is not going to
// change on retry, so openSlice must not burn the 4-attempt ladder on it.
func TestRelay115Deterministic4xxFailsFast(t *testing.T) {
	fastRelayTimings(t)
	s, db := newTestServer(t)
	data := relayPattern(1 << 20)
	var reqCount atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount.Add(1)
		http.Error(w, "gone", http.StatusNotFound)
	}))
	defer cdn.Close()
	s.play = newFakeRelay115(cdn.URL + "/f")
	fid := insertRelay115File(t, db, int64(len(data)), 1_600_000)
	h := s.routes()
	base := "/api/files/" + strconv.FormatInt(fid, 10)

	started := time.Now()
	rec := doRequest(h, http.MethodGet, base+"/stream", "")
	if d := time.Since(started); d > 500*time.Millisecond {
		t.Fatalf("404 took %v: the open ladder retried a deterministic refusal", d)
	}
	// Every open failure maps to the shared 503 (and feeds the breaker);
	// the point of fail-fast is not burning the ladder, not a new status.
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("404 upstream = %d, want 503", rec.Code)
	}
	// open115Slice's own 401/403 refresh does not apply to 404, so exactly
	// one request, no retry.
	if reqCount.Load() != 1 {
		t.Fatalf("upstream requests = %d, want 1 (fail fast)", reqCount.Load())
	}
}

// TestRelay115RotatesRefreshesStaleLink: a rotation on a link older than
// the cache TTL re-resolves even when badRot has not reached the threshold
// (plan §3.5; review 4.5).
func TestRelay115RotatesRefreshesStaleLink(t *testing.T) {
	fastRelayTimings(t)
	s, db := newTestServer(t)
	data := relayPattern(1 << 20)
	var reqCount atomic.Int32
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if reqCount.Add(1) == 1 {
			start, end, ok := cdnSliceRange(r, int64(len(data)))
			if !ok {
				http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
				return
			}
			writeCDNSliceHeaders(w, start, end, int64(len(data)))
			f, _ := w.(http.Flusher)
			_, _ = w.Write(data[start : start+8192])
			if f != nil {
				f.Flush()
			}
			for i := start + 8192; i <= end; i += 1024 {
				if _, err := w.Write(data[i:min(i+1024, end+1)]); err != nil {
					return
				}
				if f != nil {
					f.Flush()
				}
				select {
				case <-r.Context().Done():
					return
				case <-time.After(150 * time.Millisecond):
				}
			}
			return
		}
		serveCDNSlice(w, r, data)
	}))
	defer cdn.Close()
	// The link was resolved 11 minutes ago: older than the 10-minute cache
	// TTL, so the first rotation must re-resolve it.
	direct := newFakeRelay115(cdn.URL + "/f")
	direct.issuedAt = time.Now().Add(-11 * time.Minute)
	s.play = direct
	fid := insertRelay115File(t, db, int64(len(data)), 1_600_000)
	h := s.routes()
	base := "/api/files/" + strconv.FormatInt(fid, 10)

	rec := doRequest(h, http.MethodGet, base+"/stream", "")
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), data) {
		t.Fatalf("stream = %d len=%d", rec.Code, rec.Body.Len())
	}
	live, _ := s.relayLiveOf(fid)
	if live.Rotations < 1 {
		t.Fatalf("expected the slow first slice to rotate: %+v", live)
	}
	resolves, invalidates := direct.counts()
	if invalidates != 1 || resolves < 2 {
		t.Fatalf("resolves=%d invalidates=%d, want a refresh on the first rotation of a stale link", resolves, invalidates)
	}
}

// TestRelay115FastSlicesStillClearBackoff: a healthy stream made of short
// slices (each under upstreamMinConnAge) must still accumulate a healthy
// stretch and clear the ladder. Before the fix every slice boundary reset
// the window's connection clock, so no tick was ever judgeable and the
// backoff from one early blip stayed for the whole stream (review 3.4).
func TestRelay115FastSlicesStillClearBackoff(t *testing.T) {
	fastRelayTimings(t)
	s, db := newTestServer(t)
	fid := insertRelay115File(t, db, 1<<20, 1_600_000)
	st := &relayStream{
		s: s, f: model.MediaFile{ID: fid}, need: 200_000,
		win: newByteWindow(), ctx: context.Background(),
		pli: newFakeRelay115("http://127.0.0.1:1/f"),
	}
	var d *c115.DirectURL
	// One error rotation puts the ladder up; the URL is fresh and badRot=1
	// so no refresh.
	st.win.resetConn(time.Now())
	st.rotate("err", &d)
	st.mu.Lock()
	if st.gap == 0 || st.badRot != 1 {
		st.mu.Unlock()
		t.Fatalf("precondition: ladder must be up, gap=%v badRot=%d", st.gap, st.badRot)
	}
	st.mu.Unlock()

	// Healthy slices of 60 ms each (< minAge), rolling across boundaries
	// the way run() does: bytes arrive every tick, the slice completes, the
	// next connection starts. Feed for well past healthyFor.
	base := time.Now()
	st.win.resetConn(base)
	tick := 0
	for slice := 0; slice < 20 && st.gap > 0; slice++ {
		for i := 0; i < 3; i++ { // 3 ticks × 20 ms = 60 ms per slice
			tick++
			now := base.Add(time.Duration(tick) * upstreamTick)
			st.win.endRead(1<<20, 0)
			st.watchTick(now)
		}
		// Slice boundary: run() opens the next slice; the window rolls
		// over (same upstream), it is not reset.
		st.win.rollover()
	}
	st.mu.Lock()
	gap, bad := st.gap, st.badRot
	st.mu.Unlock()
	if gap != 0 || bad != 0 {
		t.Fatalf("healthy fast slices never cleared the ladder: gap=%v badRot=%d (ticks=%d)", gap, bad, tick)
	}
}

// TestRelay115RunFastSlicesClearBackoff drives run() end to end over two
// slices that each finish faster than upstreamMinConnAge: the window must
// roll over at the boundary (not reset), so the healthy stretch survives
// and the ladder clears. The first slice is served slowly once to trip a
// rotation, then both slices are served fast.
func TestRelay115RunFastSlicesClearBackoff(t *testing.T) {
	fastRelayTimings(t)
	upstreamHealthyFor = 300 * time.Millisecond
	upstreamSliceBytes = 256 << 10 // 256 KiB slices
	t.Cleanup(func() { upstreamSliceBytes = 16 << 20 })
	s, db := newTestServer(t)
	data := relayPattern(3 << 20) // 3 MiB = 12 slices
	var slow atomic.Bool
	slow.Store(true)
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, end, ok := cdnSliceRange(r, int64(len(data)))
		if !ok {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		writeCDNSliceHeaders(w, start, end, int64(len(data)))
		f, _ := w.(http.Flusher)
		if slow.Load() {
			// Dribble the first slice so the watchdog trips and rotates.
			_, _ = w.Write(data[start : start+1024])
			if f != nil {
				f.Flush()
			}
			select {
			case <-r.Context().Done():
			case <-time.After(2 * time.Second):
			}
			return
		}
		// Headers at once, a pause before the body (the open itself is the
		// slice boundary — the watchdog keeps ticking through it), then
		// the whole slice in one burst so readWait stays near zero like a
		// real fast CDN. 12 slices × 80 ms ≈ 1 s > healthyFor.
		select {
		case <-r.Context().Done():
			return
		case <-time.After(80 * time.Millisecond):
		}
		if _, err := w.Write(data[start : end+1]); err != nil {
			return
		}
		if f != nil {
			f.Flush()
		}
	}))
	defer cdn.Close()
	s.play = newFakeRelay115(cdn.URL + "/f")
	fid := insertRelay115File(t, db, int64(len(data)), 1_600_000)
	h := s.routes()
	base := "/api/files/" + strconv.FormatInt(fid, 10)

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- doRequest(h, http.MethodGet, base+"/stream", "") }()
	// Wait for the first rotation, then serve fast.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if live, ok := s.relayLiveOf(fid); ok && live.Rotations >= 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	slow.Store(false)
	select {
	case rec := <-done:
		if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), data) {
			t.Fatalf("stream = %d len=%d", rec.Code, rec.Body.Len())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("stream did not finish")
	}
	live, _ := s.relayLiveOf(fid)
	if live.Rotations < 1 {
		t.Fatalf("expected the slow first slice to rotate: %+v", live)
	}
	// Twelve fast slices (3 MiB; each is one burst, well under minAge) after
	// the rotation: the ladder must have cleared while it still ran.
	if live.GapMs != 0 || live.BadRotations != 0 {
		t.Fatalf("ladder still up after healthy fast slices: gap=%dms badRot=%d", live.GapMs, live.BadRotations)
	}
}
