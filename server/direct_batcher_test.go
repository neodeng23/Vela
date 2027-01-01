package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/neodeng23/Vela/core/c115"
)

// fakeDirectURLs mimics a 115 client with a direct-URL cache: DirectURLs
// returns cached entries and only reports an "apiCall" for the missing ones.
type fakeDirectURLs struct {
	mu       sync.Mutex
	cache    map[string]c115.DirectURL
	apiCalls [][]string
	callAt   []time.Time
	fail     error
	delay    time.Duration
	invalid  []string
}

func newFakeDirectURLs() *fakeDirectURLs {
	return &fakeDirectURLs{cache: map[string]c115.DirectURL{}}
}

func (f *fakeDirectURLs) DirectURLs(ctx context.Context, pickcodes []string) (map[string]c115.DirectURL, error) {
	f.mu.Lock()
	out := map[string]c115.DirectURL{}
	var missing []string
	for _, pc := range pickcodes {
		if d, ok := f.cache[pc]; ok {
			out[pc] = d
		} else {
			missing = append(missing, pc)
		}
	}
	f.mu.Unlock()
	if len(missing) == 0 {
		return out, nil
	}
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return out, f.fail
	}
	f.apiCalls = append(f.apiCalls, append([]string(nil), missing...))
	f.callAt = append(f.callAt, time.Now())
	for _, pc := range missing {
		d := c115.DirectURL{Pickcode: pc, URL: "https://cdn.example/" + pc}
		f.cache[pc] = d
		out[pc] = d
	}
	return out, nil
}

func (f *fakeDirectURLs) CachedDirectURL(pickcode string) (c115.DirectURL, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	d, ok := f.cache[pickcode]
	return d, ok
}

func (f *fakeDirectURLs) InvalidateDirect(pickcode string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invalid = append(f.invalid, pickcode)
	delete(f.cache, pickcode)
}

func newTestBatcher(cli directURLsClient) *directURLBatcher {
	b := newDirectURLBatcher(cli)
	b.debounce = 5 * time.Millisecond
	b.gapMin = 10 * time.Millisecond
	b.gapMax = 10 * time.Millisecond
	return b
}

