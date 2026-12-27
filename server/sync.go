package main

import (
	"archive/tar"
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
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/model"
)

// ── Cross-machine data sync: export / merge-user-state / status / config / run ──
//
// The standalone (Windows) instance can pull the whole Vela dataset from the
// primary (Mac) backend once: every 115 library + its scanned files, works /
// persons / tags / images (files included), watch progress, folder covers and
// scrape cache. Machine-local things stay behind: the 115 cookie (setting
// table is emptied in the export; the target keeps its own), jobs (history is
// per machine), cache / logs / TLS / desktop.json (not in the archive).
// Local-storage libraries (source != 115) are dropped together with the works
// that only existed there — their paths are meaningless on the other machine.
//
// Export streams a plain tar (≈3 GB; LAN is fast enough, no compression):
//
//	manifest.json   syncManifest
//	vela.db         cleaned VACUUM INTO snapshot
//	images/...      image files referenced by the data
//	folder-covers/... custom folder cover files
//
// Pull downloads that tar to <dataDir>/tmp/sync-incoming.tar; the next server
// start applies it (see applyPendingSync) before opening the database, so the
// I/O-heavy swap happens with nothing else touching the DB.

const (
	syncArchiveManifest = "manifest.json"
	syncArchiveDB       = "vela.db"
	syncIncomingName    = "sync-incoming.tar"
	syncStageDirName    = "sync-stage"
)

type syncManifest struct {
	Version       string         `json:"version"`
	SchemaVersion int            `json:"schema_version"`
	CreatedAt     string         `json:"created_at"`
	Counts        map[string]int `json:"counts,omitempty"`
}

// syncCleanupSQL removes machine-local data from an export snapshot.
const syncCleanupSQL = `
DELETE FROM media_file WHERE library_id IN (SELECT id FROM library WHERE source <> '115');
DELETE FROM library WHERE source <> '115';
DELETE FROM setting;
DELETE FROM job;
DELETE FROM media_file WHERE work_id IN (
  SELECT id FROM work WHERE kind <> 'series' AND NOT EXISTS (
    SELECT 1 FROM media_file m WHERE m.work_id = work.id AND m.valid = 1));
DELETE FROM work WHERE kind <> 'series' AND NOT EXISTS (
  SELECT 1 FROM media_file m WHERE m.work_id = work.id AND m.valid = 1);
DELETE FROM work WHERE kind = 'series' AND NOT EXISTS (
  SELECT 1 FROM work e WHERE e.series_id = work.id);
`

func (s *server) handleSyncExport(w http.ResponseWriter, r *http.Request) {
	if s.dataDir == "" {
		writeError(w, http.StatusInternalServerError, "data dir unavailable")
		return
	}
	tmpDir := filepath.Join(s.dataDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	snap := filepath.Join(tmpDir, fmt.Sprintf("sync-export-%d.db", time.Now().UnixNano()))
	_ = os.Remove(snap)
	defer os.Remove(snap)
	escaped := strings.ReplaceAll(snap, "'", "''")
	if _, err := s.db.ExecContext(r.Context(), "VACUUM INTO '"+escaped+"'"); err != nil {
		writeError(w, http.StatusInternalServerError, "snapshot failed: "+err.Error())
		return
	}
	counts, err := cleanSyncSnapshot(snap)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "snapshot cleanup: "+err.Error())
		return
	}
	manJSON, _ := json.Marshal(syncManifest{
		Version:       version,
		SchemaVersion: model.LatestSchemaVersion(),
		CreatedAt:     model.Now(),
		Counts:        counts,
	})

	w.Header().Set("Content-Type", "application/x-tar")
	w.Header().Set("Content-Disposition", `attachment; filename="vela-sync.tar"`)
	tw := tar.NewWriter(w)
	if err := writeTarBytes(tw, syncArchiveManifest, manJSON); err != nil {
		slog.Warn("sync export stopped", "err", err)
		return
	}
	if err := writeTarFile(tw, snap, syncArchiveDB); err != nil {
		slog.Warn("sync export stopped", "err", err)
		return
	}
	for _, dir := range []string{"images", "folder-covers"} {
		if err := writeTarTree(tw, filepath.Join(s.dataDir, dir), dir); err != nil {
			slog.Warn("sync export stopped", "dir", dir, "err", err)
			return
		}
	}
	if err := tw.Close(); err != nil {
		slog.Warn("sync export close", "err", err)
	}
}

