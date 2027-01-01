package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeng23/Vela/core/c115"
	"github.com/neodeng23/Vela/core/model"
)

// 115 upstream reading layer for playback.
//
// Measured on 115 CDN (2026-12-31): a fresh connection gets the full signed
// speed cap (25 MiB/s) but a single connection can collapse to <2 MB/s at an
// unpredictable moment, while a fresh connection to the same URL is fast again
// immediately. So the relay never trusts one connection:
//
//   - every upstream request is a bounded 16 MiB Range slice on a brand-new
//     TCP/TLS connection (req.Close; no pooled reuse);
//   - a watchdog measures read-wait vs write-wait inside a sliding window and
//     trips when "we are waiting on upstream while delivery is below the
//     file bitrate" (client backpressure never trips it);
//   - a trip rotates the upstream connection at the exact delivered byte
//     offset without disturbing the client response;
//   - consecutive rotations back off (~2→30 s) and force a direct-URL refresh;
//   - a 403 carrying 115's rate-limit marker ("115 pmt") is treated as rate
//     limiting, not as an expired link.

var (
	// upstreamSliceBytes is one bounded Range request (16 MiB, the same slice
	// size SakuraMedia's 115 playback lane uses).
	upstreamSliceBytes = int64(16 << 20)

	// Timing knobs (vars so tests can shrink them).
	upstreamTick       = 500 * time.Millisecond // watchdog tick / bucket width
	upstreamWindow     = 3 * time.Second        // sliding window evaluated each tick
	upstreamMinConnAge = 1500 * time.Millisecond
	upstreamMinSpan    = 2500 * time.Millisecond
	upstreamHealthyFor = 10 * time.Second
	upstreamBackoffMin = 2 * time.Second
	upstreamBackoffMax = 30 * time.Second
)

const (
	// upstreamReadShare is the share of the window that must be spent waiting
	// on the upstream read before it counts as starvation.
	upstreamReadShare    = 0.5
	upstreamMaxBadRots   = 2 // consecutive rotations before forcing a link refresh
	upstreamMaxStallRots = 3 // consecutive rotations with zero bytes delivered → give up (503)
	upstreamOpenAttempts = 4

	// upstreamMinNeedBps is the fallback delivery floor when a file has no
	// probed bitrate.
	upstreamMinNeedBps = 1.5 * (1 << 20)

	// upstreamRateLimitMarker is what 115's CDN puts in a 403 body when the
	// account/connection is rate limited (same marker SakuraMedia keys on).
	upstreamRateLimitMarker = "115 pmt"
)

// upstreamNeedBps is the delivery rate below which playback starves: the file
// bitrate in bytes/s, or a conservative floor when the bitrate is unknown.
func upstreamNeedBps(f model.MediaFile) float64 {
	if f.Bitrate.Valid && f.Bitrate.Int64 > 0 {
		return float64(f.Bitrate.Int64) / 8
	}
	return upstreamMinNeedBps
}

// parseRelayRange interprets a single HTTP Range header against the file size
// and returns the inclusive byte window to serve. ok=false means the header is
// not a single satisfiable range and the caller answers 416.
func parseRelayRange(header string, size int64) (start, end int64, ok bool) {
	h := strings.TrimSpace(header)
	if h == "" {
		return 0, size - 1, true
	}
	if !strings.HasPrefix(h, "bytes=") {
		return 0, 0, false
	}
	spec := strings.TrimSpace(strings.TrimPrefix(h, "bytes="))
	if spec == "" || strings.Contains(spec, ",") {
		return 0, 0, false
	}
	startStr, endStr, found := strings.Cut(spec, "-")
	if !found {
		return 0, 0, false
	}
	startStr, endStr = strings.TrimSpace(startStr), strings.TrimSpace(endStr)
	if startStr == "" && endStr == "" {
		return 0, 0, false
	}
	if startStr == "" {
		// Suffix range: the last N bytes.
		n, err := strconv.ParseInt(endStr, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false
		}
		if n > size {
			n = size
		}
		return size - n, size - 1, true
	}
	s, err := strconv.ParseInt(startStr, 10, 64)
	if err != nil || s < 0 || s >= size {
		return 0, 0, false
	}
	e := size - 1
	if endStr != "" {
		ev, err := strconv.ParseInt(endStr, 10, 64)
		if err != nil || ev < s {
			return 0, 0, false
		}
		if ev < e {
			e = ev
		}
	}
	return s, e, true
}

