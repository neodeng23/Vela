package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeng23/Vela/core/media"
	"github.com/neodeng23/Vela/core/model"
)

// relayHTTPClient streams 115 CDN bodies: no overall Client.Timeout (a film
// lasts hours; the request context cancels it), response headers bounded.
var relayHTTPClient = &http.Client{
	Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ResponseHeaderTimeout: 30 * time.Second,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
	},
}

// keyedSemaphore caps concurrent upstream connections per key (115 gives one
// direct URL two connection slots, so a direct URL gets at most 2).
type keyedSemaphore struct {
	mu     sync.Mutex
	chans  map[string]chan struct{}
	perKey int
}

func newKeyedSemaphore(perKey int) *keyedSemaphore {
	return &keyedSemaphore{chans: map[string]chan struct{}{}, perKey: perKey}
}

func (k *keyedSemaphore) acquire(ctx context.Context, key string) (func(), error) {
	k.mu.Lock()
	ch := k.chans[key]
	if ch == nil {
		ch = make(chan struct{}, k.perKey)
		k.chans[key] = ch
	}
	k.mu.Unlock()
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func mediaProfile(f model.MediaFile) media.Profile {
	return media.Profile{
		Container:        f.Container.String,
		VideoCodec:       f.VideoCodec.String,
		AudioCodec:       f.AudioCodec.String,
		PixelFormat:      f.PixelFormat.String,
		Width:            int(f.Width.Int64),
		Height:           int(f.Height.Int64),
		Bitrate:          f.Bitrate.Int64,
		HasBframesNoCtts: f.HasBframesNoCtts != 0,
		DurationSec:      f.DurationSec.Int64,
		SizeBytes:        f.SizeBytes,
	}
}

// handleMediaPlan implements GET /api/files/{id}/plan: the server decides
// (level 1 range for direct play; remux/HLS/transcode levels are reported as
// Processing until their streaming machinery lands).
func (s *server) handleMediaPlan(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid file id")
		return
	}
	f, err := s.q.GetMediaFile(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && f.Valid == 0) {
		writeError(w, http.StatusNotFound, "media file not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var maxBitrate int64
	if v := strings.TrimSpace(r.URL.Query().Get("maxBitrate")); v != "" {
		maxBitrate, err = strconv.ParseInt(v, 10, 64)
		if err != nil || maxBitrate < 0 {
			writeError(w, http.StatusBadRequest, "invalid maxBitrate")
			return
		}
	}
	var maxWidth int
	if v := strings.TrimSpace(r.URL.Query().Get("maxWidth")); v != "" {
		maxWidth, err = strconv.Atoi(v)
		if err != nil || maxWidth < 0 {
			writeError(w, http.StatusBadRequest, "invalid maxWidth")
			return
		}
	}
	caps := media.Capabilities{
		Decode:     media.ParseDecode(r.URL.Query().Get("decode")),
		MaxBitrate: maxBitrate,
		MaxWidth:   maxWidth,
	}
	plan := media.Decide(mediaProfile(f), caps)
	if plan.Protocol == "range" {
		src := fmt.Sprintf("/api/files/%d/stream", f.ID)
		plan.Src = src
		plan.OriginalSrc = src
	}
	writeJSON(w, http.StatusOK, plan)
}

// handleMediaStream implements GET /api/files/{id}/stream:
//   - local library: http.ServeContent (Range / HEAD / 206)
//   - 115 library: relay — resolve the CDN URL with the playback client (no
//     scan pacing), forward Range, pass 206 + headers through, cap upstream
//     connections per direct URL at 2, and re-resolve once on 401/403.
func (s *server) handleMediaStream(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid file id")
		return
	}
	f, err := s.q.GetMediaFile(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && f.Valid == 0) {
		writeError(w, http.StatusNotFound, "media file not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	lib, err := s.q.GetLibrary(r.Context(), f.LibraryID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	switch lib.Source {
	case "local":
		s.streamLocal(w, r, lib, f)
	case "115":
		s.relay115(w, r, f)
	default:
		writeError(w, http.StatusBadGateway, "unsupported library source")
	}
}

func (s *server) streamLocal(w http.ResponseWriter, r *http.Request, lib model.Library, f model.MediaFile) {
	root := lib.RootPath.String
	if root == "" {
		writeError(w, http.StatusBadGateway, "library has no root path")
		return
	}
	full := filepath.Join(root, filepath.FromSlash(f.RelativePath))
	file, err := os.Open(full)
	if err != nil {
		if os.IsNotExist(err) {
			writeError(w, http.StatusNotFound, "file not found on disk")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer file.Close()
	modTime := time.Time{}
	if f.MtimeNs.Valid && f.MtimeNs.Int64 > 0 {
		modTime = time.Unix(0, f.MtimeNs.Int64)
	}
	if ct := mime.TypeByExtension(filepath.Ext(f.FileName)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	http.ServeContent(w, r, f.FileName, modTime, file)
}

func (s *server) relay115(w http.ResponseWriter, r *http.Request, f model.MediaFile) {
	pli := s.playback115()
	if pli == nil {
		writeError(w, http.StatusServiceUnavailable, "115 is not configured")
		return
	}
	pickcode := f.Pickcode.String
	if pickcode == "" {
		writeError(w, http.StatusBadGateway, "media file has no 115 pickcode")
		return
	}
	ctx := r.Context()
	release, err := s.relayGate.acquire(ctx, pickcode)
	if err != nil {
		return // client went away while queued
	}
	defer release()

	var resp *http.Response
	for attempt := 0; attempt < 2; attempt++ {
		d, err := pli.DirectURL(ctx, pickcode)
		if err != nil {
			slog.Warn("relay: direct url failed", "file", f.ID, "err", err)
			writeError(w, http.StatusBadGateway, "115 direct url failed")
			return
		}
		req, err := http.NewRequestWithContext(ctx, r.Method, d.URL, nil)
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		req.Header.Set("User-Agent", d.UserAgent)
		req.Header.Set("Accept-Encoding", "identity")
		if rg := r.Header.Get("Range"); rg != "" {
			req.Header.Set("Range", rg)
		}
		resp, err = relayHTTPClient.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("relay: upstream request failed", "file", f.ID, "err", err)
			writeError(w, http.StatusBadGateway, "115 CDN request failed")
			return
		}
		if (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) && attempt == 0 {
			resp.Body.Close()
			pli.InvalidateDirect(pickcode)
			continue
		}
		break
	}
	defer resp.Body.Close()

	h := w.Header()
	if ct := mime.TypeByExtension(filepath.Ext(f.FileName)); ct != "" {
		h.Set("Content-Type", ct)
	} else if ct := resp.Header.Get("Content-Type"); ct != "" {
		h.Set("Content-Type", ct)
	}
	for _, name := range []string{"Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if v := resp.Header.Get(name); v != "" {
			h.Set(name, v)
		}
	}
	if h.Get("Accept-Ranges") == "" && resp.StatusCode == http.StatusOK {
		h.Set("Accept-Ranges", "bytes")
	}
	w.WriteHeader(resp.StatusCode)
	if r.Method == http.MethodHead {
		return
	}
	flusher, _ := w.(http.Flusher)
	buf := make([]byte, 64<<10)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if readErr != nil {
			if readErr != io.EOF && ctx.Err() == nil {
				slog.Warn("relay: stream interrupted", "file", f.ID, "err", readErr)
			}
			return
		}
	}
}
