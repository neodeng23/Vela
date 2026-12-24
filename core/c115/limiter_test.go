package c115

import (
	"context"
	"testing"
	"time"
)

func TestLimiterGapAndBatchPause(t *testing.T) {
	ctx := context.Background()
	l := NewLimiter(30*time.Millisecond, 30*time.Millisecond, 2, 60*time.Millisecond, 60*time.Millisecond)
	start := time.Now()
	if err := l.Wait(ctx); err != nil {
		t.Fatalf("first: %v", err)
	}
	if d := time.Since(start); d > 15*time.Millisecond {
		t.Fatalf("first request should go immediately, waited %v", d)
	}
	start = time.Now()
	if err := l.Wait(ctx); err != nil {
		t.Fatalf("second: %v", err)
	}
	if d := time.Since(start); d < 25*time.Millisecond {
		t.Fatalf("second request waited only %v", d)
	}
	// Third request starts a new batch: gap + batch pause.
	start = time.Now()
	if err := l.Wait(ctx); err != nil {
		t.Fatalf("third: %v", err)
	}
	if d := time.Since(start); d < 80*time.Millisecond {
		t.Fatalf("batch boundary waited only %v", d)
	}
}

func TestLimiterBlockFailsFastThenRecovers(t *testing.T) {
	l := NewLimiter(time.Millisecond, time.Millisecond, 0, 0, 0)
	l.Block(60 * time.Millisecond)
	start := time.Now()
	err := l.Wait(context.Background())
	if !IsKind(err, KindRisk) {
		t.Fatalf("want risk error, got %v", err)
	}
	if time.Since(start) > 20*time.Millisecond {
		t.Fatalf("blocked Wait did not fail fast: %v", time.Since(start))
	}
	var e *Error
	if !asRisk(err, &e) || e.RetryAfter <= 0 {
		t.Fatalf("risk error missing RetryAfter: %+v", err)
	}
	if l.BlockedFor() <= 0 {
		t.Fatal("BlockedFor should be positive")
	}
	time.Sleep(80 * time.Millisecond)
	if err := l.Wait(context.Background()); err != nil {
		t.Fatalf("after backoff: %v", err)
	}
}

func asRisk(err error, out **Error) bool {
	if e, ok := err.(*Error); ok && e.Kind == KindRisk {
		*out = e
		return true
	}
	return false
}

func TestLimiterContextCancel(t *testing.T) {
	l := NewLimiter(time.Second, time.Second, 0, 0, 0)
	if err := l.Wait(context.Background()); err != nil {
		t.Fatalf("first: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := l.Wait(ctx)
	if err == nil {
		t.Fatal("expected context error")
	}
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Fatalf("Wait ignored context: %v", d)
	}
}