// upstreamHTTPError is a non-2xx answer from the 115 CDN.
type upstreamHTTPError struct {
	status      int
	rateLimited bool
}

func (e *upstreamHTTPError) Error() string {
	if e.rateLimited {
		return fmt.Sprintf("115 rate limited (HTTP %d)", e.status)
	}
	return fmt.Sprintf("115 upstream HTTP %d", e.status)
}

// open115Slice opens one bounded upstream Range request on a fresh connection.
// A 401/403 invalidates the cached direct URL and re-resolves once; a 403
// whose body carries the 115 rate-limit marker is reported as rate limited.
func (s *server) open115Slice(ctx context.Context, pli directURLer, pickcode string, d *c115.DirectURL, start, end int64) (*http.Response, context.CancelFunc, *c115.DirectURL, error) {
	for attempt := 0; ; attempt++ {
		reqCtx, cancel := context.WithCancel(ctx)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, d.URL, nil)
		if err != nil {
			cancel()
			return nil, nil, d, err
		}
		req.Header.Set("User-Agent", d.UserAgent)
		req.Header.Set("Accept-Encoding", "identity")
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
		req.Close = true // brand-new connection: never reuse a pooled one
		resp, err := relayHTTPClient.Do(req)
		if err != nil {
			cancel()
			return nil, nil, d, err
		}
		switch resp.StatusCode {
		case http.StatusPartialContent:
			cr := resp.Header.Get("Content-Range")
			if !strings.HasPrefix(cr, fmt.Sprintf("bytes %d-", start)) {
				resp.Body.Close()
				cancel()
				return nil, nil, d, fmt.Errorf("unexpected content-range %q for range start %d", cr, start)
			}
			return resp, cancel, d, nil
		case http.StatusUnauthorized, http.StatusForbidden:
			snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
			resp.Body.Close()
			cancel()
			if resp.StatusCode == http.StatusForbidden &&
				strings.Contains(strings.ToLower(string(snippet)), upstreamRateLimitMarker) {
				return nil, nil, d, &upstreamHTTPError{status: resp.StatusCode, rateLimited: true}
			}
			if attempt == 0 {
				pli.InvalidateDirect(pickcode)
				d2, derr := pli.DirectURL(ctx, pickcode)
				if derr != nil {
					return nil, nil, d, derr
				}
				d = d2
				continue
			}
			return nil, nil, d, &upstreamHTTPError{status: resp.StatusCode}
		default:
			resp.Body.Close()
			cancel()
			return nil, nil, d, &upstreamHTTPError{status: resp.StatusCode}
		}
	}
}

// relayLiveStats is the latest upstream health snapshot of a running 115
// relay, surfaced by /api/files/{id}/stream-stats.
type relayLiveStats struct {
	At              time.Time
	UpstreamBps     float64
	ReadWaitMs      int64
	ClientBlockedMs int64
	NeedBps         float64
	Rotations       int
	// Backoff ladder state, so stream-stats shows whether the stream is
	// escalating or has recovered.
	GapMs        int64
	BadRotations int
}

func (s *server) publishRelayLive(fileID int64, live relayLiveStats) {
	s.relayLiveMu.Lock()
	if s.relayLive == nil {
		s.relayLive = map[int64]relayLiveStats{}
	}
	s.relayLive[fileID] = live
	if len(s.relayLive) > 64 {
		for id, v := range s.relayLive {
			if id != fileID && time.Since(v.At) > 30*time.Second {
				delete(s.relayLive, id)
			}
		}
	}
	s.relayLiveMu.Unlock()
}

