package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"sync"
	"time"

	"github.com/neodeng23/Vela/core/c115"
)

// directURLsClient is the batched direct-URL resolver of the 115 client
// (the play client without the scan pacer: it exists to sidestep scan batch
// pauses, which also means its downurl calls are otherwise UNPACED).
type directURLsClient interface {
	DirectURLs(ctx context.Context, pickcodes []string) (map[string]c115.DirectURL, error)
	CachedDirectURL(pickcode string) (c115.DirectURL, bool)
	InvalidateDirect(pickcode string)
}

// directURLBatcher coalesces 115 direct-URL lookups into batched
// /app/chrome/downurl calls and paces them.
//
// Why: every thumbnail of a 115-hosted image goes relay115 →
// DirectURL(pickcode), and the play client fires one downurl request per
// pickcode with no pacing. Opening a folder of images (100+ jpgs) burst ~17
// downurl calls in ~2s → 115 answered HTTP 405 risk control → every 115
// request came back 503 for minutes (jpg thumbnails all broken on web,
// Windows and Android — they share this endpoint).
//
// Batcher: pending pickcodes are resolved in chunks of up to 20 (the same
// batch size the scan path uses: 115 accepts comma-joined pickcodes in one
// chrome downurl call), with a random 1–3s gap between calls — the cadence
// the 115 pacer uses for every other API call. A short debounce lets
// concurrent thumbnail requests join the same batch. A folder listing also
// prefetches its image pickcodes (see prefetch), so the 4-slot thumbnail
// gate does not serialize the resolution into batches of 4.
type directURLBatcher struct {
	cli directURLsClient

	mu        sync.Mutex
	queue     []string
	queued    map[string]bool
	waiters   map[string][]chan directURLResult
	running   bool
	blockedTo time.Time

	debounce time.Duration
	gapMin   time.Duration
	gapMax   time.Duration
	maxBatch int
	maxQueue int

	rnd *rand.Rand
}

type directURLResult struct {
	d   *c115.DirectURL
	err error
}

func newDirectURLBatcher(cli directURLsClient) *directURLBatcher {
	return &directURLBatcher{
		cli:      cli,
		queued:   map[string]bool{},
		waiters:  map[string][]chan directURLResult{},
		debounce: 40 * time.Millisecond,
		gapMin:   time.Second,
		gapMax:   3 * time.Second,
		maxBatch: 20,
		maxQueue: 2000,
		rnd:      rand.New(rand.NewSource(time.Now().UnixNano())),
	}
}