// syncState is machine-local sync configuration/status (dataDir/sync.json);
// it is deliberately not part of the exported DB snapshot so a pulled snapshot
// never wipes the backend address or the last-sync bookmark.
type syncState struct {
	BaseURL     string `json:"base_url,omitempty"`
	LastSyncAt  string `json:"last_sync_at,omitempty"`
	LastResult  string `json:"last_result,omitempty"`
	LastError   string `json:"last_error,omitempty"`
	LastBytes   int64  `json:"last_bytes,omitempty"`
	LastMergedP int    `json:"last_merged_progress,omitempty"`
	LastMergedW int    `json:"last_merged_work_state,omitempty"`
}

const syncStateFile = "sync.json"

type syncWorkKey struct {
	JavNumber string `json:"jav_number,omitempty"`
	TmdbID    string `json:"tmdb_id,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Title     string `json:"title,omitempty"`
	Year      int    `json:"year,omitempty"`
}

type syncProgressItem struct {
	Work        syncWorkKey `json:"work"`
	PositionSec int64       `json:"position_sec"`
	DurationSec int64       `json:"duration_sec"`
	Finished    bool        `json:"finished"`
	MediaCid    string      `json:"media_cid,omitempty"`
	MediaName   string      `json:"media_name,omitempty"`
	UpdatedAt   string      `json:"updated_at"`
}

type syncWorkStateItem struct {
	Work        syncWorkKey `json:"work"`
	IsFavorite  bool        `json:"is_favorite"`
	IsWatched   bool        `json:"is_watched"`
	UserRating  int         `json:"user_rating"`
	ClimaxCount int         `json:"climax_count"`
	UpdatedAt   string      `json:"updated_at"`
}

type syncMergeRequest struct {
	Progress  []syncProgressItem  `json:"progress"`
	WorkState []syncWorkStateItem `json:"work_state"`
}

type syncPullRequest struct {
	BaseURL string `json:"base_url"`
}

func (s *server) readSyncState() syncState {
	var st syncState
	if s.dataDir == "" {
		return st
	}
	b, err := os.ReadFile(filepath.Join(s.dataDir, syncStateFile))
	if err != nil {
		return syncState{}
	}
	_ = json.Unmarshal(b, &st)
	return st
}

func (s *server) writeSyncState(st syncState) error {
	if s.dataDir == "" {
		return errors.New("data dir unavailable")
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.dataDir, syncStateFile), b, 0o644)
}

func validateSyncBase(base string) (string, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" || !(strings.HasPrefix(base, "http://") || strings.HasPrefix(base, "https://")) {
		return "", errors.New("base_url 需以 http:// 或 https:// 开头")
	}
	return base, nil
}

func (s *server) handleSyncStatus(w http.ResponseWriter, r *http.Request) {
	st := s.readSyncState()
	writeJSON(w, http.StatusOK, map[string]any{
		"configured":             st.BaseURL != "",
		"base_url":               st.BaseURL,
		"last_sync_at":           st.LastSyncAt,
		"last_result":            st.LastResult,
		"last_error":             st.LastError,
		"last_bytes":             st.LastBytes,
		"last_merged_progress":   st.LastMergedP,
		"last_merged_work_state": st.LastMergedW,
		"running":                s.syncRunning.Load(),
	})
}

func (s *server) handleSyncConfig(w http.ResponseWriter, r *http.Request) {
	var req syncPullRequest
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	base, err := validateSyncBase(req.BaseURL)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	st := s.readSyncState()
	if st.BaseURL != base {
		// 换后端地址：旧书签不再适用，避免拿旧时间过滤新后端数据
		st.LastSyncAt = ""
	}
	st.BaseURL = base
	if err := s.writeSyncState(st); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "base_url": base})
}

// handleSyncMerge is called on the primary backend by a standalone instance:
// merge user-state rows (watch progress + work user dimensions) by natural work
// identity, keeping the newer updated_at per row.
func (s *server) handleSyncMerge(w http.ResponseWriter, r *http.Request) {
	var req syncMergeRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer tx.Rollback()
	var pUpd, wUpd, pSkip, wSkip, unmatched int
	for _, it := range req.Progress {
		if it.PositionSec < 0 || it.DurationSec < 0 || strings.TrimSpace(it.UpdatedAt) == "" {
			pSkip++
			continue
		}
		wid, err := resolveSyncWork(ctx, tx, it.Work)
		if err != nil {
			unmatched++
			continue
		}
		var cur string
		err = tx.QueryRowContext(ctx, `SELECT updated_at FROM play_progress WHERE work_id = ?`, wid).Scan(&cur)
		if err == nil && cur >= it.UpdatedAt {
			pSkip++
			continue
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		var mediaID sql.NullInt64
		if strings.TrimSpace(it.MediaCid) != "" {
			var mid int64
			if e := tx.QueryRowContext(ctx, `SELECT id FROM media_file WHERE work_id = ? AND cid = ? ORDER BY id LIMIT 1`, wid, it.MediaCid).Scan(&mid); e == nil {
				mediaID = sql.NullInt64{Int64: mid, Valid: true}
			}
		} else if strings.TrimSpace(it.MediaName) != "" {
			var mid int64
			if e := tx.QueryRowContext(ctx, `SELECT id FROM media_file WHERE work_id = ? AND file_name = ? ORDER BY id LIMIT 1`, wid, it.MediaName).Scan(&mid); e == nil {
				mediaID = sql.NullInt64{Int64: mid, Valid: true}
			}
		}
		var dur sql.NullInt64
		if it.DurationSec > 0 {
			dur = sql.NullInt64{Int64: it.DurationSec, Valid: true}
		}
		fin := int64(0)
		if it.Finished {
			fin = 1
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO play_progress (work_id, media_file_id, position_sec, duration_sec, finished, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(work_id) DO UPDATE SET
  media_file_id = COALESCE(excluded.media_file_id, play_progress.media_file_id),
  position_sec = excluded.position_sec,
  duration_sec = excluded.duration_sec,
  finished = excluded.finished,
  updated_at = excluded.updated_at`,
			wid, mediaID, it.PositionSec, dur, fin, it.UpdatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		pUpd++
	}
	for _, it := range req.WorkState {
		if strings.TrimSpace(it.UpdatedAt) == "" {
			wSkip++
			continue
		}
		if it.UserRating < 0 || it.UserRating > 5 || it.ClimaxCount < 0 {
			wSkip++
			continue
		}
		wid, err := resolveSyncWork(ctx, tx, it.Work)
		if err != nil {
			unmatched++
			continue
		}
		var cur string
		err = tx.QueryRowContext(ctx, `SELECT updated_at FROM work WHERE id = ?`, wid).Scan(&cur)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if cur >= it.UpdatedAt {
			wSkip++
			continue
		}
		var rating sql.NullInt64
		if it.UserRating > 0 {
			rating = sql.NullInt64{Int64: int64(it.UserRating), Valid: true}
		}
		var climax sql.NullInt64
		if it.ClimaxCount > 0 {
			climax = sql.NullInt64{Int64: int64(it.ClimaxCount), Valid: true}
		}
		fav, watched := int64(0), int64(0)
		if it.IsFavorite {
			fav = 1
		}
		if it.IsWatched {
			watched = 1
		}
		if _, err := tx.ExecContext(ctx, `
UPDATE work SET is_favorite = ?, is_watched = ?, user_rating = ?, climax_count = ?, updated_at = ?
WHERE id = ?`, fav, watched, rating, climax, it.UpdatedAt, wid); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		wUpd++
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "progress_updated": pUpd, "progress_skipped": pSkip,
		"work_state_updated": wUpd, "work_state_skipped": wSkip, "unmatched": unmatched,
	})
}

