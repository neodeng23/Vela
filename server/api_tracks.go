package main

import (
	"bytes"
	"context"
	"database/sql"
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
	"github.com/neodeng23/Vela/core/transcode"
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
			// Embedded subtitle extraction runs ffmpeg over the whole video.
			// For 115-hosted files that would download the entire movie and
			// compete with HLS segment transcoding for the c=2 upstream link
			// (deadlocking playback), so 115 embedded subtitles are not
			// offered as convertible; sidecar subtitles still work.
			convertible := lib.Source != "115" && textSubtitleCodec(codec)
			item := subtitleTrackJSON{
				Key: key, Source: "embedded", Ordinal: subOrd, Index: st.Index,
				Codec: codec, Language: st.Language.String, Title: st.Title.String,
				Default: st.IsDefault != 0, Convertible: convertible,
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
	if lib.Source == "115" {
		writeError(w, http.StatusUnsupportedMediaType, "embedded subtitles on 115 are not supported; use a sidecar subtitle")
		return
	}
	if !textSubtitleCodec(codec) {
		writeError(w, http.StatusUnsupportedMediaType, "subtitle track is bitmap ("+codec+"), cannot convert to WebVTT")
		return
	}
	data, err := s.runFFmpegCapture(ctx, s.mediaInput(f, lib), []string{"-map", fmt.Sprintf("0:s:%d", ordinal)})
	if err != nil {
		writeError(w, http.StatusUnsupportedMediaType, err.Error())
		return
	}
	writeVTT(w, data)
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
	ffmpeg := transcode.NewManager("").FFmpegPath
	if s.trans != nil {
		ffmpeg = s.trans.FFmpegPath
	}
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
