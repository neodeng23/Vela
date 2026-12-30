package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func mkdirAll(dir string) error {
	return os.MkdirAll(dir, 0o755)
}

func dbPath(dataDir string) string {
	return filepath.Join(dataDir, "vela.db")
}

func listenAddr(host string, port int) string {
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "" {
		return ":" + strconv.Itoa(port)
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int64
}

// Unwrap lets http.NewResponseController reach the underlying response writer
// (e.g. SetWriteDeadline on server shutdown) through the logging wrapper.
func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += int64(n)
	return n, err
}

// Flush keeps streaming handlers (playback relay) able to flush through the
// logging wrapper.
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		p := r.URL.Path
		// Playback endpoints log extra detail (query / Range / bytes / UA):
		// range-request behaviour is what explains browser stutter and the UA
		// tells desktop Chrome apart from the Pico browser.
		if strings.HasSuffix(p, "/plan") || strings.HasSuffix(p, "/stream") ||
			strings.Contains(p, "/hls/") || p == "/api/client-log" ||
			strings.HasSuffix(p, "/tracks") || strings.HasSuffix(p, "/subtitles") {
			ua := r.UserAgent()
			if len(ua) > 120 {
				ua = ua[:120]
			}
			slog.Info("http", "method", r.Method, "path", p, "status", rec.status,
				"ms", time.Since(start).Milliseconds(),
				"bytes", rec.bytes, "q", r.URL.RawQuery, "range", r.Header.Get("Range"), "ua", ua)
			return
		}
		slog.Info("http", "method", r.Method, "path", p, "status", rec.status, "ms", time.Since(start).Milliseconds())
	})
}

// jsonDecoderBody decodes a small JSON request body into v.
func jsonDecoderBody(r *http.Request, v any) error {
	if r.Body == nil {
		return io.EOF
	}
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
}

// handleHealthz is a cheap liveness/readiness probe: DB ping, running job
// count and the build version (so scripts can tell which binary answers).
func (s *server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	status := "ok"
	dbOK := true
	if err := s.db.PingContext(r.Context()); err != nil {
		dbOK = false
		status = "degraded"
	}
	var running int
	_ = s.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM job WHERE status = 'running'`).Scan(&running)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":       status,
		"db":           dbOK,
		"running_jobs": running,
		"version":      version,
		"time":         time.Now().UTC().Format(time.RFC3339),
	})
}

// contextResponseWriter aborts writes once the request context is canceled.
// http.ServeContent does not watch the request context itself, so wrapping its
// writer is what makes local-file streaming stop promptly on server shutdown.
type contextResponseWriter struct {
	http.ResponseWriter
	ctx context.Context
}

func (w *contextResponseWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.ResponseWriter.Write(p)
}

func (w *contextResponseWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// cancelWritesOnDone interrupts a write currently blocked on a slow client
// when the request context is canceled (server shutdown / client gone).
func cancelWritesOnDone(w http.ResponseWriter, ctx context.Context) func() {
	rc := http.NewResponseController(w)
	stop := context.AfterFunc(ctx, func() {
		_ = rc.SetWriteDeadline(time.Now())
	})
	return func() { stop() }
}

// serveContentContext is http.ServeContent with request-context cancellation.
// It relies on a write deadline instead of wrapping the writer so the
// net/http sendfile/ReadFrom fast path stays available for local files.
func serveContentContext(w http.ResponseWriter, r *http.Request, name string, modtime time.Time, content io.ReadSeeker) {
	stop := cancelWritesOnDone(w, r.Context())
	defer stop()
	http.ServeContent(w, r, name, modtime, content)
}
