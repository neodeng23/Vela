package main

import (
	"compress/gzip"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
)

// logFilePath is where the server tees its slog output (relative to dataDir).
func (s *server) logFilePath() string {
	return filepath.Join(s.dataDir, "logs", "vela.log")
}

// handleLogsTail returns the last N lines of the server log file.
func (s *server) handleLogsTail(w http.ResponseWriter, r *http.Request) {
	lines := 200
	if v, err := strconv.Atoi(r.URL.Query().Get("lines")); err == nil && v > 0 && v <= 2000 {
		lines = v
	}
	path := s.logFilePath()
	// 2000 lines of slog text are well under 1 MiB; reading the tail
	// keeps a 16 MiB log from being loaded whole on every 5s poll.
	all, err := readTailLines(path, lines, 1<<20)
	if os.IsNotExist(err) {
		writeJSON(w, http.StatusOK, map[string]any{"path": path, "lines": []string{}, "exists": false})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": path, "lines": all, "exists": true})
}

// handleLogsArchive downloads the current log file gzipped.
func (s *server) handleLogsArchive(w http.ResponseWriter, r *http.Request) {
	f, err := os.Open(s.logFilePath())
	if os.IsNotExist(err) {
		writeError(w, http.StatusNotFound, "log file not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Content-Disposition", `attachment; filename="vela-server.log.gz"`)
	gz := gzip.NewWriter(w)
	defer gz.Close()
	_, _ = io.Copy(gz, f)
}
