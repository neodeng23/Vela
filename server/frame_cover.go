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

	"github.com/neodeng23/Vela/core/imageinfo"
	"github.com/neodeng23/Vela/core/model"
)

// 截帧封面 (frame cover): for works that still have no poster, grab one frame
// from a video file and install it as the work poster. It is a fallback — the
// image row carries source='frame' (not 'upload' / not scrape:*) so a later
// successful scrape replaces it (DeleteWorkScrapeImages also removes 'frame').
//
// Frame timing mirrors the Emby frame-grab workflow used before: 10% of the
// runtime with a 60s floor for videos over 10 minutes, else 30s in; ffmpeg's
// thumbnail=24 filter picks the most representative frame near that point.

const (
	frameCoverJobType       = "frame_cover"
	frameCoverMinBytes      = 20000
	frameCoverFFmpegTimeout = 5 * time.Minute
)

var (
	errFrameCoverRunning  = errors.New("frame cover job already running for this library")
	errFrameCoverHasCover = errors.New("work already has a cover")
)

type frameCoverJobProgress struct {
	Phase     string `json:"phase"`
	Total     int    `json:"total"`
	Done      int    `json:"done"`
	OK        int    `json:"ok"`
	Skipped   int    `json:"skipped"`
	Failed    int    `json:"failed"`
	CurrentID int64  `json:"current_id,omitempty"`
}

// frameCoverSeekSeconds is the seek position for the frame grab.
func frameCoverSeekSeconds(durationSec int64) int64 {
	if durationSec > 600 {
		if at := durationSec / 10; at > 60 {
			return at
		}
		return 60
	}
	return 30
}

// workHasPoster reports whether the work already has its own cover (a poster
// image row attached to this work).
func (s *server) workHasPoster(ctx context.Context, w model.Work) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx,
		`SELECT 1 FROM image i WHERE i.work_id = ? AND i.kind = 'poster' LIMIT 1`, w.ID).Scan(&one)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return false, err
}

