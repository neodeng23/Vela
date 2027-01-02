package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/c115"
	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/mp4check"
)

// Play-check state values stored in media_file.play_check.
const (
	playCheckUnchecked = ""
	playCheckChecking  = "checking"
	playCheckOK        = "ok"
	playCheckBad       = "bad"
	playCheckError     = "error"

	// playCheckStaleAfter: a "checking" row older than this is treated as
	// unchecked (the server restarted or the job died mid-flight).
	playCheckStaleAfter = 2 * time.Minute

	// playCheckConcurrency caps simultaneous file checks server-wide.
	playCheckConcurrency = 2
)

// playCheckTimeout bounds one file's check. It covers waiting for a relayGate
// slot too: playing the same file already holds the per-pickcode slots (2), and
// a check that waited 45s for one needs time left for the reads themselves
// (var so tests can shrink it).
var playCheckTimeout = 90 * time.Second

// playCheckIssue is one stored finding (one element of play_check_detail).
type playCheckIssue struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

// playCheckFields is the work-level play-check state in API payloads.
type playCheckFields struct {
	PlayCheck       string           `json:"play_check"`
	PlayCheckDetail []playCheckIssue `json:"play_check_detail"`
	PlayCheckedAt   string           `json:"play_checked_at"`
	// Live progress while PlayCheck == "checking": how many MP4 targets have
	// settled, how many there are, and the stage the in-flight file is in.
	PlayCheckStage string `json:"play_check_stage,omitempty"`
	PlayCheckDone  int    `json:"play_check_done"`
	PlayCheckTotal int    `json:"play_check_total"`
}

func isMP4File(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".m4v":
		return true
	}
	return false
}

// playCheckTargets returns the files a play check covers: valid video files
// with an MP4 extension. Other containers (mkv/avi/...) are not checked.
func playCheckTargets(files []model.MediaFile) []model.MediaFile {
	var out []model.MediaFile
	for _, f := range files {
		if f.Valid != 0 && f.FileKind == "video" && isMP4File(f.FileName) {
			out = append(out, f)
		}
	}
	return out
}

func playCheckExpired(at string, now time.Time) bool {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return true
	}
	return now.Sub(t) > playCheckStaleAfter
}

func parsePlayCheckDetail(raw string) []playCheckIssue {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []playCheckIssue{}
	}
	var out []playCheckIssue
	if err := json.Unmarshal([]byte(raw), &out); err == nil {
		if out == nil {
			out = []playCheckIssue{}
		}
		return out
	}
	return []playCheckIssue{{Code: "detail", Text: raw}}
}

// aggregatePlayCheck folds the per-file states into the work-level state:
// bad beats checking beats error beats ok; anything unchecked leaves it empty.
func aggregatePlayCheck(files []model.MediaFile, now time.Time) playCheckFields {
	out := playCheckFields{PlayCheckDetail: []playCheckIssue{}}
	targets := playCheckTargets(files)
	if len(targets) == 0 {
		return out
	}
	var badFile, errFile *model.MediaFile
	anyChecking, anyError := false, false
	allOK := true
	for i := range targets {
		f := &targets[i]
		st := f.PlayCheck
		if st == playCheckChecking && playCheckExpired(f.PlayCheckedAt, now) {
			st = playCheckUnchecked
		}
		if st != playCheckOK {
			allOK = false
		}
		switch st {
		case playCheckBad:
			if badFile == nil {
				badFile = f
			}
		case playCheckChecking:
			anyChecking = true
		case playCheckError:
			anyError = true
			if errFile == nil {
				errFile = f
			}
		}
		if f.PlayCheckedAt > out.PlayCheckedAt {
			out.PlayCheckedAt = f.PlayCheckedAt
		}
	}
	switch {
	case badFile != nil:
		out.PlayCheck = playCheckBad
		out.PlayCheckDetail = parsePlayCheckDetail(badFile.PlayCheckDetail)
	case anyChecking:
		out.PlayCheck = playCheckChecking
	case anyError:
		out.PlayCheck = playCheckError
		out.PlayCheckDetail = parsePlayCheckDetail(errFile.PlayCheckDetail)
	case allOK:
		out.PlayCheck = playCheckOK
	}
	return out
}

// playCheckResponse folds per-file states and, while a check is running, adds
// the live progress: how many MP4 targets settled and the in-flight file's
// stage (kept in memory by runPlayCheck; survives only this process).
func (s *server) playCheckResponse(files []model.MediaFile, now time.Time) playCheckFields {
	out := aggregatePlayCheck(files, now)
	if out.PlayCheck != playCheckChecking {
		return out
	}
	targets := playCheckTargets(files)
	out.PlayCheckTotal = len(targets)
	for i := range targets {
		switch targets[i].PlayCheck {
		case playCheckOK, playCheckBad, playCheckError:
			out.PlayCheckDone++
		}
	}
	for i := range targets {
		if targets[i].PlayCheck == playCheckChecking {
			if st, ok := s.playCheckStages.Load(targets[i].ID); ok {
				out.PlayCheckStage, _ = st.(string)
			}
			break
		}
	}
	return out
}

