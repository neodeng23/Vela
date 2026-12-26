package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/model"
)

type audioTrackJSON struct {
	Ordinal  int    `json:"ordinal"`
	Index    int64  `json:"index"`
	Codec    string `json:"codec"`
	Language string `json:"language"`
	Title    string `json:"title"`
	Channels int64  `json:"channels,omitempty"`
	Default  bool   `json:"default"`
}

type subtitleTrackJSON struct {
	Key         string `json:"key"`
	Source      string `json:"source"` // embedded | external
	Ordinal     int    `json:"ordinal"`
	Index       int64  `json:"index,omitempty"`
	Codec       string `json:"codec"`
	Language    string `json:"language,omitempty"`
	Title       string `json:"title,omitempty"`
	Default     bool   `json:"default"`
	FileName    string `json:"file_name,omitempty"`
	Convertible bool   `json:"convertible"`
	Chunked     bool   `json:"chunked,omitempty"`  // 115 embedded text: extracted per 60s window
	Bitmap      bool   `json:"bitmap,omitempty"`   // PGS/DVD/DVB image subtitles
	Burnable    bool   `json:"burnable,omitempty"` // embedded bitmap: transcode with subtitle burned in
	URL         string `json:"url,omitempty"`
}

type tracksJSON struct {
	Audio     []audioTrackJSON    `json:"audio"`
	Subtitles []subtitleTrackJSON `json:"subtitles"`
}

func sidecarMatches(videoName, subName string) bool {
	ext := strings.ToLower(filepath.Ext(subName))
	switch ext {
	case ".srt", ".ass", ".ssa", ".vtt", ".sup", ".pgs":
	default:
		return false
	}
	base := strings.ToLower(strings.TrimSuffix(videoName, filepath.Ext(videoName)))
	stem := strings.ToLower(strings.TrimSuffix(subName, filepath.Ext(subName)))
	return stem == base || strings.HasPrefix(stem, base+".") || strings.HasPrefix(stem, base+"_")
}

func textSubtitleCodec(codec string) bool {
	switch strings.ToLower(codec) {
	case "subrip", "srt", "ass", "ssa", "text", "mov_text", "tx3g", "webvtt":
		return true
	}
	return false
}

// bitmapSubtitleCodec reports image-based subtitle codecs (PGS / DVD / DVB
// bitmaps) that cannot be converted to WebVTT and can only be burned in.
func bitmapSubtitleCodec(codec string) bool {
	switch strings.ToLower(strings.TrimSpace(codec)) {
	case "hdmv_pgs_subtitle", "dvd_subtitle", "dvb_subtitle", "xsub", "pgssub":
		return true
	}
	return false
}

