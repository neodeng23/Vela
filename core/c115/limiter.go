package c115

import (
	"context"
	"math/rand"
	"sync"
	"time"
)

// Limiter paces 115 API requests and holds the account-wide risk-control
// backoff. One instance is shared by every Client for the same account.
//
// Pacing mirrors the production client (SakuraMedia): a random 1–3s gap
// between API requests plus a 10–30s pause after every 30 requests. A 250ms
// token bucket (~4 req/s) tripped HTTP 405 within ~250 requests during the
// FC2 scan on 2026-12-24, so the slower cadence is deliberate.
type Limiter struct {
	mu             sync.Mutex
	rnd            *rand.Rand
	nextAt         time.Time // earliest time the next request may be sent
	count          int       // requests scheduled in the current batch
	batchSize      int
	minGap, maxGap time.Duration
	batchPauseMin  time.Duration
	batchPauseMax  time.Duration
	blockedTo      time.Time
}

// NewLimiter builds a pacer with a random gap in [minGap,maxGap] after each
// scheduled request and, when batchSize > 0, an extra pause in
// [batchPauseMin,batchPauseMax] after every batchSize requests.
func NewLimiter(minGap, maxGap time.Duration, batchSize int, batchPauseMin, batchPauseMax time.Duration) *Limiter {
	if maxGap < minGap {
		maxGap = minGap
	}
	if batchPauseMax < batchPauseMin {
		batchPauseMax = batchPauseMin
	}
	return &Limiter{
		rnd:           rand.New(rand.NewSource(time.Now().UnixNano())),
		minGap:        minGap,
		maxGap:        maxGap,
		batchSize:     batchSize,
		batchPauseMin: batchPauseMin,
		batchPauseMax: batchPauseMax,
	}
}

// defaultLimiter is the process-wide pacer for the single 115 account.
var defaultLimiter = NewLimiter(time.Second, 3*time.Second, 30, 10*time.Second, 30*time.Second)

func (l *Limiter) randIn(a, b time.Duration) time.Duration {
	if b <= a {
		return a
	}
	return a + time.Duration(l.rnd.Int63n(int64(b-a)+1))
}

// Wait blocks until this request's slot. The first request goes immediately;
// each waiter claims the next slot under the lock so concurrent callers are
// serialised. While a risk-control backoff is active it fails fast with a
// KindRisk error carrying RetryAfter.
func (l *Limiter) Wait(ctx context.Context) error {
	l.mu.Lock()
	now := time.Now()
	if now.Before(l.blockedTo) {
		wait := time.Until(l.blockedTo)
		l.mu.Unlock()
		return &Error{Kind: KindRisk, Msg: "115 risk-control backoff in effect", RetryAfter: wait}
	}
	at := now
	if l.nextAt.After(at) {
		at = l.nextAt
	}
	if l.batchSize > 0 && l.count >= l.batchSize {
		at = at.Add(l.randIn(l.batchPauseMin, l.batchPauseMax))
		l.count = 0
	}
	l.count++
	l.nextAt = at.Add(l.randIn(l.minGap, l.maxGap))
	l.mu.Unlock()

	if wait := time.Until(at); wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
	return nil
}

// Block pauses every request for d (used when 115 signals risk control).
func (l *Limiter) Block(d time.Duration) {
	l.mu.Lock()
	if until := time.Now().Add(d); until.After(l.blockedTo) {
		l.blockedTo = until
	}
	l.mu.Unlock()
}

// BlockedFor reports the remaining global backoff, or 0 if not blocked.
func (l *Limiter) BlockedFor() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if d := time.Until(l.blockedTo); d > 0 {
		return d
	}
	return 0
}