func resolveSyncWork(ctx context.Context, tx *sql.Tx, k syncWorkKey) (int64, error) {
	var id int64
	if v := strings.TrimSpace(k.JavNumber); v != "" {
		err := tx.QueryRowContext(ctx, `SELECT id FROM work WHERE jav_number = ?`, v).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	if v := strings.TrimSpace(k.TmdbID); v != "" {
		err := tx.QueryRowContext(ctx, `SELECT id FROM work WHERE tmdb_id = ?`, v).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	if v := strings.TrimSpace(k.Title); v != "" {
		err := tx.QueryRowContext(ctx, `SELECT id FROM work WHERE kind = ? AND title = ? AND COALESCE(year, 0) = ? ORDER BY id LIMIT 1`,
			k.Kind, v, k.Year).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
	}
	return 0, sql.ErrNoRows
}

// collectLocalUserState reads the standalone instance's user-state rows to push
// to the primary backend. With a last_sync bookmark only rows changed after it
// are included; on the first sync all progress and all non-default user dims go.
func (s *server) collectLocalUserState(since string) (syncMergeRequest, error) {
	var req syncMergeRequest
	pq := `SELECT p.position_sec, COALESCE(p.duration_sec, 0), p.finished, p.updated_at,
       COALESCE(w.jav_number, ''), COALESCE(w.tmdb_id, ''), w.kind, w.title, COALESCE(w.year, 0),
       COALESCE(mf.cid, ''), COALESCE(mf.file_name, '')
FROM play_progress p JOIN work w ON w.id = p.work_id
LEFT JOIN media_file mf ON mf.id = p.media_file_id`
	pArgs := []any{}
	if strings.TrimSpace(since) != "" {
		pq += ` WHERE p.updated_at > ?`
		pArgs = append(pArgs, since)
	}
	rows, err := s.db.Query(pq, pArgs...)
	if err != nil {
		return req, err
	}
	for rows.Next() {
		var it syncProgressItem
		var fin int64
		if err := rows.Scan(&it.PositionSec, &it.DurationSec, &fin, &it.UpdatedAt,
			&it.Work.JavNumber, &it.Work.TmdbID, &it.Work.Kind, &it.Work.Title, &it.Work.Year,
			&it.MediaCid, &it.MediaName); err != nil {
			rows.Close()
			return req, err
		}
		it.Finished = fin != 0
		req.Progress = append(req.Progress, it)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return req, err
	}
	rows.Close()

	wq := `SELECT COALESCE(jav_number, ''), COALESCE(tmdb_id, ''), kind, title, COALESCE(year, 0),
       is_favorite, is_watched, COALESCE(user_rating, 0), COALESCE(climax_count, 0), updated_at
FROM work`
	wArgs := []any{}
	if strings.TrimSpace(since) != "" {
		wq += ` WHERE updated_at > ?`
		wArgs = append(wArgs, since)
	} else {
		wq += ` WHERE is_favorite != 0 OR is_watched != 0 OR COALESCE(user_rating, 0) > 0 OR COALESCE(climax_count, 0) > 0`
	}
	wrows, err := s.db.Query(wq, wArgs...)
	if err != nil {
		return req, err
	}
	defer wrows.Close()
	for wrows.Next() {
		var it syncWorkStateItem
		var fav, watched int64
		if err := wrows.Scan(&it.Work.JavNumber, &it.Work.TmdbID, &it.Work.Kind, &it.Work.Title, &it.Work.Year,
			&fav, &watched, &it.UserRating, &it.ClimaxCount, &it.UpdatedAt); err != nil {
			return req, err
		}
		it.IsFavorite = fav != 0
		it.IsWatched = watched != 0
		req.WorkState = append(req.WorkState, it)
	}
	return req, wrows.Err()
}

func downloadSyncArchive(ctx context.Context, base, dst string) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return 0, err
	}
	part := dst + ".part"
	_ = os.Remove(part)
	ureq, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/sync/export", nil)
	if err != nil {
		return 0, fmt.Errorf("base_url 无效：%w", err)
	}
	resp, err := http.DefaultClient.Do(ureq)
	if err != nil {
		return 0, fmt.Errorf("拉取失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("后端返回 HTTP %d", resp.StatusCode)
	}
	f, err := os.Create(part)
	if err != nil {
		return 0, err
	}
	n, copyErr := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(part)
		return 0, fmt.Errorf("下载中断：%w", copyErr)
	}
	if closeErr != nil {
		_ = os.Remove(part)
		return 0, closeErr
	}
	if err := os.Rename(part, dst); err != nil {
		return 0, err
	}
	return n, nil
}

