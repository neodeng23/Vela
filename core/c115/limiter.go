package c115

import (
	"context"
	"math"
	"sync"
	"time"
)

// Limiter is a shared token bucket for 115 API requests plus a global
// risk-control backoff. One instance is meant to be shared by every Client
// for the same account (115 risk control is account-wide).
type Limiter struct {
	mu        sync.Mutex
	interval  time.Duration // time to refill one token
	capacity  float64
	tokens    float64
	last      time.Time
	blockedTo time.Time
}

// NewLimiter builds a token bucket that refills one token per interval and
// allows up to capacity burst tokens.
func NewLimiter(interval time.Duration, capacity float64) *Limiter {
	if capacity < 1 {
		capacity = 1
	}
	return &Limiter{interval: interval, capacity: capacity, tokens: capacity}
}

// defaultLimiter is the process-wide limiter for the single 115 account:
// at most one request per 250ms, burst of 2.
var defaultLimiter = NewLimiter(250*time.Millisecond, 2)

// Wait blocks until a request token is available. While a risk-control
// backoff is active it returns a KindRisk error immediately.
func (l *Limiter) Wait(ctx context.Context) error {
	for {
		l.mu.Lock()
		now := time.Now()
		if now.Before(l.blockedTo) {
			wait := time.Until(l.blockedTo)
			l.mu.Unlock()
			return &Error{Kind: KindRisk, Msg: "115 risk-control backoff in effect", RetryAfter: wait}
		}
		if l.last.IsZero() {
			l.last = now
		}
		elapsed := now.Sub(l.last).Seconds()
		l.tokens = math.Min(l.capacity, l.tokens+elapsed/l.interval.Seconds())
		l.last = now
		if l.tokens >= 1 {
			l.tokens--
			l.mu.Unlock()
			return nil
		}
		need := time.Duration((1 - l.tokens) * float64(l.interval))
		if need <= 0 {
			need = time.Millisecond
		}
		l.mu.Unlock()

		t := time.NewTimer(need)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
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