// setPlayCheckStage records the live stage text of one in-flight file check.
func (s *server) setPlayCheckStage(fileID int64, stage string) {
	s.playCheckStages.Store(fileID, stage)
}

// handleGetPlayCheck implements GET /api/works/{id}/play-check: only the
// three play-check fields (the UI polls this while a check is running).
func (s *server) handleGetPlayCheck(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid work id")
		return
	}
	ctx := r.Context()
	if _, err := s.q.GetWork(ctx, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "work not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	files, err := s.q.ListMediaFilesByWork(ctx, sql.NullInt64{Int64: id, Valid: true})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.playCheckResponse(files, time.Now().UTC()))
}

// handleStartPlayCheck implements POST /api/works/{id}/play-check: mark the
// work's MP4 files as checking and run the checks in the background. Calling
// it while a check is already running just returns the current state.
func (s *server) handleStartPlayCheck(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid work id")
		return
	}
	ctx := r.Context()
	if _, err := s.q.GetWork(ctx, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "work not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	files, err := s.q.ListMediaFilesByWork(ctx, sql.NullInt64{Int64: id, Valid: true})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	targets := playCheckTargets(files)
	if len(targets) == 0 {
		writeError(w, http.StatusBadRequest, "仅支持 MP4 体检")
		return
	}
	now := time.Now().UTC()
	for _, f := range targets {
		if f.PlayCheck == playCheckChecking && !playCheckExpired(f.PlayCheckedAt, now) {
			writeJSON(w, http.StatusAccepted, s.playCheckResponse(files, now))
			return
		}
	}
	startedAt := now.Format(time.RFC3339)
	ids := make([]int64, 0, len(targets))
	for i := range targets {
		if err := s.q.SetMediaFilePlayCheck(ctx, model.SetMediaFilePlayCheckParams{
			PlayCheck:       playCheckChecking,
			PlayCheckDetail: "",
			PlayCheckedAt:   startedAt,
			ID:              targets[i].ID,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		targets[i].PlayCheck = playCheckChecking
		targets[i].PlayCheckDetail = ""
		targets[i].PlayCheckedAt = startedAt
		ids = append(ids, targets[i].ID)
	}
	s.startPlayCheck(ids, startedAt)
	writeJSON(w, http.StatusAccepted, s.playCheckResponse(targets, now))
}

// startPlayCheck runs the checks for ids in the background, one file at a
// time per work, at most playCheckConcurrency files at once server-wide.
func (s *server) startPlayCheck(ids []int64, startedAt string) {
	go func() {
		defer func() { _ = recover() }()
		for _, fid := range ids {
			s.playCheckSem <- struct{}{}
			status, detail := s.checkPlayFile(fid)
			<-s.playCheckSem
			s.finishPlayCheck(fid, startedAt, status, detail)
		}
	}()
}

// finishPlayCheck stores the result unless the row moved on (re-checked,
// deleted or invalidated meanwhile).
func (s *server) finishPlayCheck(fileID int64, startedAt, status, detail string) {
	defer s.playCheckStages.Delete(fileID)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	f, err := s.q.GetMediaFile(ctx, fileID)
	if err != nil || f.Valid == 0 {
		return
	}
	if f.PlayCheck != playCheckChecking || f.PlayCheckedAt != startedAt {
		return
	}
	_ = s.q.SetMediaFilePlayCheck(ctx, model.SetMediaFilePlayCheckParams{
		PlayCheck:       status,
		PlayCheckDetail: detail,
		PlayCheckedAt:   time.Now().UTC().Format(time.RFC3339),
		ID:              fileID,
	})
}

func playCheckErrorDetail(text string) string {
	b, _ := json.Marshal([]playCheckIssue{{Code: "error", Text: text}})
	return string(b)
}

// checkPlayFile reads one file's MP4 index and returns (status, detailJSON).
// The work runs in a goroutine bounded by playCheckTimeout: local file reads
// (os.Open / ReadAt on a stalled network mount) ignore context cancellation,
// so a wedged read must not hold the caller — a playCheckSem slot — forever.
func (s *server) checkPlayFile(fileID int64) (status, detail string) {
	return checkWithTimeout(func(ctx context.Context) (string, string) {
		return s.runPlayCheck(ctx, fileID)
	})
}

// checkWithTimeout runs fn and gives up after playCheckTimeout. The goroutine
// is abandoned on timeout (a blocked local read cannot be interrupted).
func checkWithTimeout(fn func(ctx context.Context) (string, string)) (status, detail string) {
	ctx, cancel := context.WithTimeout(context.Background(), playCheckTimeout)
	defer cancel()
	type outcome struct{ status, detail string }
	done := make(chan outcome, 1)
	go func() {
		st, dt := fn(ctx)
		done <- outcome{st, dt}
	}()
	select {
	case r := <-done:
		return r.status, r.detail
	case <-ctx.Done():
		// fn may have finished right as the timer fired; prefer its result.
		select {
		case r := <-done:
			return r.status, r.detail
		default:
			return playCheckError, playCheckErrorDetail("检查超时（" + playCheckTimeout.String() + "）")
		}
	}
}

// runPlayCheck does the actual work. ctx bounds network reads (115); local
// reads may outlive it (see checkPlayFile).
func (s *server) runPlayCheck(ctx context.Context, fileID int64) (status, detail string) {
	f, err := s.q.GetMediaFile(ctx, fileID)
	if err != nil {
		return playCheckError, playCheckErrorDetail("读取文件信息失败：" + err.Error())
	}
	lib, err := s.q.GetLibrary(ctx, f.LibraryID)
	if err != nil {
		return playCheckError, playCheckErrorDetail("读取媒体库失败：" + err.Error())
	}
	var rr mp4check.RangeReader
	switch lib.Source {
	case "local":
		full := filepath.Join(lib.RootPath.String, filepath.FromSlash(f.RelativePath))
		file, err := os.Open(full)
		if err != nil {
			return playCheckError, playCheckErrorDetail("打不开本地文件：" + err.Error())
		}
		defer func() { _ = file.Close() }()
		rr = localRangeReader{f: file}
		s.setPlayCheckStage(fileID, "读取 MP4 索引")
	case "115":
		pli := s.playback115()
		if pli == nil {
			return playCheckError, playCheckErrorDetail("115 未配置")
		}
		pickcode := f.Pickcode.String
		if pickcode == "" {
			return playCheckError, playCheckErrorDetail("文件没有 115 pickcode")
		}
		// 检测期间占 relayGate 一个槽：单 pickcode 上游连接 ≤2 的红线不破。
		s.setPlayCheckStage(fileID, "等待读取通道")
		release, err := s.relayGate.acquire(ctx, pickcode)
		if err != nil {
			return playCheckError, playCheckErrorDetail("等待读取通道失败")
		}
		defer release()
		s.setPlayCheckStage(fileID, "获取 115 直链")
		d, err := pli.DirectURL(ctx, pickcode)
		if err != nil {
			return playCheckError, playCheckErrorDetail("获取 115 直链失败：" + err.Error())
		}
		rr = &range115Reader{ctx: ctx, s: s, pli: pli, pickcode: pickcode, d: d}
		s.setPlayCheckStage(fileID, "读取 MP4 索引")
	default:
		return playCheckError, playCheckErrorDetail("不支持的媒体库来源：" + lib.Source)
	}
	issues := mp4check.Check(f.SizeBytes, rr)
	if ctx.Err() != nil {
		// A read cut short by the timeout surfaces inside Check as an
		// unreadable moov; report it as a timeout error, not a bad file.
		return playCheckError, playCheckErrorDetail("检查超时")
	}
	if len(issues) == 0 {
		return playCheckOK, ""
	}
	b, err := json.Marshal(issues)
	if err != nil {
		return playCheckError, playCheckErrorDetail(err.Error())
	}
	return playCheckBad, string(b)
}

// localRangeReader adapts an *os.File to mp4check.RangeReader.
type localRangeReader struct{ f *os.File }

func (r localRangeReader) ReadRange(off, n int64) ([]byte, error) {
	if n <= 0 {
		return nil, nil
	}
	buf := make([]byte, n)
	got, err := r.f.ReadAt(buf, off)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if int64(got) < n {
		return nil, fmt.Errorf("读取不完整（%d/%d）", got, n)
	}
	return buf, nil
}

// range115Reader reads byte ranges through the 115 direct URL (same channel
// the playback relay uses: fresh connection per slice, re-resolve on 401/403).
type range115Reader struct {
	ctx      context.Context
	s        *server
	pli      directURLer
	pickcode string
	d        *c115.DirectURL
}

func (r *range115Reader) ReadRange(off, n int64) ([]byte, error) {
	if n <= 0 {
		return nil, nil
	}
	resp, cancel, d, err := r.s.open115Slice(r.ctx, r.pli, r.pickcode, r.d, off, off+n-1)
	if err != nil {
		return nil, err
	}
	defer cancel()
	defer resp.Body.Close()
	r.d = d
	buf := make([]byte, n)
	if _, err := io.ReadFull(resp.Body, buf); err != nil {
		return nil, err
	}
	return buf, nil
}
