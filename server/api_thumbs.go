package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/transcode"
)

const (
	thumbIntervalSec = 10
	thumbMaxCount    = 720
	thumbTileW       = 160
	thumbTileH       = 90
	thumbMaxCols     = 12
)

type thumbsLayout struct {
	DurationSec int64
	IntervalSec int
	Count       int
	Cols        int
	Rows        int
	TileWidth   int
	TileHeight  int
	Width       int
	Height      int
}

// computeThumbsLayout picks one contact-sheet geometry for a media duration:
// one tile every 10s, at most 720 tiles, 12 columns, 160x90 per tile.
func computeThumbsLayout(durationSec int64) thumbsLayout {
	if durationSec <= 0 {
		durationSec = 1
	}
	interval := thumbIntervalSec
	if durationSec < 20 {
		// ffmpeg's fps filter emits nothing for durations shorter than its
		// sampling interval, so short clips sample one frame per second.
		interval = 1
	}
	count := int((durationSec + int64(interval) - 1) / int64(interval))
	if count < 1 {
		count = 1
	}
	if count > thumbMaxCount {
		count = thumbMaxCount
	}
	cols := thumbMaxCols
	if count < cols {
		cols = count
	}
	rows := (count + cols - 1) / cols
	return thumbsLayout{
		DurationSec: durationSec, IntervalSec: interval, Count: count,
		Cols: cols, Rows: rows, TileWidth: thumbTileW, TileHeight: thumbTileH,
		Width: cols * thumbTileW, Height: rows * thumbTileH,
	}
}

type thumbState struct {
	Generating bool
	Err        string
}

type thumbsJSON struct {
	Ready       bool   `json:"ready"`
	Generating  bool   `json:"generating"`
	Error       string `json:"error,omitempty"`
	DurationSec int64  `json:"duration_sec"`
	IntervalSec int    `json:"interval_sec"`
	Count       int    `json:"count"`
	Cols        int    `json:"cols"`
	Rows        int    `json:"rows"`
	TileWidth   int    `json:"tile_width"`
	TileHeight  int    `json:"tile_height"`
	Width       int    `json:"width"`
	Height      int    `json:"height"`
	Src         string `json:"src,omitempty"`
}

func (s *server) thumbsPath(f model.MediaFile, l thumbsLayout) string {
	return filepath.Join(s.dataDir, "cache", "thumbs",
		fmt.Sprintf("f%d_%d_%dx%d_i%d.jpg", f.ID, f.SizeBytes, l.Cols, l.Rows, l.IntervalSec))
}

func thumbsReady(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Size() > 0
}

// handleFileThumbs returns the seekbar-preview sprite geometry. With
// ?generate=1 it lazily starts generation on first hover.
func (s *server) handleFileThumbs(w http.ResponseWriter, r *http.Request) {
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
	if f.DurationSec.Int64 <= 0 {
		writeError(w, http.StatusConflict, "duration unknown; probe the file first")
		return
	}
	l := computeThumbsLayout(f.DurationSec.Int64)
	path := s.thumbsPath(f, l)
	out := thumbsJSON{
		DurationSec: l.DurationSec, IntervalSec: l.IntervalSec, Count: l.Count,
		Cols: l.Cols, Rows: l.Rows, TileWidth: l.TileWidth, TileHeight: l.TileHeight,
		Width: l.Width, Height: l.Height,
	}
	if thumbsReady(path) {
		out.Ready = true
		out.Src = fmt.Sprintf("/api/files/%d/thumbs.jpg?v=%d", f.ID, f.SizeBytes)
		writeJSON(w, http.StatusOK, out)
		return
	}
	if r.URL.Query().Get("generate") == "1" {
		// Thumbnail sprite generation reads the entire video with ffmpeg. On
		// 115 that downloads the whole movie and would contend with HLS
		// segment transcoding for the same c=2 link, so cloud libraries only
		// serve an already-cached sprite.
		if lib.Source == "115" {
			writeJSON(w, http.StatusOK, out)
			return
		}
		if s.dataDir == "" {
			writeError(w, http.StatusInternalServerError, "data dir unavailable")
			return
		}
		s.thumbMu.Lock()
		if s.thumbs == nil {
			s.thumbs = map[int64]*thumbState{}
		}
		st := s.thumbs[f.ID]
		if st == nil {
			st = &thumbState{}
			s.thumbs[f.ID] = st
		}
		if !st.Generating {
			st.Generating = true
			st.Err = ""
			go func() {
				err := s.generateThumbs(f, lib, l, path)
				s.thumbMu.Lock()
				defer s.thumbMu.Unlock()
				if cur := s.thumbs[f.ID]; cur != nil {
					cur.Generating = false
					if err != nil {
						cur.Err = err.Error()
					}
				}
				if err != nil {
					_ = os.Remove(path + ".tmp.jpg")
				}
			}()
		}
		out.Generating = true
		out.Error = st.Err
		s.thumbMu.Unlock()
		writeJSON(w, http.StatusOK, out)
		return
	}
	s.thumbMu.Lock()
	if st := s.thumbs[f.ID]; st != nil {
		out.Generating = st.Generating
		out.Error = st.Err
	}
	s.thumbMu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

// handleFileThumbsImage serves the generated contact sheet (404 until ready).
func (s *server) handleFileThumbsImage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid file id")
		return
	}
	f, err := s.q.GetMediaFile(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && f.Valid == 0) || f.DurationSec.Int64 <= 0 {
		writeError(w, http.StatusNotFound, "thumbnail sprite not ready")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	l := computeThumbsLayout(f.DurationSec.Int64)
	path := s.thumbsPath(f, l)
	file, err := os.Open(path)
	if err != nil {
		writeError(w, http.StatusNotFound, "thumbnail sprite not ready")
		return
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil || st.Size() == 0 {
		writeError(w, http.StatusNotFound, "thumbnail sprite not ready")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeContent(w, r, filepath.Base(path), st.ModTime(), file)
}

func (s *server) generateThumbs(f model.MediaFile, lib model.Library, l thumbsLayout, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp.jpg"
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	ffmpeg := transcode.NewManager("").FFmpegPath
	if s.trans != nil {
		ffmpeg = s.trans.FFmpegPath
	}
	vf := fmt.Sprintf("fps=1/%d,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,tile=%dx%d,format=yuvj420p",
		l.IntervalSec, l.TileWidth, l.TileHeight, l.TileWidth, l.TileHeight, l.Cols, l.Rows)
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-i", s.mediaInput(f, lib), "-vf", vf, "-frames:v", "1", "-q:v", "5", tmp}
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("generate thumbs: %w: %s", err, stderr.String())
	}
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	prunePlaybackCache(s.dataDir, playbackCacheMaxBytes)
	return nil
}

// json helpers used by the scheduler/library patch (kept local to avoid
// importing encoding/json twice across files).
type jsonRaw = json.RawMessage

func jsonUnmarshalString(raw string, v any) error { return json.Unmarshal([]byte(raw), v) }
func jsonUnmarshalBytes(raw []byte, v any) error  { return json.Unmarshal(raw, v) }
func jsonDecodeBody(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
}
