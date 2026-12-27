package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Client playback telemetry: the web player (and the /vr page on a headset)
// POSTs small JSON batches here; each batch is appended to
// <dataDir>/logs/client.log as one JSON line so playback stalls reported from
// a browser we cannot open devtools on (Pico 4, TV browsers) can be analysed
// from the server side.

const (
	clientLogMaxBody = 64 << 10
	clientLogMaxLine = 16 << 10
)

var clientLogMu sync.Mutex

func (s *server) handleClientLog(w http.ResponseWriter, r *http.Request) {
	if r.Body == nil {
		writeError(w, http.StatusBadRequest, "empty body")
		return
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, clientLogMaxBody+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		writeError(w, http.StatusBadRequest, "empty body")
		return
	}
	if len(raw) > clientLogMaxBody {
		writeError(w, http.StatusRequestEntityTooLarge, "body too large")
		return
	}
	if s.dataDir == "" {
		writeError(w, http.StatusServiceUnavailable, "data dir unavailable")
		return
	}
	dataJSON := string(raw)
	if !json.Valid(raw) {
		b, _ := json.Marshal(string(raw))
		dataJSON = string(b)
	}
	if len(dataJSON) > clientLogMaxLine {
		dataJSON = dataJSON[:clientLogMaxLine]
	}
	ip := r.RemoteAddr
	if host, _, splitErr := net.SplitHostPort(ip); splitErr == nil {
		ip = host
	}
	ua := strings.ReplaceAll(r.UserAgent(), "\"", "'")
	ua = strings.ReplaceAll(ua, "\n", " ")
	if len(ua) > 160 {
		ua = ua[:160]
	}
	line := fmt.Sprintf("{\"ts\":%q,\"ip\":%q,\"ua\":%q,\"data\":%s}\n",
		time.Now().Format(time.RFC3339Nano), ip, ua, dataJSON)

	dir := filepath.Join(s.dataDir, "logs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		slog.Warn("client log dir", "err", err)
		writeError(w, http.StatusInternalServerError, "log dir unavailable")
		return
	}
	clientLogMu.Lock()
	f, err := os.OpenFile(filepath.Join(dir, "client.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		_, err = f.WriteString(line)
		_ = f.Close()
	}
	clientLogMu.Unlock()
	if err != nil {
		slog.Warn("client log write", "err", err)
		writeError(w, http.StatusInternalServerError, "log write failed")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