func (s *server) relayLiveOf(fileID int64) (relayLiveStats, bool) {
	s.relayLiveMu.Lock()
	defer s.relayLiveMu.Unlock()
	v, ok := s.relayLive[fileID]
	if !ok || time.Since(v.At) > 5*time.Second {
		return relayLiveStats{}, false
	}
	return v, true
}

// windowBucket accumulates one tick's worth of read/write accounting.
type windowBucket struct {
	bytes     int64
	readWait  time.Duration
	writeWait time.Duration
}

// byteWindow holds the last upstreamWindow of read/write accounting for one
// connection. Time blocked in an upstream body Read counts as readWait —
// including a Read that has not returned yet (a stalled upstream would
// otherwise never accumulate wait and never trip the watchdog); time
// blocked in w.Write (the client not consuming yet) counts as writeWait
// and never triggers a rotation.
type byteWindow struct {
	mu        sync.Mutex
	buckets   []windowBucket
	cur       int
	connStart time.Time
	// readStart is non-zero while a body Read is in flight.
	readStart time.Time
}

func newByteWindow() *byteWindow {
	n := int(upstreamWindow / upstreamTick)
	if n < 1 {
		n = 1
	}
	return &byteWindow{buckets: make([]windowBucket, n)}
}

// resetConn starts a new window for a fresh upstream connection: buckets
// cleared, connection clock restarted. Called after a rotation or a failed
// open — anything where the previous connection's samples no longer say
// anything about the upstream. A normal slice boundary must NOT go through
// this (see rollover): the same upstream keeps flowing and the healthy
// stretch has to survive it.
func (b *byteWindow) resetConn(now time.Time) {
	b.mu.Lock()
	for i := range b.buckets {
		b.buckets[i] = windowBucket{}
	}
	b.cur = 0
	b.connStart = now
	b.readStart = time.Time{}
	b.mu.Unlock()
}

// rollover is the normal slice boundary: the next range request goes to the
// same upstream at the same pace. Buckets and the connection clock carry
// over so the watchdog keeps judging (and a healthy stretch keeps running)
// across slices. Only the in-flight Read marker is stale — the old body is
// closed — so that alone is cleared.
func (b *byteWindow) rollover() {
	b.mu.Lock()
	b.readStart = time.Time{}
	b.mu.Unlock()
}

// beginRead marks the start of an in-flight body Read so the watchdog can
// count the time blocked inside it even when it never returns.
func (b *byteWindow) beginRead() {
	b.mu.Lock()
	b.readStart = time.Now()
	b.mu.Unlock()
}

// endRead settles an in-flight Read: its bytes and its wait land in the
// current bucket and the in-flight marker clears.
func (b *byteWindow) endRead(n int, wait time.Duration) {
	b.mu.Lock()
	b.readStart = time.Time{}
	b.buckets[b.cur].bytes += int64(n)
	b.buckets[b.cur].readWait += wait
	b.mu.Unlock()
}

func (b *byteWindow) addWrite(wait time.Duration) {
	b.mu.Lock()
	b.buckets[b.cur].writeWait += wait
	b.mu.Unlock()
}

func (b *byteWindow) advance() {
	b.mu.Lock()
	b.cur = (b.cur + 1) % len(b.buckets)
	b.buckets[b.cur] = windowBucket{}
	b.mu.Unlock()
}

// snapshot sums the ring and returns the window totals plus the span actually
// covered (capped at the ring size, or time since the connection started).
// Time spent inside a Read that is still blocked is added to readWait.
func (b *byteWindow) snapshot(now time.Time) (bytes int64, readWait, writeWait time.Duration, connStart time.Time, span time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	connStart = b.connStart
	for i := range b.buckets {
		buckets := b.buckets[(b.cur-i+len(b.buckets))%len(b.buckets)]
		bytes += buckets.bytes
		readWait += buckets.readWait
		writeWait += buckets.writeWait
	}
	if !b.readStart.IsZero() && now.After(b.readStart) {
		readWait += now.Sub(b.readStart)
	}
	span = now.Sub(connStart)
	if full := upstreamWindow; span > full {
		span = full
	}
	if span < 0 {
		span = 0
	}
	return
}