func TestDirectURLBatcherBatchesAndPaces(t *testing.T) {
	fake := newFakeDirectURLs()
	b := newTestBatcher(fake)
	pcs := make([]string, 45)
	for i := range pcs {
		pcs[i] = "pc" + string(rune('a'+i%26)) + string(rune('0'+i/26))
	}
	b.prefetch(pcs)
	deadline := time.Now().Add(3 * time.Second)
	for {
		fake.mu.Lock()
		n := len(fake.apiCalls)
		fake.mu.Unlock()
		if n >= 3 || time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	fake.mu.Lock()
	calls := append([][]string(nil), fake.apiCalls...)
	at := append([]time.Time(nil), fake.callAt...)
	fake.mu.Unlock()
	if len(calls) != 3 {
		t.Fatalf("downurl calls = %d (%v), want 3 for 45 pickcodes at 20 per call", len(calls), calls)
	}
	if len(calls[0]) != 20 || len(calls[1]) != 20 || len(calls[2]) != 5 {
		t.Fatalf("batch sizes = %d,%d,%d, want 20,20,5", len(calls[0]), len(calls[1]), len(calls[2]))
	}
	for i := 1; i < len(at); i++ {
		if gap := at[i].Sub(at[i-1]); gap < 8*time.Millisecond {
			t.Fatalf("calls %d→%d gap %v, want paced ≥ ~10ms", i-1, i, gap)
		}
	}
	// Already resolved by the prefetch → DirectURL hits the (fake) cache and
	// does not create another downurl call.
	fake.mu.Lock()
	before := len(fake.apiCalls)
	fake.mu.Unlock()
	d, err := b.DirectURL(context.Background(), pcs[0])
	if err != nil || d == nil || d.URL != "https://cdn.example/"+pcs[0] {
		t.Fatalf("cached DirectURL = %+v err=%v", d, err)
	}
	fake.mu.Lock()
	after := len(fake.apiCalls)
	fake.mu.Unlock()
	if after != before {
		t.Fatalf("cached lookup made a new downurl call (%d→%d)", before, after)
	}
}

func TestDirectURLBatcherConcurrentSingleLookupsShareBatch(t *testing.T) {
	fake := newFakeDirectURLs()
	b := newTestBatcher(fake)
	b.debounce = 60 * time.Millisecond // gather window
	const n = 25
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		pc := "pick" + string(rune('a'+i%26))
		go func() {
			defer wg.Done()
			if _, err := b.DirectURL(context.Background(), pc); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("DirectURL error: %v", err)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.apiCalls) != 2 {
		t.Fatalf("downurl calls = %d, want 2 (25 concurrent lookups → 20+5)", len(fake.apiCalls))
	}
	for i, c := range fake.apiCalls {
		if len(c) > 20 {
			t.Fatalf("call %d had %d pickcodes, want ≤20", i, len(c))
		}
	}
}

func TestDirectURLBatcherRiskErrorBlocksQueue(t *testing.T) {
	fake := newFakeDirectURLs()
	b := newTestBatcher(fake)
	fake.fail = &c115.Error{Kind: c115.KindRisk, Msg: "115 risk control (HTTP 405)", RetryAfter: 150 * time.Millisecond}
	if _, err := b.DirectURL(context.Background(), "x1"); err == nil || !c115.IsKind(err, c115.KindRisk) {
		t.Fatalf("first lookup err = %v, want risk error", err)
	}
	// While the backoff is in effect new lookups fail fast without hitting 115.
	fake.mu.Lock()
	fake.fail = nil
	before := len(fake.apiCalls)
	fake.mu.Unlock()
	if _, err := b.DirectURL(context.Background(), "x2"); err == nil || !c115.IsKind(err, c115.KindRisk) {
		t.Fatalf("blocked lookup err = %v, want risk error", err)
	}
	fake.mu.Lock()
	after := len(fake.apiCalls)
	fake.mu.Unlock()
	if after != before {
		t.Fatalf("blocked lookup reached 115 (%d→%d api calls)", before, after)
	}
	time.Sleep(200 * time.Millisecond)
	if d, err := b.DirectURL(context.Background(), "x3"); err != nil || d.URL == "" {
		t.Fatalf("post-backoff lookup = %+v err=%v", d, err)
	}
}

func TestDirectURLBatcherInvalidateDelegates(t *testing.T) {
	fake := newFakeDirectURLs()
	b := newTestBatcher(fake)
	if _, err := b.DirectURL(context.Background(), "z1"); err != nil {
		t.Fatal(err)
	}
	b.InvalidateDirect("z1")
	fake.mu.Lock()
	invalid := append([]string(nil), fake.invalid...)
	fake.mu.Unlock()
	if len(invalid) != 1 || invalid[0] != "z1" {
		t.Fatalf("invalidated = %v, want [z1]", invalid)
	}
}

func TestDirectURLBatcherCacheHitSkipsQueue(t *testing.T) {
	fake := newFakeDirectURLs()
	fake.cache["cached"] = c115.DirectURL{Pickcode: "cached", URL: "https://cdn.example/cached"}
	b := newTestBatcher(fake)
	fake.delay = 40 * time.Millisecond
	// Fill the queue with a big prefetch (the backlog a folder listing creates).
	pcs := make([]string, 60)
	for i := range pcs {
		pcs[i] = "q" + string(rune('a'+i%26)) + string(rune('0'+i/26))
	}
	b.prefetch(pcs)
	start := time.Now()
	d, err := b.DirectURL(context.Background(), "cached")
	if err != nil || d == nil || d.URL != "https://cdn.example/cached" {
		t.Fatalf("cached lookup = %+v err=%v", d, err)
	}
	if elapsed := time.Since(start); elapsed > 25*time.Millisecond {
		t.Fatalf("cached lookup took %v, want immediate (must not join the paced queue)", elapsed)
	}
}
