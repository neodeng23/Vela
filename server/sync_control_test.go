package main

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func writeSyncImage(t *testing.T, dataDir, rel, content string) {
	t.Helper()
	full := filepath.Join(dataDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func syncEntryFor(rel, content string) syncImageEntry {
	return syncImageEntry{Path: rel, Size: int64(len(content)), SHA1: sha1HexBytes([]byte(content))}
}

// TestPlanSyncImagesColdStartVerifiesLocalOriginals: without a previous
// manifest the pull must check the local originals already in images/ and only
// fetch the ones that are missing or whose bytes differ (even at same size).
func TestPlanSyncImagesColdStartVerifiesLocalOriginals(t *testing.T) {
	s, _ := newTestServer(t)
	s.dataDir = t.TempDir()
	writeSyncImage(t, s.dataDir, "images/work_10/match.jpg", "match-1")
	writeSyncImage(t, s.dataDir, "images/work_10/corrupt.jpg", "corrupt") // same size as the primary's, wrong bytes
	man := syncManifest{Images: []syncImageEntry{
		syncEntryFor("images/work_10/match.jpg", "match-1"),
		syncEntryFor("images/work_10/corrupt.jpg", "CORRUPT"),
		syncEntryFor("images/work_10/missing.jpg", "missing"),
	}}
	ctl := newSyncRunControl(nil)
	want, err := s.planSyncImages(context.Background(), man, ctl)
	if err != nil {
		t.Fatalf("planSyncImages: %v", err)
	}
	if len(want) != 2 {
		t.Fatalf("want = %v, only the corrupt and missing originals may be fetched", want)
	}
	if _, ok := want["images/work_10/corrupt.jpg"]; !ok {
		t.Fatalf("same-size corrupt original must be refetched: %v", want)
	}
	if _, ok := want["images/work_10/missing.jpg"]; !ok {
		t.Fatalf("missing original must be fetched: %v", want)
	}
	if _, ok := want["images/work_10/match.jpg"]; ok {
		t.Fatalf("matching local original must not be fetched: %v", want)
	}
	p := s.getSyncProgress()
	if p.Phase != "checking_images" || p.ImagesDone != 3 || p.ImagesTotal != 3 {
		t.Fatalf("progress after cold check = %+v", p)
	}
}

// TestPlanSyncImagesPauseAndCancel: the cold-start verification is a pause
// checkpoint and stops promptly on cancel.
func TestPlanSyncImagesPauseAndCancel(t *testing.T) {
	s, _ := newTestServer(t)
	s.dataDir = t.TempDir()
	man := syncManifest{Images: []syncImageEntry{
		syncEntryFor("images/work_10/a.jpg", "a"),
		syncEntryFor("images/work_10/b.jpg", "b"),
		syncEntryFor("images/work_10/c.jpg", "c"),
	}}
	ctl := newSyncRunControl(nil)
	if !ctl.pause() {
		t.Fatal("pause on a fresh control must succeed")
	}
	type planResult struct {
		want map[string]syncImageEntry
		err  error
	}
	done := make(chan planResult, 1)
	go func() {
		want, err := s.planSyncImages(context.Background(), man, ctl)
		done <- planResult{want, err}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		p := s.getSyncProgress()
		if p.Phase == "checking_images" && p.ImagesTotal == 3 {
			if p.ImagesDone != 0 {
				t.Fatalf("paused check must not advance: %+v", p)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("checking_images progress never appeared: %+v", s.getSyncProgress())
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case res := <-done:
		t.Fatalf("plan must stay parked while paused, returned %+v", res)
	case <-time.After(100 * time.Millisecond):
	}
	ctl.resume()
	select {
	case res := <-done:
		if res.err != nil {
			t.Fatalf("plan after resume: %v", res.err)
		}
		if len(res.want) != 3 {
			t.Fatalf("want after resume = %v, all three missing originals must be fetched", res.want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("plan did not resume")
	}
	if p := s.getSyncProgress(); p.Phase != "checking_images" || p.ImagesDone != 3 || p.ImagesTotal != 3 {
		t.Fatalf("progress after resumed check = %+v", p)
	}

	canceled := newSyncRunControl(nil)
	canceled.cancelRun()
	if _, err := s.planSyncImages(context.Background(), man, canceled); !errors.Is(err, errSyncCanceled) {
		t.Fatalf("canceled check err = %v, want errSyncCanceled", err)
	}
}

// TestSyncColdStartFetchesOnlyMissingOrChangedOriginals runs a full sync where
// the destination already holds the original images from before incremental
// pulls existed (no sync-manifest.json). Only missing/corrupt originals may be
// downloaded; matching local files must stay untouched.
func TestSyncColdStartFetchesOnlyMissingOrChangedOriginals(t *testing.T) {
	src, srcDB := newTestServer(t)
	src.dataDir = t.TempDir()
	if _, err := srcDB.Exec(`INSERT INTO library (id, name, kind, source, root_cid, created_at) VALUES (1, 'J', 'jav', '115', 'cid-root', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO work (id, kind, title, created_at, updated_at) VALUES (10, 'jav', 'w', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO media_file (library_id, work_id, size_bytes, relative_path, file_name, valid, created_at) VALUES (1, 10, 100, 'a/x.mp4', 'x.mp4', 1, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	remote := map[string]string{
		"images/work_10/match1.jpg":  "match-one",
		"images/work_10/match2.jpg":  "match-two",
		"images/work_10/corrupt.jpg": "CORRUPT", // same size as local "corrupt"
		"images/work_10/missing.jpg": "missing",
	}
	for rel, content := range remote {
		writeSyncImage(t, src.dataDir, rel, content)
		if _, err := srcDB.Exec(`INSERT INTO image (kind, work_id, path, created_at) VALUES ('still', 10, ?, '2026-01-01T00:00:00Z')`, rel); err != nil {
			t.Fatal(err)
		}
	}
	srcHTTP := httptest.NewServer(src.routes())
	defer srcHTTP.Close()

	dst, _ := newTestServer(t)
	dst.dataDir = t.TempDir()
	// Pre-existing originals from an earlier build: two exact matches, one
	// same-size corruption; missing.jpg is genuinely absent.
	writeSyncImage(t, dst.dataDir, "images/work_10/match1.jpg", "match-one")
	writeSyncImage(t, dst.dataDir, "images/work_10/match2.jpg", "match-two")
	writeSyncImage(t, dst.dataDir, "images/work_10/corrupt.jpg", "corrupt")
	old := time.Now().Add(-2 * time.Hour)
	for _, name := range []string{"match1.jpg", "match2.jpg"} {
		full := filepath.Join(dst.dataDir, "images", "work_10", name)
		if err := os.Chtimes(full, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(dst.prevSyncManifestPath()); !os.IsNotExist(err) {
		t.Fatalf("test precondition: no previous manifest, got %v", err)
	}

	rec := doRequest(dst.routes(), http.MethodPut, "/api/sync/config", `{"base_url":"`+srcHTTP.URL+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("config = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(dst.routes(), http.MethodPost, "/api/sync/run", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("run = %d %s", rec.Code, rec.Body.String())
	}
	out := decodeMap(t, rec)
	if out["ok"] != true || out["restart_required"] != true || out["images_fetched"] != float64(2) {
		t.Fatalf("cold-start run must fetch only the corrupt and missing originals: %s", rec.Body.String())
	}
	for name, want := range map[string]string{
		"match1.jpg": "match-one", "match2.jpg": "match-two",
		"corrupt.jpg": "CORRUPT", "missing.jpg": "missing",
	} {
		full := filepath.Join(dst.dataDir, "images", "work_10", name)
		b, err := os.ReadFile(full)
		if err != nil || string(b) != want {
			t.Fatalf("image %s after pull = %q, %v", name, b, err)
		}
		st, err := os.Stat(full)
		if err != nil {
			t.Fatal(err)
		}
		if name == "match1.jpg" || name == "match2.jpg" {
			if !st.ModTime().Equal(old) {
				t.Fatalf("matching local original %s was rewritten (mtime %v, want %v)", name, st.ModTime(), old)
			}
		}
	}
	if prev := dst.readPrevSyncManifest(); len(prev.Images) != 4 {
		t.Fatalf("prev manifest images = %d, want 4", len(prev.Images))
	}
	if st, err := os.Stat(filepath.Join(dst.dataDir, "tmp", syncIncomingName)); err != nil || st.Size() == 0 {
		t.Fatalf("incoming archive missing after cold-start pull: %v %v", st, err)
	}
	if _, err := os.Stat(filepath.Join(dst.dataDir, "tmp", syncPullWorkName)); !os.IsNotExist(err) {
		t.Fatalf("work archive must be renamed away: %v", err)
	}
}

// syncTestGate blocks /api/sync/images until released or the client cancels.
type syncTestGate struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func newSyncTestGate() *syncTestGate {
	return &syncTestGate{started: make(chan struct{}, 4), release: make(chan struct{})}
}

func (g *syncTestGate) open() {
	g.once.Do(func() { close(g.release) })
}

func (g *syncTestGate) handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/sync/images" {
			next.ServeHTTP(w, r)
			return
		}
		select {
		case g.started <- struct{}{}:
		default:
		}
		select {
		case <-g.release:
		case <-r.Context().Done():
			return
		}
		next.ServeHTTP(w, r)
	})
}

// newSyncControlPrimary starts a primary backend holding n originals, with a
// gate in front of /api/sync/images.
func newSyncControlPrimary(t *testing.T, n int) (*httptest.Server, *syncTestGate) {
	t.Helper()
	src, srcDB := newTestServer(t)
	src.dataDir = t.TempDir()
	if _, err := srcDB.Exec(`INSERT INTO library (id, name, kind, source, root_cid, created_at) VALUES (1, 'J', 'jav', '115', 'cid-root', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO work (id, kind, title, created_at, updated_at) VALUES (10, 'jav', 'w', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO media_file (library_id, work_id, size_bytes, relative_path, file_name, valid, created_at) VALUES (1, 10, 100, 'a/x.mp4', 'x.mp4', 1, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= n; i++ {
		rel := fmt.Sprintf("images/work_10/still%d.jpg", i)
		writeSyncImage(t, src.dataDir, rel, fmt.Sprintf("still-%d", i))
		if _, err := srcDB.Exec(`INSERT INTO image (kind, work_id, path, created_at) VALUES ('still', 10, ?, '2026-01-01T00:00:00Z')`, rel); err != nil {
			t.Fatal(err)
		}
	}
	gate := newSyncTestGate()
	srv := httptest.NewServer(gate.handler(src.routes()))
	t.Cleanup(srv.Close)
	t.Cleanup(gate.open) // runs before srv.Close; unblocks a handler whose client already went away
	return srv, gate
}

func startSyncRun(h http.Handler) <-chan *httptest.ResponseRecorder {
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- doRequest(h, http.MethodPost, "/api/sync/run", `{}`) }()
	return done
}

func waitSyncGateStarted(t *testing.T, gate *syncTestGate) {
	t.Helper()
	select {
	case <-gate.started:
	case <-time.After(5 * time.Second):
		t.Fatal("primary never received the image request")
	}
}

// TestSyncPauseResume: pausing holds the same run and its HTTP request open;
// resuming continues it to a normal successful finish.
func TestSyncPauseResume(t *testing.T) {
	srcHTTP, gate := newSyncControlPrimary(t, 3)
	dst, _ := newTestServer(t)
	dst.dataDir = t.TempDir()
	rec := doRequest(dst.routes(), http.MethodPut, "/api/sync/config", `{"base_url":"`+srcHTTP.URL+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("config = %d %s", rec.Code, rec.Body.String())
	}

	runDone := startSyncRun(dst.routes())
	waitSyncGateStarted(t, gate)
	rec = doRequest(dst.routes(), http.MethodPost, "/api/sync/pause", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("pause = %d %s", rec.Code, rec.Body.String())
	}
	if out := decodeMap(t, rec); out["ok"] != true || out["paused"] != true {
		t.Fatalf("pause body: %s", rec.Body.String())
	}
	rec = doRequest(dst.routes(), http.MethodGet, "/api/sync/status", "")
	st := decodeMap(t, rec)
	if st["running"] != true || st["paused"] != true {
		t.Fatalf("status while paused: %s", rec.Body.String())
	}
	if st["phase"] != "downloading_images" || st["images_total"] != float64(3) {
		t.Fatalf("status phase while paused: %s", rec.Body.String())
	}
	// Release the primary: the puller must stay parked before reading images.
	gate.open()
	select {
	case r := <-runDone:
		t.Fatalf("paused run finished early: %d %s", r.Code, r.Body.String())
	case <-time.After(150 * time.Millisecond):
	}
	rec = doRequest(dst.routes(), http.MethodGet, "/api/sync/status", "")
	st = decodeMap(t, rec)
	if st["running"] != true || st["paused"] != true || st["images_done"] != float64(0) {
		t.Fatalf("status after primary released while paused: %s", rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dst.dataDir, "images", "work_10", "still1.jpg")); !os.IsNotExist(err) {
		t.Fatalf("no image may land while paused: %v", err)
	}

	rec = doRequest(dst.routes(), http.MethodPost, "/api/sync/resume", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("resume = %d %s", rec.Code, rec.Body.String())
	}
	if out := decodeMap(t, rec); out["ok"] != true || out["paused"] != false {
		t.Fatalf("resume body: %s", rec.Body.String())
	}
	var run *httptest.ResponseRecorder
	select {
	case run = <-runDone:
	case <-time.After(5 * time.Second):
		t.Fatal("resumed run did not finish")
	}
	if run.Code != http.StatusOK {
		t.Fatalf("run = %d %s", run.Code, run.Body.String())
	}
	if out := decodeMap(t, run); out["ok"] != true || out["restart_required"] != true || out["images_fetched"] != float64(3) {
		t.Fatalf("run body after resume: %s", run.Body.String())
	}
	rec = doRequest(dst.routes(), http.MethodGet, "/api/sync/status", "")
	st = decodeMap(t, rec)
	if st["running"] != false || st["paused"] != false || st["last_result"] != "ok" || st["last_images"] != float64(3) {
		t.Fatalf("status after resume: %s", rec.Body.String())
	}
	for i := 1; i <= 3; i++ {
		b, err := os.ReadFile(filepath.Join(dst.dataDir, "images", "work_10", fmt.Sprintf("still%d.jpg", i)))
		if err != nil || string(b) != fmt.Sprintf("still-%d", i) {
			t.Fatalf("image %d after resume = %q, %v", i, b, err)
		}
	}
	if st, err := os.Stat(filepath.Join(dst.dataDir, "tmp", syncIncomingName)); err != nil || st.Size() == 0 {
		t.Fatalf("incoming archive missing after resume: %v %v", st, err)
	}
	if _, err := os.Stat(filepath.Join(dst.dataDir, "tmp", syncPullWorkName)); !os.IsNotExist(err) {
		t.Fatalf("work archive must be renamed away: %v", err)
	}
}

// TestSyncCancel: canceling is not a failure — it leaves sync.json, the
// pending snapshot and the previous manifest untouched, and removes partial
// artifacts. Covered both while running and while paused.
func TestSyncCancel(t *testing.T) {
	for _, paused := range []bool{false, true} {
		name := "running"
		if paused {
			name = "paused"
		}
		t.Run(name, func(t *testing.T) {
			srcHTTP, gate := newSyncControlPrimary(t, 3)
			dst, _ := newTestServer(t)
			dst.dataDir = t.TempDir()
			prev := syncState{BaseURL: srcHTTP.URL, LastSyncAt: "2026-12-28T00:00:00Z", LastResult: "ok", LastBytes: 123}
			if err := dst.writeSyncState(prev); err != nil {
				t.Fatal(err)
			}
			runDone := startSyncRun(dst.routes())
			waitSyncGateStarted(t, gate)
			if paused {
				rec := doRequest(dst.routes(), http.MethodPost, "/api/sync/pause", `{}`)
				if rec.Code != http.StatusOK {
					t.Fatalf("pause = %d %s", rec.Code, rec.Body.String())
				}
			}
			rec := doRequest(dst.routes(), http.MethodPost, "/api/sync/cancel", `{}`)
			if rec.Code != http.StatusOK {
				t.Fatalf("cancel = %d %s", rec.Code, rec.Body.String())
			}
			if out := decodeMap(t, rec); out["ok"] != true || out["canceled"] != true {
				t.Fatalf("cancel body: %s", rec.Body.String())
			}
			var run *httptest.ResponseRecorder
			select {
			case run = <-runDone:
			case <-time.After(5 * time.Second):
				t.Fatal("canceled run did not finish")
			}
			if run.Code != http.StatusOK {
				t.Fatalf("canceled run status = %d %s", run.Code, run.Body.String())
			}
			out := decodeMap(t, run)
			if out["ok"] != false || out["canceled"] != true {
				t.Fatalf("canceled run body: %s", run.Body.String())
			}
			if _, has := out["restart_required"]; has {
				t.Fatalf("canceled run must not ask for a restart: %s", run.Body.String())
			}
			if after := dst.readSyncState(); after != prev {
				t.Fatalf("canceled run must not touch sync.json: %+v", after)
			}
			rec = doRequest(dst.routes(), http.MethodGet, "/api/sync/status", "")
			st := decodeMap(t, rec)
			if st["running"] != false || st["paused"] != false || st["last_result"] != "ok" || st["last_error"] != "" {
				t.Fatalf("status after cancel: %s", rec.Body.String())
			}
			for _, fname := range []string{syncIncomingName, syncPullWorkName, syncPullWorkName + ".part"} {
				if _, err := os.Stat(filepath.Join(dst.dataDir, "tmp", fname)); !os.IsNotExist(err) {
					t.Fatalf("canceled run left tmp/%s behind: %v", fname, err)
				}
			}
			if _, err := os.Stat(dst.prevSyncManifestPath()); !os.IsNotExist(err) {
				t.Fatalf("canceled run must not write a prev manifest: %v", err)
			}
			if _, err := os.Stat(filepath.Join(dst.dataDir, "images")); !os.IsNotExist(err) {
				t.Fatalf("no image may land when canceled before the batch starts: %v", err)
			}
		})
	}
}

// TestSyncCancelMidImageStream: canceling while a tar entry is half-read stops
// the transfer, drops the .part file and leaves nothing applicable behind.
func TestSyncCancelMidImageStream(t *testing.T) {
	src, srcDB := newTestServer(t)
	src.dataDir = t.TempDir()
	if _, err := srcDB.Exec(`INSERT INTO library (id, name, kind, source, root_cid, created_at) VALUES (1, 'J', 'jav', '115', 'cid-root', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO work (id, kind, title, created_at, updated_at) VALUES (10, 'jav', 'w', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := srcDB.Exec(`INSERT INTO media_file (library_id, work_id, size_bytes, relative_path, file_name, valid, created_at) VALUES (1, 10, 100, 'a/x.mp4', 'x.mp4', 1, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	writeSyncImage(t, src.dataDir, "images/work_10/still1.jpg", "still-1")
	if _, err := srcDB.Exec(`INSERT INTO image (kind, work_id, path, created_at) VALUES ('still', 10, 'images/work_10/still1.jpg', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	// Primary streams a tar header promising 1 MiB, sends 4 KiB, then stalls
	// until the client goes away.
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/sync/images" {
			src.routes().ServeHTTP(w, r)
			return
		}
		flusher, _ := w.(http.Flusher)
		w.Header().Set("Content-Type", "application/x-tar")
		tw := tar.NewWriter(w)
		if err := tw.WriteHeader(&tar.Header{Name: "images/work_10/still1.jpg", Mode: 0o644, Size: 1 << 20}); err != nil {
			return
		}
		if flusher != nil {
			flusher.Flush()
		}
		_, _ = w.Write(make([]byte, 4096))
		if flusher != nil {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer slow.Close()

	dst, _ := newTestServer(t)
	dst.dataDir = t.TempDir()
	rec := doRequest(dst.routes(), http.MethodPut, "/api/sync/config", `{"base_url":"`+slow.URL+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("config = %d %s", rec.Code, rec.Body.String())
	}
	runDone := startSyncRun(dst.routes())
	part := filepath.Join(dst.dataDir, "images", "work_10", "still1.jpg.part")
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(part); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("client never started writing the image .part file")
		}
		time.Sleep(5 * time.Millisecond)
	}
	rec = doRequest(dst.routes(), http.MethodPost, "/api/sync/cancel", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel = %d %s", rec.Code, rec.Body.String())
	}
	if out := decodeMap(t, rec); out["canceled"] != true {
		t.Fatalf("cancel body: %s", rec.Body.String())
	}
	var run *httptest.ResponseRecorder
	select {
	case run = <-runDone:
	case <-time.After(5 * time.Second):
		t.Fatal("canceled run did not finish")
	}
	if run.Code != http.StatusOK {
		t.Fatalf("canceled run status = %d %s", run.Code, run.Body.String())
	}
	if out := decodeMap(t, run); out["ok"] != false || out["canceled"] != true {
		t.Fatalf("canceled run body: %s", run.Body.String())
	}
	if _, err := os.Stat(part); !os.IsNotExist(err) {
		t.Fatalf(".part must be removed on cancel: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst.dataDir, "images", "work_10", "still1.jpg")); !os.IsNotExist(err) {
		t.Fatalf("half-received image must not land: %v", err)
	}
	for _, fname := range []string{syncIncomingName, syncPullWorkName, syncPullWorkName + ".part"} {
		if _, err := os.Stat(filepath.Join(dst.dataDir, "tmp", fname)); !os.IsNotExist(err) {
			t.Fatalf("canceled run left tmp/%s behind: %v", fname, err)
		}
	}
	if _, err := os.Stat(dst.prevSyncManifestPath()); !os.IsNotExist(err) {
		t.Fatalf("canceled run must not write a prev manifest: %v", err)
	}
	if st := dst.readSyncState(); st.LastResult != "" || st.LastError != "" {
		t.Fatalf("canceled run must not record a result: %+v", st)
	}
}

// TestSyncControlIdle: pause is a conflict when nothing runs; resume and
// cancel are idempotent.
func TestSyncControlIdle(t *testing.T) {
	s, _ := newTestServer(t)
	s.dataDir = t.TempDir()
	rec := doRequest(s.routes(), http.MethodPost, "/api/sync/pause", `{}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("pause idle = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(s.routes(), http.MethodPost, "/api/sync/resume", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("resume idle = %d %s", rec.Code, rec.Body.String())
	}
	if out := decodeMap(t, rec); out["ok"] != true || out["paused"] != false {
		t.Fatalf("resume idle body: %s", rec.Body.String())
	}
	rec = doRequest(s.routes(), http.MethodPost, "/api/sync/cancel", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel idle = %d %s", rec.Code, rec.Body.String())
	}
	if out := decodeMap(t, rec); out["ok"] != true || out["canceled"] != false {
		t.Fatalf("cancel idle body: %s", rec.Body.String())
	}
	rec = doRequest(s.routes(), http.MethodGet, "/api/sync/status", "")
	st := decodeMap(t, rec)
	if st["running"] != false || st["paused"] != false {
		t.Fatalf("idle status: %s", rec.Body.String())
	}
}

// TestPlanSyncImagesNonColdSkipsVerifiedLocalFiles: after a canceled run has
// landed some of the new/changed images on disk (without updating prev manifest),
// the next run must not re-download those already verified originals.
func TestPlanSyncImagesNonColdSkipsVerifiedLocalFiles(t *testing.T) {
	s, _ := newTestServer(t)
	s.dataDir = t.TempDir()
	prevEntries := []syncImageEntry{syncEntryFor("images/work_10/kept.jpg", "kept")}
	if err := s.writePrevSyncManifest(syncManifest{Images: prevEntries}); err != nil {
		t.Fatal(err)
	}
	writeSyncImage(t, s.dataDir, "images/work_10/kept.jpg", "kept")
	// Landed during a previous run that was canceled before writing prev manifest:
	writeSyncImage(t, s.dataDir, "images/work_10/landed.jpg", "landed-bytes")
	man := syncManifest{Images: []syncImageEntry{
		syncEntryFor("images/work_10/kept.jpg", "kept"),
		syncEntryFor("images/work_10/landed.jpg", "landed-bytes"),
		syncEntryFor("images/work_10/missing.jpg", "missing-bytes"),
	}}
	ctl := newSyncRunControl(nil)
	want, err := s.planSyncImages(context.Background(), man, ctl)
	if err != nil {
		t.Fatal(err)
	}
	if len(want) != 1 {
		t.Fatalf("want = %v, only the still-missing original may be downloaded", want)
	}
	if _, ok := want["images/work_10/missing.jpg"]; !ok {
		t.Fatalf("missing original must be downloaded: %v", want)
	}
}

// TestSyncCancelSupersedesOldTarAndCleansParts: a canceled run leaves no
// applicable tar (an older sync-incoming.tar from a superseded run is removed
// at run start and never replaced), leaves sync.json untouched, and cleans
// tmp/sync-pull.tar* plus stale images/*.part and .failed leftovers.
func TestSyncCancelSupersedesOldTarAndCleansParts(t *testing.T) {
	srcHTTP, gate := newSyncControlPrimary(t, 3)
	dst, _ := newTestServer(t)
	dst.dataDir = t.TempDir()

	prevState := syncState{BaseURL: srcHTTP.URL, LastSyncAt: "2026-12-28T00:00:00Z", LastResult: "ok", LastBytes: 99}
	if err := dst.writeSyncState(prevState); err != nil {
		t.Fatal(err)
	}
	tmpDir := filepath.Join(dst.dataDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	finalPath := filepath.Join(tmpDir, syncIncomingName)
	if err := os.WriteFile(finalPath, []byte("superseded-pending-snapshot"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(finalPath+".failed", []byte("stale-failed"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeSyncImage(t, dst.dataDir, "images/work_10/orphan.jpg.part", "partial-bytes")

	if rec := doRequest(dst.routes(), http.MethodPut, "/api/sync/config", `{"base_url":"`+srcHTTP.URL+`"}`); rec.Code != http.StatusOK {
		t.Fatalf("config = %d %s", rec.Code, rec.Body.String())
	}
	runDone := startSyncRun(dst.routes())
	waitSyncGateStarted(t, gate)
	// Gate is still closed, so the run is blocked before the batch can land:
	// cancel must win deterministically and commit nothing.
	recCancel := doRequest(dst.routes(), http.MethodPost, "/api/sync/cancel", `{}`)
	if out := decodeMap(t, recCancel); recCancel.Code != http.StatusOK || out["canceled"] != true {
		t.Fatalf("cancel = %d %s", recCancel.Code, recCancel.Body.String())
	}
	select {
	case run := <-runDone:
		if run.Code != http.StatusOK {
			t.Fatalf("run status = %d %s", run.Code, run.Body.String())
		}
		out := decodeMap(t, run)
		if out["canceled"] != true {
			t.Fatalf("expected canceled run, got %s", run.Body.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("canceled run did not return in 5s")
	}
	if _, err := os.Stat(finalPath); !os.IsNotExist(err) {
		t.Fatalf("canceled run must not leave an applicable sync-incoming.tar: %v", err)
	}
	if after := dst.readSyncState(); after.LastSyncAt != prevState.LastSyncAt || after.LastResult != "ok" {
		t.Fatalf("sync.json bookmark changed on canceled run: %+v", after)
	}
	for _, gone := range []string{syncPullWorkName, syncPullWorkName + ".part"} {
		if _, err := os.Stat(filepath.Join(tmpDir, gone)); !os.IsNotExist(err) {
			t.Fatalf("tmp/%s must be cleaned: %v", gone, err)
		}
	}
	if _, err := os.Stat(finalPath + ".failed"); !os.IsNotExist(err) {
		t.Fatalf("stale .failed file must be removed at run start: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst.dataDir, "images", "work_10", "orphan.jpg.part")); !os.IsNotExist(err) {
		t.Fatalf("stale images/*.part orphan must be removed: %v", err)
	}
}

// TestSyncControlCommittingRejectsCancelAndPause: once a run enters committing,
// cancelRun/pause must refuse so /api/sync/cancel never claims canceled:true.
func TestSyncControlCommittingRejectsCancelAndPause(t *testing.T) {
	s, _ := newTestServer(t)
	ctl := newSyncRunControl(nil)
	ctl.mu.Lock()
	ctl.committing = true
	ctl.mu.Unlock()
	if ctl.cancelRun() {
		t.Fatal("cancelRun must refuse once committing")
	}
	if ctl.isCanceled() {
		t.Fatal("committing control must not be marked canceled")
	}
	if ctl.pause() {
		t.Fatal("pause must refuse once committing")
	}
	s.setSyncControl(ctl)
	defer s.setSyncControl(nil)
	rec := doRequest(s.routes(), http.MethodPost, "/api/sync/cancel", `{}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel status = %d %s", rec.Code, rec.Body.String())
	}
	if out := decodeMap(t, rec); out["canceled"] != false {
		t.Fatalf("cancel while committing must return canceled:false: %s", rec.Body.String())
	}
	rec = doRequest(s.routes(), http.MethodPost, "/api/sync/pause", `{}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("pause while committing must return 409, got %d", rec.Code)
	}
}
