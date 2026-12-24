package scrape

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Slot enforces a minimum interval between consecutive uses of one named
// resource (one upstream host) across goroutines and processes.
//
// With a data dir it reserves future slots in a small file under
// <dataDir>/state/source-slots/<name>.slot guarded by flock, so the server
// and the CLI (and any other process pointed at the same data dir) queue on
// the same cadence. Without a data dir it paces in-process only.
type Slot struct {
	path     string
	interval time.Duration

	mu   sync.Mutex
	last time.Time // in-process fallback when path == ""
}

// NewSlot creates the slot called name with the given minimum interval.
func NewSlot(dataDir, name string, interval time.Duration) *Slot {
	s := &Slot{interval: interval}
	if dataDir != "" {
		s.path = filepath.Join(dataDir, "state", "source-slots", name+".slot")
	}
	return s
}

// Wait blocks until the slot is available (at least interval after the
// previous reservation) or ctx is done.
func (s *Slot) Wait(ctx context.Context) error {
	if s == nil || s.interval <= 0 {
		return nil
	}
	start, err := s.reserve()
	if err != nil {
		return err
	}
	wait := time.Until(start)
	if wait <= 0 {
		return nil
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// reserve claims the next free start time and returns it.
func (s *Slot) reserve() (time.Time, error) {
	now := time.Now()
	if s.path == "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		start := now
		if next := s.last.Add(s.interval); next.After(start) {
			start = next
		}
		s.last = start
		return start, nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return time.Time{}, err
	}
	f, err := os.OpenFile(s.path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return time.Time{}, err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return time.Time{}, err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)

	buf := make([]byte, 32)
	n, _ := f.ReadAt(buf, 0)
	var last time.Time
	if n > 0 {
		if ns, err := strconv.ParseInt(strings.TrimSpace(string(buf[:n])), 10, 64); err == nil && ns > 0 {
			last = time.Unix(0, ns)
		}
	}
	start := now
	if next := last.Add(s.interval); next.After(start) {
		start = next
	}
	b := []byte(strconv.FormatInt(start.UnixNano(), 10))
	if _, err := f.WriteAt(b, 0); err != nil {
		return time.Time{}, err
	}
	if err := f.Truncate(int64(len(b))); err != nil {
		return time.Time{}, err
	}
	return start, nil
}