// frameCoverFolderWorkIDs lists the works under a folder (any depth) that have
// a valid video file in the library and no cover yet.
func (s *server) frameCoverFolderWorkIDs(ctx context.Context, libID int64, folderPath string) ([]int64, error) {
	qry := `SELECT DISTINCT w.id FROM work w
JOIN media_file mf ON mf.work_id = w.id AND mf.library_id = ? AND mf.valid = 1 AND mf.file_kind = 'video'
WHERE NOT EXISTS (SELECT 1 FROM image i WHERE i.work_id = w.id AND i.kind = 'poster')`
	args := []any{libID}
	if folderPath != "" {
		prefix := folderPath + "/"
		qry += ` AND mf.relative_path >= ? AND mf.relative_path < ?`
		args = append(args, prefix, prefix+"\U0010FFFF")
	}
	qry += ` ORDER BY w.id`
	rows, err := s.db.QueryContext(ctx, qry, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *server) enqueueFrameCoverJob(ctx context.Context, libID int64, workIDs []int64) (int64, error) {
	libIDNull := sql.NullInt64{Int64: libID, Valid: libID > 0}
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	running, err := s.q.HasRunningJobForLibrary(ctx, model.HasRunningJobForLibraryParams{Type: frameCoverJobType, LibraryID: libIDNull})
	if err != nil {
		return 0, err
	}
	if running > 0 {
		return 0, errFrameCoverRunning
	}
	prog := frameCoverJobProgress{Phase: "starting", Total: len(workIDs)}
	detail, _ := json.Marshal(prog)
	now := model.Now()
	res, err := s.q.InsertJob(ctx, model.InsertJobParams{
		Type: frameCoverJobType, LibraryID: libIDNull, Status: "running", Progress: 0,
		Detail: nsStr(string(detail)), CreatedAt: now, StartedAt: nsStr(now),
	})
	if err != nil {
		return 0, err
	}
	jobID, _ := res.LastInsertId()
	go s.runFrameCoverJob(jobID, workIDs)
	return jobID, nil
}

func (s *server) runFrameCoverJob(jobID int64, workIDs []int64) {
	jr := s.startJob(jobID)
	ctx, done := jr.runner()
	defer done()
	prog := frameCoverJobProgress{Phase: "running", Total: len(workIDs)}
	publish := func(pct float64) {
		detail, _ := json.Marshal(prog)
		jr.touch()
		_, _ = s.q.UpdateJobProgress(ctx, model.UpdateJobProgressParams{
			Progress: pct, Detail: nsStr(string(detail)), ID: jobID,
		})
	}
	publish(0)
	for i, wid := range workIDs {
		if ctx.Err() != nil {
			prog.Phase = "canceled"
			prog.CurrentID = 0
			s.finishJob(jobID, ctx, prog, context.Canceled)
			return
		}
		err := s.frameCoverWork(ctx, jr, wid)
		switch {
		case err == nil:
			prog.OK++
		case errors.Is(err, errFrameCoverHasCover):
			prog.Skipped++
		default:
			prog.Failed++
			slog.Warn("frame cover failed", "work", wid, "err", err)
		}
		prog.Done = i + 1
		prog.CurrentID = wid
		pct := 0.0
		if prog.Total > 0 {
			pct = float64(prog.Done) / float64(prog.Total)
		}
		publish(pct)
	}
	prog.Phase = "done"
	prog.CurrentID = 0
	slog.Info("frame cover job done", "job", jobID, "total", prog.Total,
		"ok", prog.OK, "skipped", prog.Skipped, "failed", prog.Failed)
	s.finishJob(jobID, ctx, prog, nil)
}

// frameCoverWork captures one frame for the work and installs it as its poster.
func (s *server) frameCoverWork(ctx context.Context, jr *jobRunner, workID int64) error {
	w, err := s.q.GetWork(ctx, workID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("work not found")
	}
	if err != nil {
		return err
	}
	has, err := s.workHasPoster(ctx, w)
	if err != nil {
		return err
	}
	if has {
		return errFrameCoverHasCover
	}
	var fileID int64
	err = s.db.QueryRowContext(ctx,
		`SELECT id FROM media_file WHERE work_id = ? AND valid = 1 AND file_kind = 'video'
		 ORDER BY size_bytes DESC LIMIT 1`, workID).Scan(&fileID)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("no video file")
	}
	if err != nil {
		return err
	}
	f, err := s.q.GetMediaFile(ctx, fileID)
	if err != nil {
		return err
	}
	lib, err := s.q.GetLibrary(ctx, f.LibraryID)
	if err != nil {
		return err
	}
	dur := f.DurationSec.Int64
	if dur <= 0 {
		dur = w.DurationSec.Int64
	}
	data, err := s.grabVideoFrame(ctx, jr, s.mediaInput(f, lib), frameCoverSeekSeconds(dur))
	if err != nil {
		return err
	}
	return s.installFrameCoverImage(ctx, w.ID, data)
}