// runSync pushes local user-state to the primary backend, merges it there,
// then downloads the merged snapshot for the next local server start.
func (s *server) runSync(ctx context.Context, base string) (map[string]any, error) {
	startBookmark := model.Now()
	state := s.readSyncState()
	req, err := s.collectLocalUserState(state.LastSyncAt)
	if err != nil {
		return nil, fmt.Errorf("读取本机用户数据失败：%w", err)
	}
	// Never fail the pull because there is nothing to push.
	if len(req.Progress) > 0 || len(req.WorkState) > 0 {
		body, _ := json.Marshal(req)
		mreq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/sync/merge", bytes.NewReader(body))
		if err != nil {
			return nil, fmt.Errorf("base_url 无效：%w", err)
		}
		mreq.Header.Set("Content-Type", "application/json")
		mresp, err := (&http.Client{Timeout: 2 * time.Minute}).Do(mreq)
		if err != nil {
			return nil, fmt.Errorf("推送本机用户数据失败：%w", err)
		}
		mb, _ := io.ReadAll(io.LimitReader(mresp.Body, 1<<20))
		mresp.Body.Close()
		if mresp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("后端合并用户数据失败（HTTP %d）：%s", mresp.StatusCode, strings.TrimSpace(string(mb)))
		}
	}

	dst := filepath.Join(s.dataDir, "tmp", syncIncomingName)
	n, err := downloadSyncArchive(ctx, base, dst)
	if err != nil {
		return nil, err
	}
	state.BaseURL = base
	state.LastSyncAt = startBookmark
	state.LastResult = "ok"
	state.LastError = ""
	state.LastBytes = n
	if err := s.writeSyncState(state); err != nil {
		return nil, fmt.Errorf("保存同步状态失败：%w", err)
	}
	slog.Info("sync snapshot downloaded", "bytes", n)
	return map[string]any{
		"ok": true, "bytes": n, "restart_required": true,
		"pushed_progress": len(req.Progress), "pushed_work_state": len(req.WorkState),
	}, nil
}