// relayStream drives one /stream response from 115 across bounded slices.
type relayStream struct {
	s        *server
	pli      directURLer
	pickcode string
	f        model.MediaFile
	ctx      context.Context
	w        http.ResponseWriter
	flusher  http.Flusher
	need     float64

	pos int64
	end int64

	win *byteWindow

	mu        sync.Mutex
	cancel    context.CancelFunc
	tripped   bool
	lastTrip  time.Time
	gap       time.Duration
	badRot    int
	rotations int
	// healthySince is when the current healthy stretch of the STREAM began
	// (zero while unhealthy). Backoff resets after it reaches
	// upstreamHealthyFor. Counted per stream, not per connection: a 16 MiB
	// slice at any sane rate lives well under the threshold, so a
	// per-connection clock would never get there and the ladder could only
	// ever climb.
	healthySince time.Time
	// lastRotPos / stallRot count rotations that delivered nothing since
	// the previous one (upstream opens, body dies at once): after
	// upstreamMaxStallRots the stream gives up instead of reconnecting
	// forever at backoff pace.
	lastRotPos int64
	stallRot   int
}

func newRelayStream(ctx context.Context, s *server, w http.ResponseWriter, flusher http.Flusher, pli directURLer, pickcode string, f model.MediaFile, start, end int64) *relayStream {
	return &relayStream{
		s: s, pli: pli, pickcode: pickcode, f: f, ctx: ctx, w: w, flusher: flusher,
		need: upstreamNeedBps(f), pos: start, end: end, win: newByteWindow(),
	}
}

func sleepContext(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func (st *relayStream) setCancel(c context.CancelFunc) {
	st.mu.Lock()
	st.cancel = c
	st.mu.Unlock()
}

func (st *relayStream) takeTripped() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	t := st.tripped
	st.tripped = false
	return t
}

// waitBackoff sleeps until the backoff gap after the last rotation has
// elapsed. False if the stream was cancelled while waiting.
func (st *relayStream) waitBackoff() bool {
	st.mu.Lock()
	wait := time.Duration(0)
	if !st.lastTrip.IsZero() && st.gap > 0 {
		if until := st.lastTrip.Add(st.gap).Sub(time.Now()); until > 0 {
			wait = until
		}
	}
	st.mu.Unlock()
	if wait <= 0 {
		return st.ctx.Err() == nil
	}
	return sleepContext(st.ctx, wait)
}

func (st *relayStream) startWatchdog() (stop func()) {
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		tk := time.NewTicker(upstreamTick)
		defer tk.Stop()
		for {
			select {
			case <-stopCh:
				return
			case now := <-tk.C:
				st.watchTick(now)
			}
		}
	}()
	return func() {
		close(stopCh)
		<-doneCh
	}
}