// grabVideoFrame runs ffmpeg to extract one representative frame and returns
// the jpeg bytes (validated: at least frameCoverMinBytes, real image).
func (s *server) grabVideoFrame(ctx context.Context, jr *jobRunner, input string, seekSec int64) ([]byte, error) {
	if s.dataDir == "" {
		return nil, errors.New("data dir unavailable")
	}
	tmpDir := filepath.Join(s.dataDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return nil, err
	}
	out := filepath.Join(tmpDir, fmt.Sprintf("frame_%d_%d.jpg", time.Now().UnixNano(), seekSec))
	defer os.Remove(out)
	fctx, cancel := context.WithTimeout(ctx, frameCoverFFmpegTimeout)
	defer cancel()
	args := []string{
		"-hide_banner", "-loglevel", "error", "-nostdin", "-y",
		"-ss", strconv.FormatInt(seekSec, 10),
		"-i", input,
		"-an", "-sn",
		"-vf", "thumbnail=24",
		"-frames:v", "1",
		"-f", "image2", "-update", "1",
		"-q:v", "3",
		out,
	}
	cmd := exec.CommandContext(fctx, s.ffmpegPath(), args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	// A large file on 115 can keep ffmpeg busy for minutes; touch the job
	// watchdog while it runs so the 120s stall guard does not kill the job.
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
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("ffmpeg frame: %w: %s", err, msg)
		}
		return nil, fmt.Errorf("ffmpeg frame: %w", err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	if len(data) < frameCoverMinBytes {
		return nil, fmt.Errorf("frame too small (%d bytes)", len(data))
	}
	if wpx, hpx, derr := imageinfo.Dimensions(data); derr != nil || wpx <= 0 || hpx <= 0 {
		return nil, errors.New("frame is not a valid image")
	}
	return data, nil
}

// installFrameCoverImage writes the frame under images/work_<id>/ and inserts
// it as a poster image row with source 'frame'.
func (s *server) installFrameCoverImage(ctx context.Context, workID int64, data []byte) error {
	wpx, hpx, err := imageinfo.Dimensions(data)
	if err != nil || wpx <= 0 || hpx <= 0 {
		return errors.New("invalid frame image")
	}
	rel := filepath.Join("images", fmt.Sprintf("work_%d", workID),
		fmt.Sprintf("frame_%d.jpg", time.Now().UnixNano()))
	abs := filepath.Join(s.dataDir, rel)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(abs, data, 0o644); err != nil {
		return err
	}
	_, err = s.q.InsertImage(ctx, model.InsertImageParams{
		Kind: "poster", WorkID: sql.NullInt64{Int64: workID, Valid: true},
		Path: rel, Width: sql.NullInt64{Int64: int64(wpx), Valid: true},
		Height: sql.NullInt64{Int64: int64(hpx), Valid: true},
		Source: sql.NullString{String: "frame", Valid: true}, CreatedAt: model.Now(),
	})
	return err
}

// handleFileFrameCover handles POST /api/files/{id}/frame-cover: 截帧 for the
// media file's work, only when that work still has no cover.
func (s *server) handleFileFrameCover(w http.ResponseWriter, r *http.Request) {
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
	if f.FileKind != "video" || !f.WorkID.Valid {
		writeError(w, http.StatusBadRequest, "not a video file")
		return
	}
	w0, err := s.q.GetWork(ctx, f.WorkID.Int64)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "work not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	has, err := s.workHasPoster(ctx, w0)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if has {
		writeJSON(w, http.StatusOK, map[string]any{"skipped": true, "total": 0, "reason": "该作品已有封面"})
		return
	}
	jobID, err := s.enqueueFrameCoverJob(ctx, f.LibraryID, []int64{w0.ID})
	if err != nil {
		if errors.Is(err, errFrameCoverRunning) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": jobID, "total": 1})
}

// handleFolderFrameCover handles POST /api/libraries/{id}/folders/frame-cover:
// 截帧 for every no-cover work under the folder (any depth).
func (s *server) handleFolderFrameCover(w http.ResponseWriter, r *http.Request) {
	libID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || libID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid library id")
		return
	}
	ctx := r.Context()
	if _, err := s.q.GetLibrary(ctx, libID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "library not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	path, ok := normalizeFolderPath(req.Path)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid folder path")
		return
	}
	ids, err := s.frameCoverFolderWorkIDs(ctx, libID, path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if len(ids) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"skipped": true, "total": 0, "reason": "这个文件夹里没有缺封面的媒体"})
		return
	}
	jobID, err := s.enqueueFrameCoverJob(ctx, libID, ids)
	if err != nil {
		if errors.Is(err, errFrameCoverRunning) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": jobID, "total": len(ids)})
}
