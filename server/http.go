package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func mkdirAll(dir string) error {
	return os.MkdirAll(dir, 0o755)
}

func dbPath(dataDir string) string {
	return filepath.Join(dataDir, "vela.db")
}

func listenAddr(port int) string {
	return fmt.Sprintf(":%d", port)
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
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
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
		slog.Info("http", "method", r.Method, "path", r.URL.Path, "status", rec.status, "ms", time.Since(start).Milliseconds())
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
