package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestScanLocalProbeAbortsBeforeWalk covers the TCC/dead-mount case: os.Stat
// answers but a real open on the root blocks forever. The scan must fail
// within the probe bound, must not walk, and must leave the library
// scannable again (no rows written).
func TestScanLocalProbeAbortsBeforeWalk(t *testing.T) {
	ctx := context.Background()
	q := newQueries(t)
	root := t.TempDir()
	copyVideo(t, filepath.Join(root, "ABC-123.mp4"))
	lib := makeLocalLibrary(t, q, "probe", "jav", root)

	probeStarted := make(chan struct{}, 1)
	sc := &Scanner{
		Q: q,
		openDir: func(string) (*os.File, error) {
			select {
			case probeStarted <- struct{}{}:
			default:
			}
			block := make(chan struct{})
			<-block // never returns: stands in for an open stuck in the kernel
			return nil, errors.New("unreachable")
		},
		LocalProbeTimeout: 150 * time.Millisecond,
	}
	start := time.Now()
	st, err := sc.Scan(ctx, lib, nil)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatalf("Scan succeeded with a hung open: %+v", st)
	}
	if !errors.Is(err, errLocalProbeTimeout) {
		t.Fatalf("Scan err = %v, want errLocalProbeTimeout", err)
	}
	if !strings.Contains(err.Error(), "Network Volumes") {
		t.Fatalf("error should name both likely causes and the fix; got %q", err.Error())
	}
	if elapsed > 2*time.Second {
		t.Fatalf("probe took %v, want bound ~150ms", elapsed)
	}
	select {
	case <-probeStarted:
	default:
		t.Fatalf("probe never ran")
	}
	// Enumeration failed → nothing written (existing "no write on listing
	// failure" semantics). The library can be scanned again immediately.
	files, err := q.ListMediaFilesByLibrary(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 0 {
		t.Fatalf("rows written despite probe failure: %d", len(files))
	}

	// With a healthy open the same library scans fine.
	sc2 := &Scanner{Q: q, SkipProbe: true}
	if _, err := sc2.Scan(ctx, lib, nil); err != nil {
		t.Fatalf("rescan after probe failure: %v", err)
	}
	files, _ = q.ListMediaFilesByLibrary(ctx, lib.ID)
	if len(files) != 1 {
		t.Fatalf("rescan found %d files, want 1", len(files))
	}
}

// TestScanLocalProbeEmptyDir: an empty root is readable; Readdirnames(1)
// returns io.EOF which must not be mistaken for a failure.
func TestScanLocalProbeEmptyDir(t *testing.T) {
	ctx := context.Background()
	q := newQueries(t)
	root := t.TempDir()
	lib := makeLocalLibrary(t, q, "empty", "jav", root)
	sc := &Scanner{Q: q}
	st, err := sc.Scan(ctx, lib, nil)
	if err != nil {
		t.Fatalf("Scan on empty root: %v", err)
	}
	if st.Seen != 0 {
		t.Fatalf("Seen = %d, want 0", st.Seen)
	}
}

// TestScanLocalProbeOpenError: an ordinary open error (permissions) is
// reported as-is, not as a timeout.
func TestScanLocalProbeOpenError(t *testing.T) {
	ctx := context.Background()
	q := newQueries(t)
	root := t.TempDir()
	lib := makeLocalLibrary(t, q, "perm", "jav", root)
	boom := errors.New("permission denied")
	sc := &Scanner{Q: q, openDir: func(string) (*os.File, error) { return nil, boom }}
	_, err := sc.Scan(ctx, lib, nil)
	if !errors.Is(err, boom) {
		t.Fatalf("Scan err = %v, want %v", err, boom)
	}
	if errors.Is(err, errLocalProbeTimeout) {
		t.Fatalf("open error misreported as timeout: %v", err)
	}
}
