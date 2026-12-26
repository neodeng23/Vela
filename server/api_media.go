package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/neodeng23/Vela/core/media"
	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/transcode"
)

const hlsSegmentSeconds = 6.0

// hlsCacheVersion is part of every segment cache directory name: bump it
// whenever SegmentArgs/output changes so old incompatible segments are never
// served again.
const hlsCacheVersion = 3

const (
	// playbackCacheMaxBytes caps <dataDir>/cache (remux + HLS intermediates);
	// oldest files are evicted when the cache grows past it.
	playbackCacheMaxBytes = int64(20 << 30)
	maxHLSSegmentWidth    = 4096
	maxHLSSegmentBitrate  = int64(100_000_000)
)

func clampMaxWidth(v int) int {
	if v < 0 {
		return 0
	}
	if v > maxHLSSegmentWidth {
		return maxHLSSegmentWidth
	}
	return v
}

func clampMaxBitrate(v int64) int64 {
	if v < 0 {
		return 0
	}
	if v > maxHLSSegmentBitrate {
		return maxHLSSegmentBitrate
	}
	return v
}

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
	streamSrc := fmt.Sprintf("/api/files/%d/stream", f.ID)
	audioOrd, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("audio")))
	if audioOrd < 0 {
		audioOrd = 0
	}
	if audioOrd > 63 {
		audioOrd = 63
	}
	// sub = absolute ffmpeg stream index of an embedded subtitle to burn into
	// the picture (bitmap PGS/DVD tracks can't be converted to WebVTT).
	subStream, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("sub")))
	if subStream < 0 {
		subStream = 0
	}
	if subStream > 0 {
		streams, serr := s.q.ListMediaStreamsByFile(r.Context(), f.ID)
		if serr != nil {
			writeError(w, http.StatusInternalServerError, serr.Error())
			return
		}
		found := false
		for _, st := range streams {
			if st.Kind == "subtitle" && st.Index == int64(subStream) {
				found = true
				break
			}
		}
		if !found {
			writeError(w, http.StatusBadRequest, "invalid subtitle stream")
			return
		}
		// Bitmap subtitle burn-in re-encodes every frame in software: a 4K
		// source takes >20s per 6s segment even with the overlay done at the
		// output size. Cap burn-in at 1080p unless the client asked for
		// something smaller.
		if w := clampMaxWidth(caps.MaxWidth); w == 0 || w > 1920 {
			caps.MaxWidth = 1920
		}
	}
	// native=1: the caller (Windows desktop client / libmpv) plays the original
	// file itself, so codec/container/audio checks don't apply — hand back the
	// untouched stream. Explicit audio/sub/force selections still transcode.
	if r.URL.Query().Get("native") == "1" &&
		audioOrd == 0 && subStream == 0 &&
		!strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("force")), "transcode") {
		writeJSON(w, http.StatusOK, media.Plan{
			Level: 1, Protocol: "range", Reason: "native client: original stream",
			Src: streamSrc, OriginalSrc: streamSrc,
		})
		return
	}
	hlsSrc := func(audio int) string {
		q := url.Values{}
		if w := clampMaxWidth(caps.MaxWidth); w > 0 {
			q.Set("w", strconv.Itoa(w))
		}
		if b := clampMaxBitrate(caps.MaxBitrate); b > 0 {
			q.Set("b", strconv.FormatInt(b, 10))
		}
		if audio > 0 {
			q.Set("a", strconv.Itoa(audio))
		}
		if subStream > 0 {
			q.Set("s", strconv.Itoa(subStream))
		}
		u := fmt.Sprintf("/api/files/%d/hls/index.m3u8", f.ID)
		if len(q) > 0 {
			u += "?" + q.Encode()
		}
		return u
	}
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("force")), "transcode") && audioOrd == 0 {
		plan.Level = 5
		plan.Protocol = "hls"
		plan.Src = hlsSrc(0)
		plan.FallbackSrc = ""
		plan.OriginalSrc = ""
		plan.Segments = nil
		plan.Processing = false
		plan.Reason = "forced transcode"
		writeJSON(w, http.StatusOK, plan)
		return
	}
	if audioOrd > 0 {
		// Selecting a non-default audio track goes through the transcode
		// pipeline (the ffmpeg segment args map 0:a:<audio>).
		plan.Level = 5
		plan.Protocol = "hls"
		plan.Src = hlsSrc(audioOrd)
		plan.FallbackSrc = ""
		plan.OriginalSrc = ""
		plan.Segments = nil
		plan.Processing = false
		plan.Reason = fmt.Sprintf("audio track %d selected; transcode", audioOrd)
		writeJSON(w, http.StatusOK, plan)
		return
	}
	if subStream > 0 {
		// Bitmap subtitles (PGS/DVD) cannot become WebVTT: transcode with the
		// subtitle burned into the picture.
		plan.Level = 5
		plan.Protocol = "hls"
		plan.Src = hlsSrc(audioOrd)
		plan.FallbackSrc = ""
		plan.OriginalSrc = ""
		plan.Segments = nil
		plan.Processing = false
		plan.Reason = fmt.Sprintf("subtitle %d burn-in; transcode", subStream)
		writeJSON(w, http.StatusOK, plan)
		return
	}
	switch plan.Level {
	case 1:
		plan.Src = streamSrc
		plan.OriginalSrc = streamSrc
	case 2, 4:
		// Never block playback on a whole-file remux: for 115-hosted media that
		// means downloading the entire multi-GB movie before the first frame,
		// which looks stuck on tablets. Serve HLS segments on demand (like
		// Peach) unless a remuxed fMP4 cache already exists.
		if s.dataDir != "" {
			if st, statErr := os.Stat(s.remuxPath(f)); statErr == nil && st.Size() > 0 {
				plan.Protocol = "range"
				plan.Src = streamSrc + "?remux=1"
				plan.Processing = false
				plan.Reason = "remuxed fMP4 cached"
				break
			}
		}
		plan.Protocol = "hls"
		plan.Src = hlsSrc(audioOrd)
		plan.Processing = false
		plan.Reason = strings.TrimSpace(plan.Reason + "; hls on demand")
	default:
		// level 3 (rebuild-header) shares the transcode pipeline; level 5 too.
		plan.Protocol = "hls"
		plan.Src = hlsSrc(audioOrd)
		plan.Processing = false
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
	if r.URL.Query().Get("remux") == "1" {
		s.serveRemux(w, r, f)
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

// relaySpeedSample records bytes read from 115 for one file so the player can
// display the live upstream read speed.
type relaySpeedSample struct {
	at    time.Time
	bytes int
}

func (s *server) noteRelayBytes(fileID int64, n int) {
	if n <= 0 {
		return
	}
	now := time.Now()
	s.speedMu.Lock()
	if s.relaySpeeds == nil {
		s.relaySpeeds = map[int64][]relaySpeedSample{}
	}
	samples := append(s.relaySpeeds[fileID], relaySpeedSample{at: now, bytes: n})
	cutoff := now.Add(-2 * time.Second)
	keep := samples[:0]
	for _, sm := range samples {
		if sm.at.After(cutoff) {
			keep = append(keep, sm)
		}
	}
	if len(s.relaySpeeds) > 256 {
		for id, list := range s.relaySpeeds {
			if id != fileID && (len(list) == 0 || now.Sub(list[len(list)-1].at) > 30*time.Second) {
				delete(s.relaySpeeds, id)
			}
		}
	}
	s.relaySpeeds[fileID] = keep
	s.speedMu.Unlock()
}

func (s *server) relaySpeedOf(fileID int64) float64 {
	now := time.Now()
	s.speedMu.Lock()
	defer s.speedMu.Unlock()
	samples := s.relaySpeeds[fileID]
	if len(samples) == 0 {
		return 0
	}
	last := samples[len(samples)-1].at
	if now.Sub(last) > 3*time.Second {
		return 0
	}
	total := 0
	for _, sm := range samples {
		if now.Sub(sm.at) <= 2*time.Second {
			total += sm.bytes
		}
	}
	span := now.Sub(samples[0].at).Seconds()
	if span < 1 {
		span = 1
	}
	if span > 2 {
		span = 2
	}
	return float64(total) / span
}

// handleStreamStats reports the live 115 read speed for a media file (0 for
// local files or when nothing is streaming right now).
func (s *server) handleStreamStats(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid file id")
		return
	}
	f, err := s.q.GetMediaFile(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"file_id": id, "is_115": f.Pickcode.Valid && f.Pickcode.String != "",
		"bytes_per_sec": s.relaySpeedOf(id),
	})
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
			s.noteRelayBytes(f.ID, n)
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

func (s *server) transcodeManager() *transcode.Manager {
	s.transMu.Lock()
	defer s.transMu.Unlock()
	if s.trans == nil {
		s.trans = transcode.NewManager("")
	}
	return s.trans
}

// ffmpegPath is the single ffmpeg binary path shared by every server-side
// ffmpeg call (transcode jobs, thumbnails, sprites, subtitle conversion,
// avatar crops).
func (s *server) ffmpegPath() string {
	return s.transcodeManager().FFmpegPath
}

func (s *server) internalBase() string {
	port := s.port
	if port == 0 {
		port = 7788
	}
	return fmt.Sprintf("http://127.0.0.1:%d", port)
}

// mediaInput is what ffmpeg reads: the local file path, or our own relay
// stream for 115 files (Range + direct-url self-heal + connection gate).
func (s *server) mediaInput(f model.MediaFile, lib model.Library) string {
	if lib.Source == "local" {
		return filepath.Join(lib.RootPath.String, filepath.FromSlash(f.RelativePath))
	}
	return fmt.Sprintf("%s/api/files/%d/stream", s.internalBase(), f.ID)
}

func (s *server) remuxPath(f model.MediaFile) string {
	return filepath.Join(s.dataDir, "cache", "remux", fmt.Sprintf("f%d_%d.mp4", f.ID, f.SizeBytes))
}

// serveRemux serves an already-cached whole-file fMP4 remux via Range; it is
// only used when cache/remux already has the file. New playback goes through
// on-demand HLS segments so 115-hosted movies start immediately.
func (s *server) serveRemux(w http.ResponseWriter, r *http.Request, f model.MediaFile) {
	if s.dataDir == "" {
		writeError(w, http.StatusConflict, "remux not ready")
		return
	}
	target := s.remuxPath(f)
	file, err := os.Open(target)
	if err != nil {
		writeError(w, http.StatusConflict, "remux not ready")
		return
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil || st.Size() == 0 {
		writeError(w, http.StatusConflict, "remux not ready")
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	http.ServeContent(w, r, filepath.Base(target), st.ModTime(), file)
}

// handleMediaHLS serves the VOD playlist and its on-demand 6-second segments.
func (s *server) handleMediaHLS(w http.ResponseWriter, r *http.Request) {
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
	name := r.PathValue("name")
	if name == "index.m3u8" {
		s.serveHLSPlaylist(w, r, f)
		return
	}
	if strings.HasPrefix(name, "seg_") && strings.HasSuffix(name, ".ts") {
		lib, lerr := s.q.GetLibrary(r.Context(), f.LibraryID)
		if lerr != nil {
			writeError(w, http.StatusInternalServerError, lerr.Error())
			return
		}
		s.serveHLSSegment(w, r, f, lib, name)
		return
	}
	writeError(w, http.StatusNotFound, "unknown hls resource")
}

func (s *server) serveHLSPlaylist(w http.ResponseWriter, r *http.Request, f model.MediaFile) {
	dur := f.DurationSec.Int64
	if dur <= 0 {
		writeError(w, http.StatusBadGateway, "media duration unknown")
		return
	}
	suffix := ""
	q := url.Values{}
	for _, k := range []string{"w", "b", "a", "s"} {
		if v := r.URL.Query().Get(k); v != "" {
			q.Set(k, v)
		}
	}
	if len(q) > 0 {
		suffix = "?" + q.Encode()
	}
	count := int(math.Ceil(float64(dur) / hlsSegmentSeconds))
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:6\n#EXT-X-MEDIA-SEQUENCE:0\n")
	for i := 0; i < count; i++ {
		segDur := hlsSegmentSeconds
		if rem := float64(dur) - float64(i)*hlsSegmentSeconds; rem < segDur {
			segDur = rem
		}
		fmt.Fprintf(&b, "#EXTINF:%.3f,\nseg_%05d.ts%s\n", segDur, i, suffix)
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = io.WriteString(w, b.String())
}

func (s *server) serveHLSSegment(w http.ResponseWriter, r *http.Request, f model.MediaFile, lib model.Library, name string) {
	var idx int
	if _, err := fmt.Sscanf(name, "seg_%05d.ts", &idx); err != nil || idx < 0 {
		writeError(w, http.StatusBadRequest, "invalid segment name")
		return
	}
	durSec := float64(f.DurationSec.Int64)
	if durSec <= 0 {
		writeError(w, http.StatusBadGateway, "media duration unknown")
		return
	}
	start := float64(idx) * hlsSegmentSeconds
	if start >= durSec {
		writeError(w, http.StatusNotFound, "segment out of range")
		return
	}
	segDur := hlsSegmentSeconds
	if start+segDur > durSec {
		segDur = durSec - start
	}
	maxWidth, _ := strconv.Atoi(r.URL.Query().Get("w"))
	maxBitrate, _ := strconv.ParseInt(r.URL.Query().Get("b"), 10, 64)
	maxWidth = clampMaxWidth(maxWidth)
	maxBitrate = clampMaxBitrate(maxBitrate)
	audioOrd, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("a")))
	if audioOrd < 0 {
		audioOrd = 0
	}
	if audioOrd > 63 {
		audioOrd = 63
	}
	subStream, _ := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("s")))
	if subStream < 0 {
		subStream = 0
	}
	if subStream > 63 {
		subStream = 63
	}
	if s.dataDir == "" {
		writeError(w, http.StatusBadGateway, "data dir unavailable")
		return
	}
	dirName := fmt.Sprintf("v%d_f%d_%d_w%d_b%d", hlsCacheVersion, f.ID, f.SizeBytes, maxWidth, maxBitrate)
	if audioOrd > 0 {
		dirName += fmt.Sprintf("_a%d", audioOrd)
	}
	if subStream > 0 {
		dirName += fmt.Sprintf("_s%d", subStream)
	}
	dir := filepath.Join(s.dataDir, "cache", "hls", dirName)
	target := filepath.Join(dir, name)
	cacheReady := func() bool {
		st, err := os.Stat(target)
		return err == nil && st.Size() > 0
	}
	if !cacheReady() {
		input := s.mediaInput(f, lib)
		m := s.transcodeManager()
		key := "hls:" + target
		genErr := func() error {
			if lib.Source == "115" {
				// A 115 direct link allows only 2 upstream connections (c=2) and
				// one ffmpeg opens up to 2 HTTP Range connections by itself. If
				// two ffmpeg processes read the same pickcode through relayGate(2)
				// they deadlock waiting for each other's slots; serialize all
				// ffmpeg reads of one 115 pickcode (like SakuraMedia's Semaphore(2)
				// lease, but one reader per lease).
				gateKey := f.Pickcode.String
				if gateKey == "" {
					gateKey = fmt.Sprintf("file:%d", f.ID)
				}
				release, aerr := s.hlsSourceGate.acquire(r.Context(), gateKey)
				if aerr != nil {
					return aerr
				}
				defer release()
				if cacheReady() {
					return nil
				}
			}
			return m.Run(r.Context(), key, func(jobCtx context.Context) error {
				if cacheReady() {
					return nil
				}
				if err := os.MkdirAll(dir, 0o755); err != nil {
					return err
				}
				tmp := target + ".tmp"
				defer os.Remove(tmp)
				srcWidth := int(f.Width.Int64)
				needScale := maxWidth > 0 && srcWidth > maxWidth
				attempts := transcode.HostSegmentAttempts(f.VideoCodec.String, needScale)
				if subStream > 0 {
					// Subtitle burn-in (sub2video overlay) runs on software
					// frames: skip hardware-decoder attempts (with -t before -i
					// software decode + VideoToolbox encode is ~2.9s/segment).
					sw := attempts[:0]
					for _, a := range attempts {
						if a.HWAccel == "" {
							sw = append(sw, a)
						}
					}
					if len(sw) == 0 {
						sw = []transcode.SegmentAttempt{{Encoder: "libx264"}}
					}
					attempts = sw
				}
				var lastErr error
				for _, a := range attempts {
					if jobCtx.Err() != nil {
						return jobCtx.Err()
					}
					segCtx, segCancel := context.WithTimeout(jobCtx, transcode.SegmentTimeout)
					segErr := m.Exec(segCtx, transcode.SegmentArgs(input, tmp, start, segDur, srcWidth, maxWidth, maxBitrate, audioOrd, a, subStream))
					segCancel()
					if segErr == nil {
						lastErr = nil
						break
					}
					os.Remove(tmp)
					lastErr = segErr
					if jobCtx.Err() != nil {
						return jobCtx.Err()
					}
				}
				if lastErr != nil {
					return lastErr
				}
				if st, err := os.Stat(tmp); err != nil || st.Size() == 0 {
					return fmt.Errorf("ffmpeg wrote no segment data")
				}
				if err := os.Rename(tmp, target); err != nil {
					return err
				}
				prunePlaybackCache(s.dataDir, playbackCacheMaxBytes)
				return nil
			})
		}()
		if genErr != nil {
			if r.Context().Err() != nil || errors.Is(genErr, context.Canceled) {
				return
			}
			writeError(w, http.StatusBadGateway, genErr.Error())
			return
		}
	}
	file, err := os.Open(target)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, name, st.ModTime(), file)
}

