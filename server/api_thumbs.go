package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/model"
)

// 时间轴预览（进度条雪碧图）：详情页按钮由用户手动触发，job 串行生成；
// 有播放正在走流时暂停生成（播放优先），避免 ffmpeg 抢 NAS 带宽。
// 每格 30 秒（<20s 的短片 1 秒），最多 360 格（更长自动拉大间隔），
// 12 列 128×72/格，JPEG。
const (
	thumbIntervalSec = 30
	thumbMaxCount    = 360
	thumbTileW       = 128
	thumbTileH       = 72
	thumbMaxCols     = 12
	thumbChunkTiles  = 12 // 每个 chunk 生成一行（12 格），chunk 之间检查取消/播放
	thumbChunkQ      = "2"
	thumbFinalQ      = "8"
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
// one tile every 30s, at most 360 tiles (the interval stretches for longer
// videos so the whole runtime stays covered), 12 columns, 128x72 per tile.
// The tile count matches what ffmpeg's fps=1/<interval> filter emits
// (floor(duration/interval), at least one frame).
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
	if stretched := int((durationSec + int64(thumbMaxCount) - 1) / int64(thumbMaxCount)); stretched > interval {
		interval = stretched
	}
	count := int(durationSec) / interval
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

type thumbsJSON struct {
	Ready       bool   `json:"ready"`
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

// handleFileThumbs returns the seekbar-preview sprite geometry and whether the
// sprite is ready. It never generates anything — generation is an explicit
// user action (POST /api/files/{id}/thumbs).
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
	if f.DurationSec.Int64 <= 0 {
		writeError(w, http.StatusConflict, "duration unknown; probe the file first")
		return
	}
	l := computeThumbsLayout(f.DurationSec.Int64)
	out := thumbsJSON{
		DurationSec: l.DurationSec, IntervalSec: l.IntervalSec, Count: l.Count,
		Cols: l.Cols, Rows: l.Rows, TileWidth: l.TileWidth, TileHeight: l.TileHeight,
		Width: l.Width, Height: l.Height,
	}
	if thumbsReady(s.thumbsPath(f, l)) {
		out.Ready = true
		out.Src = fmt.Sprintf("/api/files/%d/thumbs.jpg?v=%d", f.ID, f.SizeBytes)
	}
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

var errThumbsRunning = errors.New("时间轴预览任务已在进行中")

type thumbsQueueItem struct {
	jobID  int64
	fileID int64
}

type thumbsJobProgress struct {
	Phase  string `json:"phase"`
	FileID int64  `json:"file_id"`
	Done   int    `json:"done"`
	Total  int    `json:"total"`
}

// handleFileThumbsGenerate handles POST /api/files/{id}/thumbs: the only way
// a thumbnail sprite is ever generated. Jobs run one at a time (FIFO) and
// pause while playback streaming is active.
func (s *server) handleFileThumbsGenerate(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid file id")
		return
	}
	ctx := r.Context()
	f, err := s.q.GetMediaFile(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && f.Valid == 0) {
		writeError(w, http.StatusNotFound, "media file not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if f.FileKind != "video" {
		writeError(w, http.StatusBadRequest, "not a video file")
		return
	}
	if f.DurationSec.Int64 <= 0 {
		writeError(w, http.StatusConflict, "duration unknown; probe the file first")
		return
	}
	lib, err := s.q.GetLibrary(ctx, f.LibraryID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if lib.Source == "115" {
		// Generating on 115 downloads the whole film and contends with
		// playback links — never allowed.
		writeError(w, http.StatusBadRequest, "115 库不支持生成时间轴预览")
		return
	}
	if s.dataDir == "" {
		writeError(w, http.StatusInternalServerError, "data dir unavailable")
		return
	}
	jobID, err := s.enqueueThumbsJob(ctx, f)
	if err != nil {
		if errors.Is(err, errThumbsRunning) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": jobID})
}

func (s *server) enqueueThumbsJob(ctx context.Context, f model.MediaFile) (int64, error) {
	l := computeThumbsLayout(f.DurationSec.Int64)
	s.thumbsMu.Lock()
	defer s.thumbsMu.Unlock()
	if s.thumbsActive == f.ID {
		return 0, errThumbsRunning
	}
	for _, it := range s.thumbsQueue {
		if it.fileID == f.ID {
			return 0, errThumbsRunning
		}
	}
	prog := thumbsJobProgress{Phase: "queued", FileID: f.ID, Total: l.Count}
	detail, _ := json.Marshal(prog)
	now := model.Now()
	res, err := s.q.InsertJob(ctx, model.InsertJobParams{
		Type: "thumbs", LibraryID: sql.NullInt64{Int64: f.LibraryID, Valid: true},
		Status: "queued", Progress: 0, Detail: nsStr(string(detail)),
		CreatedAt: now,
	})
	if err != nil {
		return 0, err
	}
	jobID, _ := res.LastInsertId()
	s.thumbsQueue = append(s.thumbsQueue, thumbsQueueItem{jobID: jobID, fileID: f.ID})
	if !s.thumbsBusy {
		s.thumbsBusy = true
		go s.runThumbsQueue()
	}
	return jobID, nil
}

// runThumbsQueue runs queued preview jobs one at a time (global concurrency 1).
func (s *server) runThumbsQueue() {
	for {
		s.thumbsMu.Lock()
		if len(s.thumbsQueue) == 0 {
			s.thumbsBusy = false
			s.thumbsActive = 0
			s.thumbsMu.Unlock()
			return
		}
		it := s.thumbsQueue[0]
		s.thumbsQueue = s.thumbsQueue[1:]
		s.thumbsActive = it.fileID
		s.thumbsMu.Unlock()
		s.runThumbsJob(it.jobID, it.fileID)
	}
}

func (s *server) runThumbsJob(jobID, fileID int64) {
	jr := s.startJob(jobID)
	ctx, done := jr.runner()
	defer done()

	_, _ = s.db.ExecContext(ctx, `UPDATE job SET started_at = ? WHERE id = ? AND started_at IS NULL`, model.Now(), jobID)

	f, err := s.q.GetMediaFile(ctx, fileID)
	if err == nil {
		l := computeThumbsLayout(f.DurationSec.Int64)
		prog := thumbsJobProgress{Phase: "running", FileID: fileID, Total: l.Count}
		publish := func() {
			detail, _ := json.Marshal(prog)
			pct := 0.0
			if prog.Total > 0 {
				pct = float64(prog.Done) / float64(prog.Total)
			}
			jr.touch()
			_, _ = s.q.UpdateJobProgress(ctx, model.UpdateJobProgressParams{
				Progress: pct, Detail: nsStr(string(detail)), ID: jobID,
			})
		}
		publish()
		chunks, err := s.buildThumbs(ctx, jr, f, l, &prog, publish)
		if err != nil {
			if ctx.Err() != nil {
				slog.Info("thumbs job canceled", "job", jobID, "file", fileID)
				s.finishJob(jobID, ctx, prog, err)
				return
			}
			slog.Warn("thumbs job failed", "job", jobID, "file", fileID, "err", err)
			s.finishJob(jobID, ctx, prog, err)
			return
		}
		defer func() {
			for _, p := range chunks {
				_ = os.Remove(p)
			}
		}()
		dst := s.thumbsPath(f, l)
		if err := s.composeThumbs(ctx, chunks, l, dst); err != nil {
			slog.Warn("thumbs job failed", "job", jobID, "file", fileID, "err", err)
			s.finishJob(jobID, ctx, prog, err)
			return
		}
		prog.Phase = "done"
		prog.Done = prog.Total
		publish()
		slog.Info("thumbs job done", "job", jobID, "file", fileID, "tiles", l.Count)
		s.finishJob(jobID, ctx, prog, nil)
		return
	}
	slog.Warn("thumbs job failed", "job", jobID, "file", fileID, "err", err)
	s.finishJob(jobID, ctx, thumbsJobProgress{Phase: "failed", FileID: fileID}, err)
}

// buildThumbs generates one contact-sheet row (12 tiles) at a time. Between
// chunks it yields to playback: while a /stream or /hls request is active the
// job waits (phase "waiting") so it never competes with the viewer for disk.
func (s *server) buildThumbs(ctx context.Context, jr *jobRunner, f model.MediaFile, l thumbsLayout, prog *thumbsJobProgress, publish func()) ([]string, error) {
	lib, err := s.q.GetLibrary(ctx, f.LibraryID)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(s.dataDir, "tmp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	var chunks []string
	cleanup := func() {
		for _, p := range chunks {
			_ = os.Remove(p)
		}
	}
	nChunks := (l.Count + thumbChunkTiles - 1) / thumbChunkTiles
	base := fmt.Sprintf("thumbs_f%d_%d", f.ID, time.Now().UnixNano())
	for c := 0; c < nChunks; c++ {
		if ctx.Err() != nil {
			cleanup()
			return nil, ctx.Err()
		}
		for s.playbackActive() {
			if prog.Phase != "waiting" {
				prog.Phase = "waiting"
				publish()
			}
			jr.touch()
			select {
			case <-ctx.Done():
				cleanup()
				return nil, ctx.Err()
			case <-time.After(2 * time.Second):
			}
		}
		if prog.Phase != "running" {
			prog.Phase = "running"
			publish()
		}
		out := filepath.Join(dir, fmt.Sprintf("%s_%02d.jpg", base, c))
		if err := s.thumbsChunk(ctx, jr, f, lib, l, c, out); err != nil {
			_ = os.Remove(out)
			cleanup()
			return nil, err
		}
		chunks = append(chunks, out)
		prog.Done = (c + 1) * thumbChunkTiles
		if prog.Done > l.Count {
			prog.Done = l.Count
		}
		publish()
	}
	return chunks, nil
}

// thumbsChunk runs ffmpeg for one row: keyframes only (skip_frame nokey),
// sampling every interval seconds, 12 tiles of 128x72 per row.
func (s *server) thumbsChunk(ctx context.Context, jr *jobRunner, f model.MediaFile, lib model.Library, l thumbsLayout, chunk int, out string) error {
	startSec := chunk * thumbChunkTiles * l.IntervalSec
	spanSec := thumbChunkTiles * l.IntervalSec
	vf := fmt.Sprintf("fps=1/%d,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2,tile=%dx1,format=yuvj420p",
		l.IntervalSec, thumbTileW, thumbTileH, thumbTileW, thumbTileH, thumbMaxCols)
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-ss", strconv.Itoa(startSec), "-t", strconv.Itoa(spanSec),
		"-skip_frame", "nokey", "-i", s.mediaInput(f, lib),
		"-vf", vf, "-frames:v", "1", "-q:v", thumbChunkQ, out}
	cmd := exec.CommandContext(ctx, s.ffmpegPath(), args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stopTouch := make(chan struct{})
	if jr != nil {
		go func() {
			t := time.NewTicker(30 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-t.C:
					jr.touch()
				case <-stopTouch:
					return
				}
			}
		}()
	}
	err := cmd.Run()
	close(stopTouch)
	if err != nil {
		return fmt.Errorf("thumbs chunk %d: %w: %s", chunk, err, strings.TrimSpace(stderr.String()))
	}
	if st, serr := os.Stat(out); serr != nil || st.Size() == 0 {
		return fmt.Errorf("thumbs chunk %d: empty output", chunk)
	}
	return nil
}

// composeThumbs stacks the row chunks into the final contact sheet and writes
// it atomically as JPEG (q8, same geometry the layout advertises).
func (s *server) composeThumbs(ctx context.Context, chunks []string, l thumbsLayout, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp.jpg"
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}
	for _, p := range chunks {
		args = append(args, "-i", p)
	}
	var fc string
	if len(chunks) == 1 {
		// Short video: cols may be < 12, crop the padded row to the layout width.
		fc = fmt.Sprintf("[0:v]crop=%d:%d:0:0,format=yuvj420p", l.Width, l.Height)
	} else {
		var b strings.Builder
		for i := range chunks {
			fmt.Fprintf(&b, "[%d:v]", i)
		}
		fmt.Fprintf(&b, "vstack=inputs=%d,format=yuvj420p", len(chunks))
		fc = b.String()
	}
	args = append(args, "-filter_complex", fc, "-frames:v", "1", "-q:v", thumbFinalQ, tmp)
	cmd := exec.CommandContext(ctx, s.ffmpegPath(), args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("compose thumbs: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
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