func (st *relayStream) watchTick(now time.Time) {
	st.win.advance()
	bytes, readWait, writeWait, connStart, span := st.win.snapshot(now)
	rate := 0.0
	if span > 0 {
		rate = float64(bytes) / span.Seconds()
	}

	st.mu.Lock()
	rotations, gap, badRot := st.rotations, st.gap, st.badRot
	st.s.publishRelayLive(st.f.ID, relayLiveStats{
		At:              now,
		UpstreamBps:     rate,
		ReadWaitMs:      readWait.Milliseconds(),
		ClientBlockedMs: writeWait.Milliseconds(),
		NeedBps:         st.need,
		Rotations:       rotations,
		GapMs:           gap.Milliseconds(),
		BadRotations:    badRot,
	})
	age := now.Sub(connStart)
	// A healthy window extends the stream's healthy stretch; a window that
	// is long enough to judge and still falls short resets it. The first
	// ticks of a fresh slice (window / connection age below the minimums)
	// are neither: they must not break a healthy stretch that is running
	// across the slice boundary.
	judgeable := age >= upstreamMinConnAge && span >= upstreamMinSpan
	healthy := judgeable && readWait*2 <= span && rate >= st.need*0.8
	if healthy {
		if st.healthySince.IsZero() {
			st.healthySince = now
		}
		if now.Sub(st.healthySince) >= upstreamHealthyFor {
			st.gap = 0
			st.badRot = 0
		}
	} else if judgeable {
		st.healthySince = time.Time{}
	}
	if age < upstreamMinConnAge || span < upstreamMinSpan ||
		float64(readWait) < upstreamReadShare*float64(span) || rate >= st.need {
		st.mu.Unlock()
		return
	}
	if st.tripped || (st.gap > 0 && now.Sub(st.lastTrip) < st.gap) {
		st.mu.Unlock()
		return
	}
	st.tripped = true
	cancel := st.cancel
	st.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// nextUpstreamGap is the backoff ladder between consecutive rotations:
// 2s → 4s → 8s → 16s → 30s (capped).
func nextUpstreamGap(prev time.Duration) time.Duration {
	if prev <= 0 {
		return upstreamBackoffMin
	}
	next := prev * 2
	if next > upstreamBackoffMax {
		next = upstreamBackoffMax
	}
	return next
}

// rotate records a rotation and (after upstreamMaxBadRots consecutive ones)
// invalidates and re-resolves the direct URL.
func (st *relayStream) rotate(reason string, d **c115.DirectURL) bool {
	st.mu.Lock()
	st.rotations++
	st.badRot++
	st.lastTrip = time.Now()
	st.gap = nextUpstreamGap(st.gap)
	// Any rotation interrupts the healthy stretch: a read-error rotation
	// does not pass through an unhealthy watchdog window (slow trips do),
	// so without this the first healthy window on the new slice would see
	// the old healthySince and clear the ladder at once.
	st.healthySince = time.Time{}
	// A rotation that delivered no bytes since the previous one is a
	// stall (206 opens, body dies at once). Give up after a few: the
	// backoff gap only paces the reconnects, it does not end them.
	if st.pos == st.lastRotPos {
		st.stallRot++
	} else {
		st.stallRot = 0
	}
	st.lastRotPos = st.pos
	stalled := st.stallRot >= upstreamMaxStallRots
	// Re-resolve after consecutive bad rotations, or whenever the link we
	// are about to reuse is older than the cache TTL (plan §3.5): a stale
	// link would only 401/403 on the next open.
	refresh := st.badRot >= upstreamMaxBadRots || c115.LinkStale(*d)
	if refresh {
		st.badRot = 0
	}
	rotations := st.rotations
	st.mu.Unlock()

	if live, ok := st.s.relayLiveOf(st.f.ID); ok {
		live.Rotations = rotations
		live.At = time.Now()
		st.s.publishRelayLive(st.f.ID, live)
	}

	slog.Info("relay: rotate upstream", "file", st.f.ID, "pos", st.pos, "reason", reason,
		"rotations", rotations, "need_bps", st.need, "refresh_link", refresh, "stalled", stalled)
	if stalled {
		return false
	}
	if refresh {
		st.pli.InvalidateDirect(st.pickcode)
		d2, err := st.pli.DirectURL(st.ctx, st.pickcode)
		if err != nil {
			slog.Warn("relay: direct url refresh failed", "file", st.f.ID, "err", err)
		} else {
			*d = d2
		}
	}
	return true
}

// openSlice opens the next upstream slice at st.pos, retrying with backoff.
func (st *relayStream) openSlice(d *c115.DirectURL, sliceEnd int64) (*http.Response, context.CancelFunc, *c115.DirectURL, error) {
	var lastErr error
	for attempt := 0; attempt < upstreamOpenAttempts; attempt++ {
		if st.ctx.Err() != nil {
			return nil, nil, d, st.ctx.Err()
		}
		resp, cancel, d2, err := st.s.open115Slice(st.ctx, st.pli, st.pickcode, d, st.pos, sliceEnd)
		if d2 != nil {
			d = d2
		}
		if err == nil {
			return resp, cancel, d, nil
		}
		lastErr = err
		var ue *upstreamHTTPError
		if errors.As(err, &ue) && ue.rateLimited {
			slog.Warn("relay: upstream rate limited", "file", st.f.ID, "pos", st.pos)
		}
		// Deterministic refusals (416 from a stale size, 404 from a gone
		// file, 401/403 on a dead link) will not change on retry: fail
		// fast so open115Slice's refresh path or the 503 kicks in now
		// instead of after ~14 s of ladder.
		if errors.As(err, &ue) && !ue.rateLimited && ue.status >= 400 && ue.status < 500 && ue.status != 408 {
			slog.Warn("relay: upstream refused slice", "file", st.f.ID, "pos", st.pos, "status", ue.status)
			return nil, nil, d, err
		}
		if attempt == upstreamOpenAttempts-1 {
			break
		}
		st.mu.Lock()
		st.gap = nextUpstreamGap(st.gap)
		wait := st.gap
		st.mu.Unlock()
		if !sleepContext(st.ctx, wait) {
			return nil, nil, d, st.ctx.Err()
		}
	}
	return nil, nil, d, lastErr
}

// run streams the requested byte window to the client until the window is
// complete, the client goes away, or the upstream cannot be reopened.
func (st *relayStream) run(firstResp *http.Response, firstCancel context.CancelFunc, d *c115.DirectURL) {
	buf := make([]byte, 64<<10)
	resp, cancel := firstResp, firstCancel
	st.setCancel(cancel)
	st.win.resetConn(time.Now())
	// Set when the current slice ended in a rotation, so the next open
	// starts a fresh window instead of rolling over (see below).
	rotated := false

	stopWatch := st.startWatchdog()
	defer stopWatch()

	closeSlice := func() {
		if resp != nil {
			resp.Body.Close()
			resp = nil
		}
		if cancel != nil {
			cancel()
			cancel = nil
		}
		st.setCancel(nil)
	}
	defer closeSlice()

	for st.pos <= st.end {
		if resp == nil {
			// Every reopen honours the backoff gap, not only the watchdog's
			// trip: a read-error rotation (206 opens, body dies at once)
			// would otherwise reconnect at RTT rate and hammer 115.
			if !st.waitBackoff() {
				return
			}
			sliceEnd := min(st.end, st.pos+upstreamSliceBytes-1)
			var err error
			resp, cancel, d, err = st.openSlice(d, sliceEnd)
			if err != nil {
				if st.ctx.Err() == nil {
					slog.Warn("relay: upstream reopen failed", "file", st.f.ID, "pos", st.pos, "err", err)
				}
				return
			}
			st.setCancel(cancel)
			// A rotation already started a fresh window in rotate(); a
			// normal slice boundary keeps rolling so the healthy stretch
			// survives it (fast links finish a slice in well under the
			// watchdog's minimum connection age).
			if rotated {
				st.win.resetConn(time.Now())
				rotated = false
			} else {
				st.win.rollover()
			}
		}
		sliceEnd := min(st.end, st.pos+upstreamSliceBytes-1)
		for st.pos <= sliceEnd {
			st.win.beginRead()
			t0 := time.Now()
			n, rerr := resp.Body.Read(buf)
			readDt := time.Since(t0)
			st.win.endRead(n, readDt)
			if n > 0 {
				// Time spent in Write AND Flush is client backpressure:
				// net/http drains its buffer (and can block on the socket) in
				// Flush, so both belong to the write side of the accounting.
				tw := time.Now()
				_, werr := st.w.Write(buf[:n])
				if werr == nil && st.flusher != nil {
					st.flusher.Flush()
				}
				st.win.addWrite(time.Since(tw))
				if werr != nil {
					return
				}
				st.pos += int64(n)
				st.s.noteRelayBytes(st.f.ID, n)
			}
			if st.takeTripped() {
				closeSlice()
				if !st.rotate("slow", &d) {
					return
				}
				rotated = true
				break
			}
			if rerr != nil {
				if st.ctx.Err() != nil {
					return
				}
				// Once this slice's full byte window has been delivered, a
				// trailing error/EOF is just the connection ending.
				sliceDone := st.pos > sliceEnd
				closeSlice()
				if sliceDone {
					break
				}
				if !st.rotate("err", &d) {
					return
				}
				rotated = true
				break
			}
		}
	}
}