// DirectURL resolves one pickcode through the batch queue. Concurrent
// callers (and prefetched pickcodes) share the same downurl calls.
func (b *directURLBatcher) DirectURL(ctx context.Context, pickcode string) (*c115.DirectURL, error) {
	if pickcode == "" {
		return nil, errors.New("115 pickcode is required")
	}
	// Cache hits must not wait behind the paced batch queue: without this a
	// thumbnail whose link was already resolved (prefetch) would be enqueued
	// at the tail and stall for the whole remaining queue (the 20s thumbnail
	// timeout then kills ffmpeg).
	if d, ok := b.cli.CachedDirectURL(pickcode); ok {
		dd := d
		return &dd, nil
	}
	b.mu.Lock()
	if time.Now().Before(b.blockedTo) {
		wait := time.Until(b.blockedTo)
		b.mu.Unlock()
		return nil, &c115.Error{Kind: c115.KindRisk, Msg: "115 risk-control backoff in effect", RetryAfter: wait}
	}
	ch := make(chan directURLResult, 1)
	b.waiters[pickcode] = append(b.waiters[pickcode], ch)
	b.enqueueLocked(pickcode)
	if !b.running {
		b.running = true
		go b.run()
	}
	b.mu.Unlock()
	select {
	case r := <-ch:
		if r.err != nil {
			return nil, r.err
		}
		return r.d, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// InvalidateDirect drops a cached direct URL (relay calls this after a
// 401/403 on the CDN link).
func (b *directURLBatcher) InvalidateDirect(pickcode string) {
	b.cli.InvalidateDirect(pickcode)
}

// DirectURLs is the batched form used by callers that already know a set of
// pickcodes. It is NOT paced as one call: it is served by the same queue.
func (b *directURLBatcher) prefetch(pickcodes []string) {
	if len(pickcodes) == 0 || b.cli == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if time.Now().Before(b.blockedTo) {
		return
	}
	added := false
	for _, pc := range pickcodes {
		if pc == "" || b.queued[pc] {
			continue
		}
		if len(b.queue) >= b.maxQueue {
			break
		}
		b.queued[pc] = true
		b.queue = append(b.queue, pc)
		added = true
	}
	if added && !b.running {
		b.running = true
		go b.run()
	}
}

// prefetch115DirectURLs queues the image pickcodes of a just-listed 115 folder
// for batched direct-URL resolution, so the browser's thumbnail requests hit
// the cache instead of issuing a downurl call per image. Capped: huge folders
// resolve the rest on demand as the user scrolls.
func (s *server) prefetch115DirectURLs(pickcodes []string) {
	if len(pickcodes) == 0 {
		return
	}
	const maxPrefetch = 400
	if len(pickcodes) > maxPrefetch {
		pickcodes = pickcodes[:maxPrefetch]
	}
	s.mu.RLock()
	b := s.directBatch
	s.mu.RUnlock()
	if b != nil {
		b.prefetch(pickcodes)
	}
}

func (b *directURLBatcher) enqueueLocked(pickcode string) {
	if b.queued[pickcode] {
		return
	}
	b.queued[pickcode] = true
	b.queue = append(b.queue, pickcode)
}

func (b *directURLBatcher) gap() time.Duration {
	if b.gapMax <= b.gapMin {
		return b.gapMin
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.gapMin + time.Duration(b.rnd.Int63n(int64(b.gapMax-b.gapMin)+1))
}

func (b *directURLBatcher) run() {
	for {
		b.mu.Lock()
		if len(b.queue) == 0 {
			b.running = false
			b.mu.Unlock()
			return
		}
		blocked := time.Until(b.blockedTo)
		b.mu.Unlock()
		if blocked > 0 {
			time.Sleep(blocked)
			continue
		}
		// Let concurrent thumbnail requests join before slicing a batch.
		time.Sleep(b.debounce)
		b.mu.Lock()
		n := len(b.queue)
		if n > b.maxBatch {
			n = b.maxBatch
		}
		if n == 0 {
			b.mu.Unlock()
			continue
		}
		batch := append([]string(nil), b.queue[:n]...)
		b.queue = b.queue[n:]
		b.mu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		got, err := b.cli.DirectURLs(ctx, batch)
		cancel()

		b.mu.Lock()
		if err != nil {
			if e, ok := err.(*c115.Error); ok && e.RetryAfter > 0 {
				if until := time.Now().Add(e.RetryAfter); until.After(b.blockedTo) {
					b.blockedTo = until
				}
			}
		}
		waiterLists := make([][]chan directURLResult, len(batch))
		for i, pc := range batch {
			delete(b.queued, pc)
			waiterLists[i] = b.waiters[pc]
			delete(b.waiters, pc)
		}
		// A risk-control error poisons every queued pickcode: fail whatever is
		// still waiting instead of holding the queue for the whole backoff.
		var dropped [][]chan directURLResult
		if err != nil {
			dropped = make([][]chan directURLResult, len(b.queue))
			for i, pc := range b.queue {
				delete(b.queued, pc)
				dropped[i] = b.waiters[pc]
				delete(b.waiters, pc)
			}
			b.queue = nil
		}
		more := len(b.queue) > 0
		b.mu.Unlock()

		fail := func(chs []chan directURLResult, pc string) {
			res := directURLResult{err: fmt.Errorf("115 direct url payload has no url for pickcode %s", pc)}
			if err != nil {
				res.err = err
			}
			for _, ch := range chs {
				ch <- res
			}
		}
		for i, pc := range batch {
			d, ok := got[pc]
			if ok {
				dd := d
				for _, ch := range waiterLists[i] {
					ch <- directURLResult{d: &dd}
				}
				continue
			}
			fail(waiterLists[i], pc)
		}
		if err != nil {
			for _, chs := range dropped {
				for _, ch := range chs {
					ch <- directURLResult{err: err}
				}
			}
		}
		if more && err == nil {
			time.Sleep(b.gap())
		}
	}
}