// cleanPlaybackCache removes remux/HLS cache entries older than maxAge at
// server startup (cache lives under <dataDir>/cache; 24h expiry per plan).
func cleanPlaybackCache(dataDir string, maxAge time.Duration) {
	if dataDir == "" {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	root := filepath.Join(dataDir, "cache")
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, ierr := d.Info()
		if ierr == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(path)
		}
		return nil
	})
}

var (
	cachePruneMu   sync.Mutex
	cachePruneSeen time.Time
)

// prunePlaybackCache enforces the cache size cap by deleting the oldest files
// under <dataDir>/cache until the total is at or below maxBytes. It runs at
// most once every 30 seconds to keep segment generation cheap.
func prunePlaybackCache(dataDir string, maxBytes int64) {
	if dataDir == "" || maxBytes <= 0 {
		return
	}
	cachePruneMu.Lock()
	defer cachePruneMu.Unlock()
	if time.Since(cachePruneSeen) < 30*time.Second {
		return
	}
	cachePruneSeen = time.Now()
	type cachedFile struct {
		path string
		size int64
		mod  time.Time
	}
	var files []cachedFile
	var total int64
	_ = filepath.WalkDir(filepath.Join(dataDir, "cache"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		total += info.Size()
		files = append(files, cachedFile{path: p, size: info.Size(), mod: info.ModTime()})
		return nil
	})
	if total <= maxBytes {
		return
	}
	sort.Slice(files, func(i, j int) bool { return files[i].mod.Before(files[j].mod) })
	for _, f := range files {
		if total <= maxBytes {
			break
		}
		if err := os.Remove(f.path); err == nil {
			total -= f.size
		}
	}
}
