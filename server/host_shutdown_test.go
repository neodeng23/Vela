package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeng23/Vela/core/model"
)

func TestListenAddr(t *testing.T) {
	cases := []struct {
		name string
		host string
		port int
		want string
	}{
		{name: "empty default", host: "", port: 7788, want: ":7788"},
		{name: "ipv4 loopback", host: "127.0.0.1", port: 7788, want: "127.0.0.1:7788"},
		{name: "ipv6 loopback", host: "::1", port: 7789, want: "[::1]:7789"},
		{name: "ipv6 bracketed", host: "[::1]", port: 7788, want: "[::1]:7788"},
		{name: "trim spaces", host: " 127.0.0.1 ", port: 7788, want: "127.0.0.1:7788"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := listenAddr(tc.host, tc.port); got != tc.want {
				t.Fatalf("listenAddr(%q, %d) = %q, want %q", tc.host, tc.port, got, tc.want)
			}
		})
	}
}

func TestHandleShutdown(t *testing.T) {
	newShutdownServer := func() (*server, chan struct{}) {
		s := newServer(nil, nil)
		ch := make(chan struct{}, 1)
		s.shutdown = func() { ch <- struct{}{} }
		return s, ch
	}

	doReq := func(handler http.Handler, method, target, remoteAddr string, headers map[string]string) (*httptest.ResponseRecorder, string) {
		req := httptest.NewRequest(method, target, nil)
		req.RemoteAddr = remoteAddr
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec, rec.Body.String()
	}

	assertNoShutdown := func(t *testing.T, ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
			t.Fatal("shutdown callback was called unexpectedly")
		case <-time.After(100 * time.Millisecond):
		}
	}

	assertShutdown := func(t *testing.T, ch <-chan struct{}) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatal("shutdown callback not called within 2s")
		}
	}

	t.Run("non-loopback rejected even with token", func(t *testing.T) {
		t.Setenv("VELA_SHUTDOWN_TOKEN", "secret-token")
		s, ch := newShutdownServer()
		rec, _ := doReq(s.routes(), http.MethodPost, "/api/shutdown", "192.168.1.102:54321", map[string]string{
			"X-Vela-Shutdown-Token": "secret-token",
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
		assertNoShutdown(t, ch)
	})

	t.Run("cross-site Origin rejected by guardWrites", func(t *testing.T) {
		t.Setenv("VELA_SHUTDOWN_TOKEN", "secret-token")
		s, ch := newShutdownServer()
		rec, _ := doReq(s.routes(), http.MethodPost, "http://127.0.0.1:7788/api/shutdown", "127.0.0.1:54321", map[string]string{
			"Origin":                "http://evil.example",
			"X-Vela-Shutdown-Token": "secret-token",
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
		assertNoShutdown(t, ch)
	})

	t.Run("cross-site Sec-Fetch-Site rejected by guardWrites", func(t *testing.T) {
		t.Setenv("VELA_SHUTDOWN_TOKEN", "secret-token")
		s, ch := newShutdownServer()
		rec, _ := doReq(s.routes(), http.MethodPost, "http://127.0.0.1:7788/api/shutdown", "127.0.0.1:54321", map[string]string{
			"Sec-Fetch-Site":        "cross-site",
			"X-Vela-Shutdown-Token": "secret-token",
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
		assertNoShutdown(t, ch)
	})

	t.Run("missing token rejected", func(t *testing.T) {
		t.Setenv("VELA_SHUTDOWN_TOKEN", "secret-token")
		s, ch := newShutdownServer()
		rec, _ := doReq(s.routes(), http.MethodPost, "/api/shutdown", "127.0.0.1:54321", nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
		assertNoShutdown(t, ch)
	})

	t.Run("wrong token rejected", func(t *testing.T) {
		t.Setenv("VELA_SHUTDOWN_TOKEN", "secret-token")
		s, ch := newShutdownServer()
		rec, _ := doReq(s.routes(), http.MethodPost, "/api/shutdown", "127.0.0.1:54321", map[string]string{
			"X-Vela-Shutdown-Token": "wrong-token",
		})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want 403", rec.Code)
		}
		assertNoShutdown(t, ch)
	})

	t.Run("ipv4 loopback with valid token", func(t *testing.T) {
		t.Setenv("VELA_SHUTDOWN_TOKEN", "secret-token")
		s, ch := newShutdownServer()
		rec, body := doReq(s.routes(), http.MethodPost, "/api/shutdown", "127.0.0.1:54321", map[string]string{
			"X-Vela-Shutdown-Token": "secret-token",
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if !strings.Contains(body, `"ok":true`) {
			t.Fatalf("body = %q, want to contain %q", body, `"ok":true`)
		}
		assertShutdown(t, ch)
	})

	t.Run("ipv6 loopback with valid token", func(t *testing.T) {
		t.Setenv("VELA_SHUTDOWN_TOKEN", "secret-token")
		s, ch := newShutdownServer()
		rec, body := doReq(s.routes(), http.MethodPost, "/api/shutdown", "[::1]:1234", map[string]string{
			"X-Vela-Shutdown-Token": "secret-token",
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if !strings.Contains(body, `"ok":true`) {
			t.Fatalf("body = %q, want to contain %q", body, `"ok":true`)
		}
		assertShutdown(t, ch)
	})

	t.Run("empty env token skips token check", func(t *testing.T) {
		t.Setenv("VELA_SHUTDOWN_TOKEN", "")
		s, ch := newShutdownServer()
		rec, body := doReq(s.routes(), http.MethodPost, "/api/shutdown", "127.0.0.1:54321", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if !strings.Contains(body, `"ok":true`) {
			t.Fatalf("body = %q, want to contain %q", body, `"ok":true`)
		}
		assertShutdown(t, ch)
	})

	t.Run("LAN healthz still accessible", func(t *testing.T) {
		t.Setenv("VELA_SHUTDOWN_TOKEN", "secret-token")
		s, _ := newTestServer(t)
		rec, _ := doReq(s.routes(), http.MethodGet, "/api/healthz", "192.168.1.102:54321", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	})
}

func TestRunServeGracefulShutdown(t *testing.T) {
	port := 0
	for attempt := 0; attempt < 20; attempt++ {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("net.Listen: %v", err)
		}
		p := l.Addr().(*net.TCPAddr).Port
		_ = l.Close()

		l2, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p+1)))
		if err != nil {
			continue
		}
		_ = l2.Close()
		port = p
		break
	}
	if port == 0 {
		t.Fatal("could not find a free port pair for HTTP and HTTPS")
	}

	t.Setenv("VELA_SHUTDOWN_TOKEN", "it-token")
	// runServe calls prepareRuntimeDirs, which overrides process TMPDIR/TMP/TEMP
	// via os.Setenv; register restoration before t.TempDir() cleanup removes dataDir.
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, os.Getenv(key))
	}
	dataDir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- runServe(ctx, port, dataDir, "", "127.0.0.1")
	}()

	client := &http.Client{
		Timeout:   2 * time.Second,
		Transport: &http.Transport{Proxy: nil},
	}
	baseURL := "http://127.0.0.1:" + strconv.Itoa(port)

	deadline := time.Now().Add(20 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		select {
		case err := <-errCh:
			t.Fatalf("runServe exited before becoming ready: %v", err)
		default:
		}
		resp, err := client.Get(baseURL + "/api/healthz")
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ready = true
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !ready {
		cancel()
		t.Fatal("server did not become ready on /api/healthz within 20s")
	}

	req, err := http.NewRequest(http.MethodPost, baseURL+"/api/shutdown", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("X-Vela-Shutdown-Token", "it-token")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST /api/shutdown: %v", err)
	}
	bodyBytes, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("read shutdown body: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/shutdown status = %d, want 200 (body: %s)", resp.StatusCode, string(bodyBytes))
	}
	if !strings.Contains(string(bodyBytes), `"ok":true`) {
		t.Fatalf("POST /api/shutdown body = %q, want to contain %q", string(bodyBytes), `"ok":true`)
	}

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("runServe returned error: %v", err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("runServe did not return nil within 8s after /api/shutdown")
	}
}

// TestRunServeShutdownCancelsPausedSync: when a sync pull is parked in pause,
// POST /api/shutdown must cancel it promptly, let runSync's cleanup defer run,
// and return runServe quickly (well under the 5s HTTP drain timeout).
func TestRunServeShutdownCancelsPausedSync(t *testing.T) {
	port := 0
	for attempt := 0; attempt < 20; attempt++ {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			continue
		}
		p := l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
		l2, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p+1)))
		if err != nil {
			continue
		}
		_ = l2.Close()
		port = p
		break
	}
	if port == 0 {
		t.Fatal("no free port pair for HTTP/HTTPS")
	}
	t.Setenv("VELA_SHUTDOWN_TOKEN", "pause-shutdown-token")
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, os.Getenv(key))
	}
	dataDir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- runServe(ctx, port, dataDir, "", "127.0.0.1")
	}()

	baseURL := "http://127.0.0.1:" + strconv.Itoa(port)
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}
	deadline := time.Now().Add(20 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		resp, err := client.Get(baseURL + "/api/healthz")
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ready = true
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !ready {
		t.Fatal("server did not become ready")
	}

	srcHTTP, gate := newSyncControlPrimary(t, 3)
	doLocal := func(method, path, body string, hdr map[string]string) (*http.Response, string) {
		req, err := http.NewRequest(method, baseURL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp, string(b)
	}
	if resp, body := doLocal(http.MethodPut, "/api/sync/config", `{"base_url":"`+srcHTTP.URL+`"}`, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("config = %d %s", resp.StatusCode, body)
	}

	runDone := make(chan string, 1)
	go func() {
		req, _ := http.NewRequest(http.MethodPost, baseURL+"/api/sync/run", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		resp, err := (&http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{Proxy: nil}}).Do(req)
		if err != nil {
			runDone <- "err: " + err.Error()
			return
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		runDone <- string(b)
	}()
	waitSyncGateStarted(t, gate)
	if resp, body := doLocal(http.MethodPost, "/api/sync/pause", `{}`, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("pause = %d %s", resp.StatusCode, body)
	}

	start := time.Now()
	resp, body := doLocal(http.MethodPost, "/api/shutdown", "", map[string]string{"X-Vela-Shutdown-Token": "pause-shutdown-token"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("shutdown = %d %s", resp.StatusCode, body)
	}
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("runServe returned error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("runServe took too long to stop a paused sync (>%s): paused ctx was not canceled", time.Since(start).Round(time.Millisecond))
	}
	if elapsed := time.Since(start); elapsed >= 4*time.Second {
		t.Fatalf("paused shutdown hit drain timeout: %v", elapsed)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "tmp", syncPullWorkName)); !os.IsNotExist(err) {
		t.Fatalf("sync-pull.tar left behind after graceful shutdown: %v", err)
	}
	select {
	case <-runDone:
	case <-time.After(3 * time.Second):
		t.Fatal("syncRun client request did not return after shutdown")
	}
}

// A playing client keeps a Range stream open; /api/shutdown must cancel the
// stream immediately instead of waiting out the 5s HTTP drain timeout.
func TestRunServeShutdownWhileStreamingIsFast(t *testing.T) {
	port := 0
	for attempt := 0; attempt < 20; attempt++ {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("net.Listen: %v", err)
		}
		p := l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
		l2, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p+1)))
		if err != nil {
			continue
		}
		_ = l2.Close()
		port = p
		break
	}
	if port == 0 {
		t.Fatal("could not find a free port pair for HTTP and HTTPS")
	}
	t.Setenv("VELA_SHUTDOWN_TOKEN", "stream-shutdown-token")
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, os.Getenv(key))
	}
	dataDir := t.TempDir()
	mediaDir := filepath.Join(dataDir, "media")
	if err := os.MkdirAll(mediaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	bigPath := filepath.Join(mediaDir, "stream.mp4")
	f, err := os.Create(bigPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(256 << 20); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	_ = f.Close()
	now := "2026-12-30T00:00:00Z"
	db, _, err := model.Open(dbPath(dataDir))
	if err != nil {
		t.Fatal(err)
	}
	res, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('L','jav','local',?,?)`, mediaDir, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := res.LastInsertId()
	res, err = db.Exec(`INSERT INTO media_file (library_id, file_kind, size_bytes, mtime_ns, relative_path, file_name, match_status, valid, created_at)
		VALUES (?, 'video', ?, ?, 'stream.mp4', 'stream.mp4', 'unmatched', 1, ?)`, libID, int64(256<<20), time.Now().UnixNano(), now)
	if err != nil {
		t.Fatal(err)
	}
	fileID, _ := res.LastInsertId()
	_ = db.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() { errCh <- runServe(ctx, port, dataDir, "", "127.0.0.1") }()
	baseURL := "http://127.0.0.1:" + strconv.Itoa(port)
	probe := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
	deadline := time.Now().Add(20 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		resp, err := probe.Get(baseURL + "/api/healthz")
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				ready = true
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !ready {
		t.Fatal("server did not become ready")
	}

	// Open a local Range stream and read only one byte: the server fills the
	// loopback buffer and blocks in ServeContent's Write.
	streamClient := &http.Client{Transport: &http.Transport{Proxy: nil}}
	streamReq, err := http.NewRequest(http.MethodGet, baseURL+"/api/files/"+strconv.FormatInt(fileID, 10)+"/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	streamReq.Header.Set("Range", "bytes=0-")
	streamResp, err := streamClient.Do(streamReq)
	if err != nil {
		t.Fatalf("open stream: %v", err)
	}
	defer streamResp.Body.Close()
	one := make([]byte, 1)
	if _, err := io.ReadFull(streamResp.Body, one); err != nil {
		t.Fatalf("read stream: %v", err)
	}
	time.Sleep(150 * time.Millisecond)

	shutdownClient := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	shutReq, _ := http.NewRequest(http.MethodPost, baseURL+"/api/shutdown", nil)
	shutReq.Header.Set("X-Vela-Shutdown-Token", "stream-shutdown-token")
	start := time.Now()
	shutResp, err := shutdownClient.Do(shutReq)
	if err != nil {
		t.Fatalf("shutdown request: %v", err)
	}
	_, _ = io.Copy(io.Discard, shutResp.Body)
	_ = shutResp.Body.Close()
	if shutResp.StatusCode != http.StatusOK {
		t.Fatalf("shutdown status = %d", shutResp.StatusCode)
	}
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("runServe returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("runServe did not return within 2s while streaming")
	}
	if elapsed := time.Since(start); elapsed > 1*time.Second {
		t.Fatalf("shutdown with active stream took %v, want <1s", elapsed)
	}
}