// localExternalSubtitles finds sidecar subtitle files next to a local video:
// same basename (video.srt / video.en.srt …) in .srt/.ass/.ssa/.vtt.
func localExternalSubtitles(lib model.Library, f model.MediaFile) []string {
	if lib.Source != "local" {
		return nil
	}
	dir := filepath.Join(lib.RootPath.String, filepath.Dir(filepath.FromSlash(f.RelativePath)))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	base := strings.TrimSuffix(f.FileName, filepath.Ext(f.FileName))
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		ext := strings.ToLower(filepath.Ext(name))
		switch ext {
		case ".srt", ".ass", ".ssa", ".vtt":
		default:
			continue
		}
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		if stem == base || strings.HasPrefix(stem, base+".") || strings.HasPrefix(stem, base+"_") {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func (s *server) handleFileTracks(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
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
	streams, err := s.q.ListMediaStreamsByFile(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := tracksJSON{Audio: []audioTrackJSON{}, Subtitles: []subtitleTrackJSON{}}
	audioOrd, subOrd := 0, 0
	for _, st := range streams {
		switch st.Kind {
		case "audio":
			out.Audio = append(out.Audio, audioTrackJSON{
				Ordinal: audioOrd, Index: st.Index, Codec: st.Codec.String,
				Language: st.Language.String, Title: st.Title.String,
				Channels: st.Channels.Int64, Default: st.IsDefault != 0,
			})
			audioOrd++
		case "subtitle":
			codec := st.Codec.String
			key := fmt.Sprintf("emb-%d", subOrd)
			// Local embedded text tracks are converted whole once (local disk is
			// fast). 115 hosted movies are extracted in 60s windows aligned with
			// playback on demand, never by reading the whole cloud file: a
			// whole-file ffmpeg read used to deadlock HLS playback on the c=2
			// upstream link and download the entire movie.
			convertible := textSubtitleCodec(codec)
			chunked := convertible && lib.Source == "115"
			bitmap := bitmapSubtitleCodec(codec)
			item := subtitleTrackJSON{
				Key: key, Source: "embedded", Ordinal: subOrd, Index: st.Index,
				Codec: codec, Language: st.Language.String, Title: st.Title.String,
				Default: st.IsDefault != 0, Convertible: convertible, Chunked: chunked,
				Bitmap: bitmap, Burnable: bitmap,
			}
			if item.Convertible {
				item.URL = fmt.Sprintf("/api/files/%d/subtitles/%s.vtt", id, key)
			}
			out.Subtitles = append(out.Subtitles, item)
			subOrd++
		}
	}
	for i, name := range localExternalSubtitles(lib, f) {
		ext := strings.ToLower(filepath.Ext(name))
		key := fmt.Sprintf("ext-%d", i)
		out.Subtitles = append(out.Subtitles, subtitleTrackJSON{
			Key: key, Source: "external", Ordinal: i, Codec: strings.TrimPrefix(ext, "."),
			Title: name, FileName: name, Convertible: true,
			URL: fmt.Sprintf("/api/files/%d/subtitles/%s.vtt", id, key),
		})
	}
	if lib.Source == "115" && f.WorkID.Valid {
		if sidecars, serr := s.q.ListSubtitleFilesByWork(r.Context(), f.WorkID); serr == nil {
			for _, sf := range sidecars {
				if !sidecarMatches(f.FileName, sf.FileName) {
					continue
				}
				ext := strings.ToLower(filepath.Ext(sf.FileName))
				conv := textSubtitleCodec(strings.TrimPrefix(ext, ".")) || ext == ".srt" || ext == ".vtt"
				key := fmt.Sprintf("s115-%d", sf.ID)
				item := subtitleTrackJSON{
					Key: key, Source: "external", Ordinal: subOrd, Codec: strings.TrimPrefix(ext, "."),
					Title: sf.FileName, FileName: sf.FileName, Convertible: conv,
					Bitmap: ext == ".sup" || ext == ".pgs",
				}
				if conv {
					item.URL = fmt.Sprintf("/api/files/%d/subtitles/%s.vtt", id, key)
				}
				out.Subtitles = append(out.Subtitles, item)
				subOrd++
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleFileSubtitle serves one subtitle track as WebVTT. Embedded text tracks
// (subrip/ass/text/mov_text…) are converted with ffmpeg; local sidecar .srt /
// .ass files too; .vtt files are served directly.
func (s *server) handleFileSubtitle(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid file id")
		return
	}
	name := strings.TrimSuffix(r.PathValue("name"), ".vtt")
	var ordinal int
	var isExt bool
	var sidecarID int64
	if _, err := fmt.Sscanf(name, "emb-%d", &ordinal); err == nil {
		isExt = false
	} else if _, err := fmt.Sscanf(name, "ext-%d", &ordinal); err == nil {
		isExt = true
	} else if _, err := fmt.Sscanf(name, "s115-%d", &sidecarID); err == nil && sidecarID > 0 {
		// 115 sidecar subtitle file row.
	} else {
		writeError(w, http.StatusBadRequest, "invalid subtitle track")
		return
	}
	if ordinal < 0 || ordinal > 999 {
		writeError(w, http.StatusBadRequest, "invalid subtitle track")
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
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()

	if sidecarID > 0 {
		sf, serr := s.q.GetMediaFile(ctx, sidecarID)
		if serr != nil || sf.Valid == 0 || sf.FileKind != "subtitle" || sf.WorkID != f.WorkID {
			writeError(w, http.StatusNotFound, "subtitle file not found")
			return
		}
		slib, serr := s.q.GetLibrary(ctx, sf.LibraryID)
		if serr != nil {
			writeError(w, http.StatusInternalServerError, serr.Error())
			return
		}
		data, cerr := s.runFFmpegCapture(ctx, s.mediaInput(sf, slib), nil)
		if cerr != nil {
			writeError(w, http.StatusUnsupportedMediaType, cerr.Error())
			return
		}
		writeVTT(w, data)
		return
	}
	if isExt {
		extFiles := localExternalSubtitles(lib, f)
		if ordinal >= len(extFiles) {
			writeError(w, http.StatusNotFound, "subtitle file not found")
			return
		}
		fileName := extFiles[ordinal]
		if strings.EqualFold(filepath.Ext(fileName), ".vtt") {
			data, err := os.ReadFile(filepath.Join(lib.RootPath.String, filepath.Dir(filepath.FromSlash(f.RelativePath)), fileName))
			if err != nil {
				writeError(w, http.StatusNotFound, "subtitle file not found")
				return
			}
			writeVTT(w, data)
			return
		}
		input := filepath.Join(lib.RootPath.String, filepath.Dir(filepath.FromSlash(f.RelativePath)), fileName)
		data, err := s.runFFmpegCapture(ctx, input, nil)
		if err != nil {
			writeError(w, http.StatusUnsupportedMediaType, err.Error())
			return
		}
		writeVTT(w, data)
		return
	}

	// Embedded subtitle: ordinal is the n-th subtitle stream (ffmpeg -map 0:s:N).
	streams, err := s.q.ListMediaStreamsByFile(ctx, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var codec string
	seen := 0
	found := false
	for _, st := range streams {
		if st.Kind != "subtitle" {
			continue
		}
		if seen == ordinal {
			codec = st.Codec.String
			found = true
			break
		}
		seen++
	}
	if !found {
		writeError(w, http.StatusNotFound, "subtitle track not found")
		return
	}
	if !textSubtitleCodec(codec) {
		writeError(w, http.StatusUnsupportedMediaType, "subtitle track is bitmap ("+codec+"), cannot convert to WebVTT")
		return
	}
	if lib.Source == "115" {
		if r.URL.Query().Has("start") {
			s.handleEmbeddedSubtitleChunk(w, r, f, lib, ordinal, codec)
			return
		}
		writeError(w, http.StatusUnsupportedMediaType, "embedded subtitles on 115 use segmented extraction (?start=...)")
		return
	}
	data, err := s.runFFmpegCapture(ctx, s.mediaInput(f, lib), []string{"-map", fmt.Sprintf("0:s:%d", ordinal)})
	if err != nil {
		writeError(w, http.StatusUnsupportedMediaType, err.Error())
		return
	}
	writeVTT(w, data)
}

const subtitleChunkSeconds = 60

type subtitleCueJSON struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Text  string  `json:"text"`
}

type subtitleChunkJSON struct {
	Start float64           `json:"start"`
	End   float64           `json:"end"`
	Cues  []subtitleCueJSON `json:"cues"`
}

func parseVTTTime(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimSpace(strings.SplitN(s, " ", 2)[0])
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	secs := 0.0
	for _, p := range parts {
		v, err := strconv.ParseFloat(p, 64)
		if err != nil {
			return 0, false
		}
		secs = secs*60 + v
	}
	return secs, true
}

// parseWebVTTCues parses ffmpeg's WebVTT output for one window and shifts cue
// timestamps by offset (the window start on the movie timeline).
func parseWebVTTCues(raw string, offset float64) []subtitleCueJSON {
	cues := []subtitleCueJSON{}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if !strings.Contains(line, "-->") {
			continue
		}
		left, right, ok := strings.Cut(line, "-->")
		if !ok {
			continue
		}
		start, ok1 := parseVTTTime(left)
		end, ok2 := parseVTTTime(right)
		if !ok1 || !ok2 || end <= start {
			continue
		}
		var textLines []string
		i++
		for ; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "" {
				break
			}
			textLines = append(textLines, lines[i])
		}
		text := strings.Join(textLines, "\n")
		if strings.TrimSpace(text) == "" {
			continue
		}
		cues = append(cues, subtitleCueJSON{Start: round3(start + offset), End: round3(end + offset), Text: text})
	}
	return cues
}

func round3(v float64) float64 {
	return float64(int64(v*1000+0.5)) / 1000
}

func (s *server) readSubtitleChunkCache(path string) ([]byte, bool) {
	data, err := os.ReadFile(path)
	return data, err == nil && len(data) > 0
}

// handleEmbeddedSubtitleChunk extracts one embedded text subtitle track for a
// single 60s window (ffmpeg -ss start -i input -t 60 -map 0:s:N), caches the
// cues as JSON and serializes 115 reads behind hlsSourceGate so it never
// contends with HLS segment transcoding on the c=2 link.
func (s *server) handleEmbeddedSubtitleChunk(w http.ResponseWriter, r *http.Request, f model.MediaFile, lib model.Library, ordinal int, codec string) {
	if !textSubtitleCodec(codec) {
		writeError(w, http.StatusUnsupportedMediaType, "subtitle track is bitmap ("+codec+"), cannot convert to WebVTT")
		return
	}
	if s.dataDir == "" {
		writeError(w, http.StatusBadGateway, "data dir unavailable")
		return
	}
	start, err := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get("start")), 10, 64)
	if err != nil || start < 0 {
		writeError(w, http.StatusBadRequest, "invalid start")
		return
	}
	start = (start / subtitleChunkSeconds) * subtitleChunkSeconds
	duration := f.DurationSec.Int64
	if duration > 0 && start >= duration {
		writeJSON(w, http.StatusOK, subtitleChunkJSON{Start: float64(start), End: float64(start), Cues: []subtitleCueJSON{}})
		return
	}
	span := int64(subtitleChunkSeconds)
	if duration > 0 && start+span > duration {
		span = duration - start
	}
	if span <= 0 {
		writeJSON(w, http.StatusOK, subtitleChunkJSON{Start: float64(start), End: float64(start), Cues: []subtitleCueJSON{}})
		return
	}
	cacheDir := filepath.Join(s.dataDir, "cache", "subtitles")
	cachePath := filepath.Join(cacheDir, fmt.Sprintf("v2_f%d_%d_s%d_%d.json", f.ID, f.SizeBytes, ordinal, start))
	if data, ok := s.readSubtitleChunkCache(cachePath); ok {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_, _ = w.Write(data)
		return
	}
	input := s.mediaInput(f, lib)
	m := s.transcodeManager()
	jobKey := "sub:" + cachePath
	genErr := func() error {
		if lib.Source == "115" {
			gateKey := f.Pickcode.String
			if gateKey == "" {
				gateKey = fmt.Sprintf("file:%d", f.ID)
			}
			release, aerr := s.hlsSourceGate.acquire(r.Context(), gateKey)
			if aerr != nil {
				return aerr
			}
			defer release()
			if _, ok := s.readSubtitleChunkCache(cachePath); ok {
				return nil
			}
		}
		return m.Run(r.Context(), jobKey, func(jobCtx context.Context) error {
			if _, ok := s.readSubtitleChunkCache(cachePath); ok {
				return nil
			}
			chunkCtx, cancel := context.WithTimeout(jobCtx, 90*time.Second)
			defer cancel()
			args := []string{
				"-hide_banner", "-loglevel", "error", "-nostdin",
				"-ss", strconv.FormatInt(start, 10),
				"-i", input,
				"-t", strconv.FormatFloat(float64(span), 'f', 3, 64),
				"-map", fmt.Sprintf("0:s:%d", ordinal),
				"-c:s", "webvtt", "-f", "webvtt", "pipe:1",
			}
			raw, cerr := m.Capture(chunkCtx, args)
			if cerr != nil {
				return cerr
			}
			payload := subtitleChunkJSON{Start: float64(start), End: float64(start + span), Cues: parseWebVTTCues(string(raw), float64(start))}
			if payload.Cues == nil {
				payload.Cues = []subtitleCueJSON{}
			}
			data, jerr := json.Marshal(payload)
			if jerr != nil {
				return jerr
			}
			if err := os.MkdirAll(cacheDir, 0o755); err != nil {
				return err
			}
			tmp := cachePath + ".tmp"
			if err := os.WriteFile(tmp, data, 0o644); err != nil {
				return err
			}
			if err := os.Rename(tmp, cachePath); err != nil {
				_ = os.Remove(tmp)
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
	data, err := os.ReadFile(cachePath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(data)
}

func writeVTT(w http.ResponseWriter, data []byte) {
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("WEBVTT")) {
		// Ensure valid WebVTT header if ffmpeg output was empty/odd.
		data = append([]byte("WEBVTT\n\n"), data...)
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(data)
}

// runFFmpegCapture converts a subtitle source to WebVTT on stdout. When extra
// args are nil, the whole input (a sidecar subtitle file) is converted.
func (s *server) runFFmpegCapture(ctx context.Context, input string, extra []string) ([]byte, error) {
	ffmpeg := s.ffmpegPath()
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-i", input}
	if len(extra) > 0 {
		args = append(args, extra...)
	}
	args = append(args, "-f", "webvtt", "-")
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("subtitle conversion failed: %s", msg)
	}
	return stdout.Bytes(), nil
}