func (s *server) handleSyncRun(w http.ResponseWriter, r *http.Request) {
	if !s.syncMu.TryLock() {
		writeError(w, http.StatusConflict, "同步进行中，请稍候")
		return
	}
	defer s.syncMu.Unlock()
	s.syncRunning.Store(true)
	defer s.syncRunning.Store(false)
	st := s.readSyncState()
	if st.BaseURL == "" {
		writeError(w, http.StatusBadRequest, "请先填写后端地址")
		return
	}
	res, err := s.runSync(r.Context(), st.BaseURL)
	if err != nil {
		st.LastResult = "error"
		st.LastError = err.Error()
		_ = s.writeSyncState(st)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	st.LastResult = "ok"
	st.LastError = ""
	writeJSON(w, http.StatusOK, res)
}

// cleanSyncSnapshot strips machine-local data from a VACUUM INTO snapshot and
// returns the row counts worth showing in the manifest.
func cleanSyncSnapshot(path string) (map[string]int, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(10000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(syncCleanupSQL); err != nil {
		return nil, err
	}
	counts := map[string]int{}
	tables := []string{"library", "work", "person", "tag", "image", "media_file", "play_progress"}
	for _, tbl := range tables {
		var n int
		if err := db.QueryRow("SELECT count(*) FROM " + tbl).Scan(&n); err != nil {
			return nil, err
		}
		counts[tbl] = n
	}
	return counts, nil
}

func writeTarBytes(tw *tar.Writer, name string, data []byte) error {
	hdr := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(data)), ModTime: time.Now()}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

func writeTarFile(tw *tar.Writer, srcPath, arcName string) error {
	st, err := os.Stat(srcPath)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return nil
	}
	hdr, err := tar.FileInfoHeader(st, "")
	if err != nil {
		return err
	}
	hdr.Name = path.Clean(filepath.ToSlash(arcName))
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(tw, f)
	return err
}

func writeTarTree(tw *tar.Writer, root, arcRoot string) error {
	if _, err := os.Stat(root); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return rerr
		}
		return writeTarFile(tw, p, path.Join(arcRoot, filepath.ToSlash(rel)))
	})
}

// applyPendingSync runs at server start before the database is opened: if a
// pulled snapshot is waiting, swap it in.
func applyPendingSync(dataDir string) {
	tarPath := filepath.Join(dataDir, "tmp", syncIncomingName)
	if _, err := os.Stat(tarPath); err != nil {
		return
	}
	slog.Info("applying pulled sync snapshot", "archive", tarPath)
	if err := importSyncArchive(dataDir, tarPath); err != nil {
		slog.Error("apply pulled sync snapshot failed; keeping existing data", "err", err)
		_ = os.Rename(tarPath, tarPath+".failed")
		return
	}
	_ = os.Remove(tarPath)
	slog.Info("pulled sync snapshot applied", "data", dataDir)
}

type settingRow struct {
	key, value, updatedAt string
}

func readSettingRows(dbPath string) ([]settingRow, error) {
	if _, err := os.Stat(dbPath); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=busy_timeout(10000)")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.Query(`SELECT key, value, updated_at FROM setting`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []settingRow
	for rows.Next() {
		var r settingRow
		if err := rows.Scan(&r.key, &r.value, &r.updatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func validateSyncSnapshot(path string) error {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(10000)")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var chk string
	if err := db.QueryRow("PRAGMA quick_check").Scan(&chk); err != nil {
		return err
	}
	if chk != "ok" {
		return fmt.Errorf("快照损坏：%s", chk)
	}
	var tables int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'work'`).Scan(&tables); err != nil {
		return err
	}
	if tables != 1 {
		return errors.New("快照缺少 work 表")
	}
	var maxVer sql.NullInt64
	if err := db.QueryRow(`SELECT MAX(version) FROM schema_migration`).Scan(&maxVer); err != nil {
		return fmt.Errorf("读取 schema_migration 失败：%w", err)
	}
	if !maxVer.Valid {
		return errors.New("快照没有 schema_migration 记录")
	}
	if int(maxVer.Int64) > model.LatestSchemaVersion() {
		return fmt.Errorf("快照 schema v%d 比本机程序（v%d）新，请先更新本机 Vela", maxVer.Int64, model.LatestSchemaVersion())
	}
	return nil
}

func extractTar(tarPath, dest string) error {
	f, err := os.Open(tarPath)
	if err != nil {
		return err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(strings.TrimPrefix(hdr.Name, "./"))
		if name == "." || name == "" {
			continue
		}
		if strings.HasPrefix(name, "../") || name == ".." || strings.HasPrefix(name, "/") {
			return fmt.Errorf("非法的归档路径 %q", hdr.Name)
		}
		target := filepath.Join(dest, filepath.FromSlash(name))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, tr); err != nil {
				out.Close()
				return err
			}
			if err := out.Close(); err != nil {
				return err
			}
		}
	}
}

// importSyncArchive applies a pulled snapshot to dataDir: backup the current
// database, replace vela.db / images / folder-covers, keep this machine's
// 115 cookie (setting) — everything else comes from the snapshot.
func importSyncArchive(dataDir, tarPath string) error {
	stage := filepath.Join(dataDir, "tmp", syncStageDirName)
	_ = os.RemoveAll(stage)
	if err := os.MkdirAll(stage, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := extractTar(tarPath, stage); err != nil {
		return fmt.Errorf("解包失败：%w", err)
	}
	snapDB := filepath.Join(stage, syncArchiveDB)
	if st, err := os.Stat(snapDB); err != nil || st.Size() == 0 {
		return errors.New("归档里没有 vela.db")
	}
	if err := validateSyncSnapshot(snapDB); err != nil {
		return err
	}

	dbPath := filepath.Join(dataDir, "vela.db")
	// Back up the current database before touching anything.
	backupDir := filepath.Join(dataDir, "backups", "db-pre-sync-"+time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return err
	}
	for _, name := range []string{"vela.db", "vela.db-wal", "vela.db-shm"} {
		src := filepath.Join(dataDir, name)
		if _, err := os.Stat(src); err == nil {
			if err := copyFile(src, filepath.Join(backupDir, name)); err != nil {
				return err
			}
		}
	}

	// Keep this machine's 115 login: the export carries no setting rows.
	rows, err := readSettingRows(dbPath)
	if err != nil {
		return err
	}
	var cookie *settingRow
	for i := range rows {
		if rows[i].key == setting115Cookie {
			cookie = &rows[i]
			break
		}
	}

	for _, name := range []string{"vela.db", "vela.db-wal", "vela.db-shm"} {
		_ = os.Remove(filepath.Join(dataDir, name))
	}
	if err := os.Rename(snapDB, dbPath); err != nil {
		return err
	}

	for _, dir := range []string{"images", "folder-covers"} {
		st := filepath.Join(stage, dir)
		if _, err := os.Stat(st); err != nil {
			continue
		}
		cur := filepath.Join(dataDir, dir)
		old := filepath.Join(stage, dir+"-old")
		movedOld := false
		if _, err := os.Stat(cur); err == nil {
			if err := os.Rename(cur, old); err != nil {
				return fmt.Errorf("轮换 %s 失败：%w", dir, err)
			}
			movedOld = true
		}
		if err := os.Rename(st, cur); err != nil {
			if movedOld {
				_ = os.Rename(old, cur)
			}
			return fmt.Errorf("替换 %s 失败：%w", dir, err)
		}
	}

	if cookie != nil {
		db, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)")
		if err != nil {
			return err
		}
		_, ierr := db.Exec(`INSERT OR REPLACE INTO setting (key, value, updated_at) VALUES (?, ?, ?)`,
			cookie.key, cookie.value, cookie.updatedAt)
		cerr := db.Close()
		if ierr != nil {
			return ierr
		}
		if cerr != nil {
			return cerr
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
