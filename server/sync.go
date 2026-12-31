package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/neodeng23/Vela/core/model"
)

// ── Cross-machine data sync: export / merge-user-state / status / config / run ──
//
// The standalone (Windows) instance can pull the whole Vela dataset from the
// primary (Mac) backend once: every 115 library + its scanned files, works /
// persons / tags / image originals (fetched incrementally by sha1, see
// below), watch progress, folder covers and scrape cache. Machine-local
// things stay behind: the 115 cookie (setting table is emptied in the
// export; the target keeps its own), jobs (history is per machine), cache /
// logs / TLS / desktop.json (not in the archive).
// Local-storage libraries (source != 115) are dropped together with the works
// that only existed there — their paths are meaningless on the other machine.
//
// Export streams a small tar (content-defined database delta + custom folder
// covers only):
//
//	manifest.json     syncManifest (images list + ordered db chunks + sha256)
//	db-chunks/<hash> only chunks missing from the puller's baseline snapshot
//	folder-covers/... custom folder cover files
//
// The cleaned VACUUM INTO snapshot is cut into content-defined chunks and the
// puller sends the chunk hashes it already has; the archive omits those
// chunks. The puller rebuilds the full database from its baseline file plus
// the downloaded chunks and verifies size + sha256.
//
// Original images are NOT in the archive. The puller diffs the manifest
// against the previous one it kept and fetches only new/changed originals via
// POST /api/sync/images (a tar of just those files). Without a previous
// manifest (first sync after upgrading) it verifies the local originals by
// size + sha1 first, so an existing images/ tree is not downloaded again.
// Derived images (thumbs / mid) are machine-local: the snapshot clears
// thumb_path/mid_path and the target regenerates them lazily on first view.
//
// A run can be paused, resumed or canceled while in flight (syncRunControl).
// It stages the snapshot as <dataDir>/tmp/sync-pull.tar and only renames it to
// <dataDir>/tmp/sync-incoming.tar once every image is in place; the next
// server start applies it (see applyPendingSync) before opening the database,
// so the I/O-heavy swap happens with nothing else touching the DB. A failed,
// canceled or interrupted run therefore never leaves an applicable snapshot.

const (
	syncArchiveManifest = "manifest.json"
	syncArchiveDB       = "vela.db"
	syncIncomingName    = "sync-incoming.tar"
	syncPullWorkName    = "sync-pull.tar"
	syncStageDirName    = "sync-stage"
	syncImagesDir       = "images"
	syncManifestPrev    = "sync-manifest.json"
	syncHashCacheName   = "sync-hash-cache.json"
	syncImagesBatchMax  = 2000
)

type syncManifest struct {
	Version       string           `json:"version"`
	SchemaVersion int              `json:"schema_version"`
	CreatedAt     string           `json:"created_at"`
	Counts        map[string]int   `json:"counts,omitempty"`
	Images        []syncImageEntry `json:"images"`
	DBSize        int64            `json:"db_size"`
	DBSHA256      string           `json:"db_sha256"`
	DBChunks      []syncDBChunk    `json:"db_chunks"`
}

// syncExportRequest carries the chunk hashes the puller already has in its
// baseline snapshot; the primary omits those chunks from the export archive.
type syncExportRequest struct {
	Chunks []string `json:"chunks"`
}

// syncImageEntry identifies one original image file on the primary backend.
type syncImageEntry struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
	SHA1 string `json:"sha1"`
}

// syncHashCache remembers the sha1 of already-hashed originals keyed by
// path; an entry is reused only while size and mtime are unchanged.
type syncHashCache struct {
	Files map[string]syncHashCacheEntry `json:"files"`
}

type syncHashCacheEntry struct {
	Size    int64  `json:"size"`
	ModTime int64  `json:"mtime"`
	SHA1    string `json:"sha1"`
}

// syncCleanupSQL removes machine-local data from an export snapshot.
// thumb_path/mid_path point at lazily generated derivatives that are not part
// of the archive; leaving them set would make the target serve 404s until
// the image rows are touched.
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
UPDATE image SET thumb_path = NULL, mid_path = NULL;
`

func (s *server) handleSyncExport(w http.ResponseWriter, r *http.Request) {
	if s.dataDir == "" {
		writeError(w, http.StatusInternalServerError, "data dir unavailable")
		return
	}
	var req syncExportRequest
	if r.Body != nil {
		body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		if len(bytes.TrimSpace(body)) > 0 {
			if err := json.Unmarshal(body, &req); err != nil {
				writeError(w, http.StatusBadRequest, "invalid JSON body")
				return
			}
		}
	}
	known := make(map[string]struct{}, len(req.Chunks))
	for _, h := range req.Chunks {
		if validSyncChunkHash(h) {
			known[h] = struct{}{}
		}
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
	// Only originals still referenced by the cleaned snapshot are listed;
	// images of dropped local-only works stay behind on this machine.
	images, err := s.syncImageManifest(snap)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "image manifest: "+err.Error())
		return
	}
	chunks, offsets, dbSHA, dbSize, err := syncSnapshotChunks(snap)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "snapshot chunks: "+err.Error())
		return
	}
	manJSON, _ := json.Marshal(syncManifest{
		Version:       version,
		SchemaVersion: model.LatestSchemaVersion(),
		CreatedAt:     model.Now(),
		Counts:        counts,
		Images:        images,
		DBSize:        dbSize,
		DBSHA256:      dbSHA,
		DBChunks:      chunks,
	})

	// Build the archive in tmp first so the response has an exact
	// Content-Length: the puller uses it to show download progress. Errors
	// while building can still be reported as a normal HTTP error.
	archive := filepath.Join(tmpDir, fmt.Sprintf("sync-export-%d.tar", time.Now().UnixNano()))
	_ = os.Remove(archive)
	defer os.Remove(archive)
	af, err := os.Create(archive)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	tw := tar.NewWriter(af)
	if err := writeTarBytes(tw, syncArchiveManifest, manJSON); err != nil {
		_ = af.Close()
		writeError(w, http.StatusInternalServerError, "export manifest: "+err.Error())
		return
	}
	// Omit chunks the puller already has; dedupe repeated chunk contents
	// (same hash can appear several times in the snapshot).
	firstMissing := map[string]struct{}{}
	var missing []int
	for i, ch := range chunks {
		if _, have := known[ch.Hash]; have {
			continue
		}
		if _, seen := firstMissing[ch.Hash]; seen {
			continue
		}
		firstMissing[ch.Hash] = struct{}{}
		missing = append(missing, i)
	}
	if len(missing) > 0 {
		sf, err := os.Open(snap)
		if err != nil {
			_ = af.Close()
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		buf := make([]byte, syncChunkMax)
		for _, i := range missing {
			ch := chunks[i]
			data := buf[:ch.Len]
			if _, err := sf.ReadAt(data, offsets[i]); err != nil {
				sf.Close()
				_ = af.Close()
				writeError(w, http.StatusInternalServerError, "export chunk: "+err.Error())
				return
			}
			if err := writeTarBytes(tw, syncDBChunkPrefix+ch.Hash, data); err != nil {
				sf.Close()
				_ = af.Close()
				writeError(w, http.StatusInternalServerError, "export chunk: "+err.Error())
				return
			}
		}
		sf.Close()
	}
	if err := writeTarTree(tw, filepath.Join(s.dataDir, "folder-covers"), "folder-covers"); err != nil {
		_ = af.Close()
		writeError(w, http.StatusInternalServerError, "export folder covers: "+err.Error())
		return
	}
	if err := tw.Close(); err != nil {
		_ = af.Close()
		writeError(w, http.StatusInternalServerError, "export close: "+err.Error())
		return
	}
	if err := af.Close(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	f, err := os.Open(archive)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/x-tar")
	w.Header().Set("Content-Disposition", `attachment; filename="vela-sync.tar"`)
	w.Header().Set("Content-Length", fmt.Sprintf("%d", st.Size()))
	if _, err := io.Copy(w, f); err != nil {
		slog.Warn("sync export stopped", "err", err)
	}
}

// syncImageManifest lists every original referenced by the cleaned snapshot
// (image.path only; thumbs/mid are derivatives) with size + sha1, reusing
// cached hashes while size and mtime are unchanged.
func (s *server) syncImageManifest(snap string) ([]syncImageEntry, error) {
	sdb, err := sql.Open("sqlite", "file:"+snap+"?_pragma=busy_timeout(10000)")
	if err != nil {
		return nil, err
	}
	defer sdb.Close()
	sdb.SetMaxOpenConns(1)
	// DISTINCT: the image table may hold two rows pointing at one file
	// (same poster twice for a work); the manifest is keyed by path.
	rows, err := sdb.Query(`SELECT DISTINCT path FROM image ORDER BY path`)
	if err != nil {
		return nil, err
	}
	var paths []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return nil, err
		}
		paths = append(paths, p)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	cache := s.readSyncHashCache()
	changed := false
	// Non-nil even when empty: the puller treats a null images list as an
	// old primary backend.
	out := make([]syncImageEntry, 0, len(paths))
	for _, p := range paths {
		// Same containment rule as handleImage: a dirty path must not make
		// us stat/hash a file outside dataDir.
		full := filepath.Join(s.dataDir, filepath.FromSlash(p))
		if !pathWithin(s.dataDir, full) {
			slog.Warn("sync image manifest: path outside data dir skipped", "path", p)
			continue
		}
		st, err := os.Stat(full)
		if err != nil || !st.Mode().IsRegular() {
			// Listed anyway (size 0, no hash) so the puller never treats a
			// broken reference as "already present".
			out = append(out, syncImageEntry{Path: p})
			continue
		}
		// Nanosecond mtime: a re-scrape within the same second with the
		// same size would otherwise keep the stale hash.
		mt := st.ModTime().UnixNano()
		if c, ok := cache.Files[p]; ok && c.Size == st.Size() && c.ModTime == mt && c.SHA1 != "" {
			out = append(out, syncImageEntry{Path: p, Size: st.Size(), SHA1: c.SHA1})
			continue
		}
		h, err := hashFileSHA1(full)
		if err != nil {
			return nil, fmt.Errorf("hash %s: %w", p, err)
		}
		if cache.Files == nil {
			cache.Files = map[string]syncHashCacheEntry{}
		}
		cache.Files[p] = syncHashCacheEntry{Size: st.Size(), ModTime: mt, SHA1: h}
		changed = true
		out = append(out, syncImageEntry{Path: p, Size: st.Size(), SHA1: h})
	}
	if changed {
		if err := s.writeSyncHashCache(cache); err != nil {
			slog.Warn("sync hash cache write", "err", err)
		}
	}
	// Drop cache entries for files that no longer exist.
	if len(cache.Files) > len(paths)+1000 {
		live := make(map[string]syncHashCacheEntry, len(paths))
		for _, e := range out {
			if c, ok := cache.Files[e.Path]; ok {
				live[e.Path] = c
			}
		}
		_ = s.writeSyncHashCache(syncHashCache{Files: live})
	}
	return out, nil
}

func (s *server) syncHashCachePath() string {
	return filepath.Join(s.dataDir, "tmp", syncHashCacheName)
}

func (s *server) readSyncHashCache() syncHashCache {
	var c syncHashCache
	b, err := os.ReadFile(s.syncHashCachePath())
	if err != nil {
		return c
	}
	_ = json.Unmarshal(b, &c)
	return c
}

func (s *server) writeSyncHashCache(c syncHashCache) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return writeFileAtomic(s.syncHashCachePath(), b)
}

// writeFileAtomic writes via a temp file + rename so a concurrent reader
// never sees a half-written JSON (a torn cache would be parsed as empty and
// cost a full re-hash). The temp name is unique per call, so two writers do
// not clobber each other's temp file.
func writeFileAtomic(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmpName)
		return errors.Join(werr, cerr)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// hashFileSHA1 streams a file through sha1 (posters are a few hundred KB;
// nothing is held in memory).
func hashFileSHA1(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// handleSyncImages streams a tar of the requested original images. Body:
// {"paths":["images/work_1/poster.jpg", ...]} (at most syncImagesBatchMax).
// Unknown paths are skipped silently — the puller works off the manifest it
// was just given, so a missing file means it vanished between export and
// fetch and will show up again on the next sync.
func (s *server) handleSyncImages(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(req.Paths) == 0 {
		writeError(w, http.StatusBadRequest, "paths is empty")
		return
	}
	if len(req.Paths) > syncImagesBatchMax {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("too many paths (max %d)", syncImagesBatchMax))
		return
	}
	w.Header().Set("Content-Type", "application/x-tar")
	tw := tar.NewWriter(w)
	for _, p := range req.Paths {
		rel, ok := syncSafeImageRel(p)
		if !ok {
			continue
		}
		full := filepath.Join(s.dataDir, rel)
		if root := s.dataDir; root == "" || !strings.HasPrefix(filepath.Clean(full), filepath.Clean(root)+string(os.PathSeparator)) {
			continue
		}
		if err := writeTarFile(tw, full, filepath.ToSlash(rel)); err != nil {
			slog.Warn("sync images stopped", "path", p, "err", err)
			return
		}
	}
	if err := tw.Close(); err != nil {
		slog.Warn("sync images close", "err", err)
	}
}

// syncSafeImageRel accepts only slash-separated file paths under images/.
func syncSafeImageRel(p string) (string, bool) {
	p = strings.TrimSpace(p)
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "..") {
		return "", false
	}
	clean := filepath.Clean(filepath.FromSlash(p))
	if !strings.HasPrefix(filepath.ToSlash(clean)+"/", syncImagesDir+"/") || path.Ext(clean) == "" {
		return "", false
	}
	return clean, true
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
	LastImages  int    `json:"last_images,omitempty"`
	LastMergedP int    `json:"last_merged_progress,omitempty"`
	LastMergedW int    `json:"last_merged_work_state,omitempty"`
}

// syncProgressState is the in-memory progress of the sync running on this
// machine, exposed by GET /api/sync/status for the desktop progress bar.
// Phase is one of pushing, preparing, downloading_db, checking_images,
// downloading_images or saving; done/total are bytes for the current phase
// (total 0 means unknown), and images_done/images_total count originals
// checked (checking_images) or fetched (downloading_images).
type syncProgressState struct {
	Phase       string `json:"phase,omitempty"`
	Done        int64  `json:"done,omitempty"`
	Total       int64  `json:"total,omitempty"`
	ImagesDone  int    `json:"images_done,omitempty"`
	ImagesTotal int    `json:"images_total,omitempty"`
}

func (s *server) setSyncProgress(p syncProgressState) {
	s.syncProgMu.Lock()
	s.syncProg = p
	s.syncProgMu.Unlock()
}

func (s *server) getSyncProgress() syncProgressState {
	s.syncProgMu.Lock()
	defer s.syncProgMu.Unlock()
	return s.syncProg
}

// errSyncCanceled marks a run stopped by POST /api/sync/cancel (or by the
// client going away). It is not a failure: the run leaves sync.json and the
// pending snapshot untouched.
var errSyncCanceled = errors.New("同步已取消")

// syncRunControl pauses, resumes or cancels the single in-flight sync run.
// The run stays one blocking HTTP request; pause parks it between download
// units, resume wakes it and cancel closes its context so blocking I/O stops.
// Once committing is set the run is past the last cancel point: cancelRun
// refuses and reports false so callers never get a canceled reply for a run
// that still commits sync.json and the incoming snapshot.
type syncRunControl struct {
	mu         sync.Mutex
	paused     bool
	canceled   bool
	committing bool
	cancel     context.CancelFunc
	wake       chan struct{}
}

func newSyncRunControl(cancel context.CancelFunc) *syncRunControl {
	return &syncRunControl{cancel: cancel, wake: make(chan struct{}, 1)}
}

func (c *syncRunControl) signal() {
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *syncRunControl) pause() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.canceled || c.committing {
		return false
	}
	c.paused = true
	return true
}

func (c *syncRunControl) resume() {
	c.mu.Lock()
	c.paused = false
	c.mu.Unlock()
	c.signal()
}

func (c *syncRunControl) cancelRun() bool {
	c.mu.Lock()
	if c.committing {
		c.mu.Unlock()
		return false
	}
	c.canceled = true
	c.paused = false
	cancel := c.cancel
	c.mu.Unlock()
	c.signal()
	if cancel != nil {
		cancel()
	}
	return true
}

func (c *syncRunControl) isPaused() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.paused
}

func (c *syncRunControl) isCanceled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.canceled
}

// wait parks the run while paused. It returns errSyncCanceled once the run
// was canceled and otherwise nil when the run may proceed.
func (c *syncRunControl) wait(ctx context.Context) error {
	for {
		c.mu.Lock()
		canceled, paused := c.canceled, c.paused
		c.mu.Unlock()
		if canceled {
			return errSyncCanceled
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !paused {
			return nil
		}
		select {
		case <-ctx.Done():
		case <-c.wake:
		}
	}
}

// setSyncControl updates syncCtl and syncRunning together under syncCtlMu so
// no reader ever observes a mismatched (pointer, running) pair.
func (s *server) setSyncControl(c *syncRunControl) {
	s.syncCtlMu.Lock()
	s.syncCtl = c
	s.syncRunning = c != nil
	s.syncCtlMu.Unlock()
}

func (s *server) isSyncRunning() bool {
	s.syncCtlMu.Lock()
	defer s.syncCtlMu.Unlock()
	return s.syncRunning
}

// Lock order for sync controls is always syncCtlMu -> syncRunControl.mu; the
// control methods never call back into s.*. Holding syncCtlMu across the check
// and the dispatch makes pause/cancel atomic with respect to run switches.
func (s *server) pauseSync() bool {
	s.syncCtlMu.Lock()
	defer s.syncCtlMu.Unlock()
	if s.syncCtl == nil || !s.syncRunning {
		return false
	}
	return s.syncCtl.pause()
}

func (s *server) resumeSync() {
	s.syncCtlMu.Lock()
	ctl, running := s.syncCtl, s.syncRunning
	s.syncCtlMu.Unlock()
	if ctl != nil && running {
		ctl.resume()
	}
}

func (s *server) cancelSync() bool {
	s.syncCtlMu.Lock()
	defer s.syncCtlMu.Unlock()
	if s.syncCtl == nil || !s.syncRunning {
		return false
	}
	return s.syncCtl.cancelRun()
}

func (s *server) syncPaused() bool {
	s.syncCtlMu.Lock()
	c, running := s.syncCtl, s.syncRunning
	s.syncCtlMu.Unlock()
	if c != nil && running {
		return c.isPaused()
	}
	return false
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
	Scrapable   *bool       `json:"scrapable,omitempty"` // nil = older client, leave unchanged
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
	prog := s.getSyncProgress()
	writeJSON(w, http.StatusOK, map[string]any{
		"configured":             st.BaseURL != "",
		"base_url":               st.BaseURL,
		"last_sync_at":           st.LastSyncAt,
		"last_result":            st.LastResult,
		"last_error":             st.LastError,
		"last_bytes":             st.LastBytes,
		"last_images":            st.LastImages,
		"last_merged_progress":   st.LastMergedP,
		"last_merged_work_state": st.LastMergedW,
		"running":                s.isSyncRunning(),
		"paused":                 s.syncPaused(),
		"phase":                  prog.Phase,
		"done":                   prog.Done,
		"total":                  prog.Total,
		"images_done":            prog.ImagesDone,
		"images_total":           prog.ImagesTotal,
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
		var scrapable any
		if it.Scrapable != nil {
			if *it.Scrapable {
				scrapable = int64(1)
			} else {
				scrapable = int64(0)
			}
		}
		if _, err := tx.ExecContext(ctx, `
UPDATE work SET is_favorite = ?, is_watched = ?, user_rating = ?, climax_count = ?, scrapable = COALESCE(?, scrapable), updated_at = ?
WHERE id = ?`, fav, watched, rating, climax, scrapable, it.UpdatedAt, wid); err != nil {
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
       is_favorite, is_watched, COALESCE(user_rating, 0), COALESCE(climax_count, 0), scrapable, updated_at
FROM work`
	wArgs := []any{}
	if strings.TrimSpace(since) != "" {
		wq += ` WHERE updated_at > ?`
		wArgs = append(wArgs, since)
	} else {
		wq += ` WHERE is_favorite != 0 OR is_watched != 0 OR COALESCE(user_rating, 0) > 0 OR COALESCE(climax_count, 0) > 0 OR scrapable = 0`
	}
	wrows, err := s.db.Query(wq, wArgs...)
	if err != nil {
		return req, err
	}
	defer wrows.Close()
	for wrows.Next() {
		var it syncWorkStateItem
		var fav, watched, scrapable int64
		if err := wrows.Scan(&it.Work.JavNumber, &it.Work.TmdbID, &it.Work.Kind, &it.Work.Title, &it.Work.Year,
			&fav, &watched, &it.UserRating, &it.ClimaxCount, &scrapable, &it.UpdatedAt); err != nil {
			return req, err
		}
		it.IsFavorite = fav != 0
		it.IsWatched = watched != 0
		sc := scrapable != 0
		it.Scrapable = &sc
		req.WorkState = append(req.WorkState, it)
	}
	return req, wrows.Err()
}

func (s *server) downloadSyncArchive(ctx context.Context, base, dst string, ctl *syncRunControl, known []string) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return 0, err
	}
	part := dst + ".part"
	_ = os.Remove(part)
	s.setSyncProgress(syncProgressState{Phase: "preparing"})
	body, err := json.Marshal(syncExportRequest{Chunks: known})
	if err != nil {
		return 0, err
	}
	ureq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/sync/export", bytes.NewReader(body))
	if err != nil {
		return 0, fmt.Errorf("base_url 无效：%w", err)
	}
	ureq.Header.Set("Content-Type", "application/json")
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
	total := resp.ContentLength
	if total < 0 {
		total = 0
	}
	s.setSyncProgress(syncProgressState{Phase: "downloading_db", Total: total})
	buf := make([]byte, 256*1024)
	var n int64
	var copyErr error
	for {
		if werr := ctl.wait(ctx); werr != nil {
			copyErr = werr
			break
		}
		nr, rerr := resp.Body.Read(buf)
		if nr > 0 {
			if _, werr := f.Write(buf[:nr]); werr != nil {
				copyErr = werr
				break
			}
			n += int64(nr)
			s.setSyncProgress(syncProgressState{Phase: "downloading_db", Done: n, Total: total})
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			copyErr = rerr
			break
		}
	}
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

// quoteSQLiteIdent quotes a table/column identifier for the comparison SQL.
func quoteSQLiteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// syncDBsEquivalent compares two SQLite files by table/column sets and row
// contents (both directions of EXCEPT). Both inputs are expected to be cleaned
// snapshots from the same schema; any structural difference reports "changed".
func syncDBsEquivalent(localPath, snapPath string) (bool, error) {
	db, err := sql.Open("sqlite", "file:"+localPath+"?_pragma=busy_timeout(10000)")
	if err != nil {
		return false, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	escapedSnap := strings.ReplaceAll(snapPath, "'", "''")
	if _, err := db.Exec("ATTACH DATABASE '" + escapedSnap + "' AS snap"); err != nil {
		return false, err
	}
	listTables := func(schema string) ([]string, error) {
		rows, err := db.Query("SELECT name FROM " + schema + ".sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name")
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				return nil, err
			}
			out = append(out, name)
		}
		return out, rows.Err()
	}
	listCols := func(schema, table string) ([]string, error) {
		rows, err := db.Query("PRAGMA " + schema + ".table_info(" + quoteSQLiteIdent(table) + ")")
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var cid int
			var name, typ string
			var notnull, pk int
			var dflt sql.NullString
			if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
				return nil, err
			}
			out = append(out, name)
		}
		return out, rows.Err()
	}
	mainTables, err := listTables("main")
	if err != nil {
		return false, err
	}
	snapTables, err := listTables("snap")
	if err != nil {
		return false, err
	}
	if len(mainTables) != len(snapTables) {
		return false, nil
	}
	for i := range mainTables {
		if mainTables[i] != snapTables[i] {
			return false, nil
		}
	}
	for _, table := range mainTables {
		mainCols, err := listCols("main", table)
		if err != nil {
			return false, err
		}
		snapCols, err := listCols("snap", table)
		if err != nil {
			return false, err
		}
		if len(mainCols) != len(snapCols) {
			return false, nil
		}
		for i := range mainCols {
			if mainCols[i] != snapCols[i] {
				return false, nil
			}
		}
		qt := quoteSQLiteIdent(table)
		var diff int
		q := "SELECT EXISTS(SELECT * FROM main." + qt + " EXCEPT SELECT * FROM snap." + qt + ")"
		if err := db.QueryRow(q).Scan(&diff); err != nil {
			return false, err
		}
		if diff != 0 {
			return false, nil
		}
		q = "SELECT EXISTS(SELECT * FROM snap." + qt + " EXCEPT SELECT * FROM main." + qt + ")"
		if err := db.QueryRow(q).Scan(&diff); err != nil {
			return false, err
		}
		if diff != 0 {
			return false, nil
		}
	}
	return true, nil
}

// syncSnapshotMatchesLocal checks whether applying [rebuiltPath] would change
// the local database at all. It cleans a snapshot of the current local DB the
// same way the primary cleans its export (dropping machine-local rows/derived
// image paths), then compares table contents in both directions.
func (s *server) syncSnapshotMatchesLocal(ctx context.Context, dataDir, rebuiltPath string) (bool, error) {
	tmp := filepath.Join(dataDir, "tmp", "sync-local-check.db")
	_ = os.Remove(tmp)
	defer os.Remove(tmp)
	escaped := strings.ReplaceAll(tmp, "'", "''")
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO '"+escaped+"'"); err != nil {
		return false, err
	}
	if _, err := cleanSyncSnapshot(tmp); err != nil {
		return false, err
	}
	return syncDBsEquivalent(tmp, rebuiltPath)
}

// runSync pushes local user-state to the primary backend, merges it there,
// then downloads the merged snapshot for the next local server start. The
// archive and the images are staged first: tmp/sync-incoming.tar only appears
// once every image is in place, so a failed, canceled or interrupted run can
// never be applied as a half-synced snapshot at the next start.
func (s *server) runSync(ctx context.Context, base string, ctl *syncRunControl) (map[string]any, error) {
	if err := ctl.wait(ctx); err != nil {
		return nil, err
	}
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

	if err := ctl.wait(ctx); err != nil {
		return nil, err
	}
	tmpDir := filepath.Join(s.dataDir, "tmp")
	work := filepath.Join(tmpDir, syncPullWorkName)
	final := filepath.Join(tmpDir, syncIncomingName)
	// A new run supersedes any snapshot left from an earlier run: remove it up
	// front so a failed or canceled run never leaves an older tar to be applied
	// on restart alongside images already merged by this run. sync.json and
	// sync-manifest.json bookmarks are only advanced by the commit section.
	_ = os.Remove(final)
	_ = os.Remove(work)
	_ = os.Remove(work + ".part")
	_ = os.Remove(final + ".failed")
	if stale, err := filepath.Glob(filepath.Join(tmpDir, "sync-chunks-*.bin")); err == nil {
		for _, f := range stale {
			_ = os.Remove(f)
		}
	}
	s.cleanStaleSyncPartFiles()
	baselinePath := filepath.Join(s.dataDir, syncBaselineName)
	known := s.syncBaselineChunks()
	rebuilt := filepath.Join(tmpDir, "sync-rebuilt.db")
	_ = os.Remove(rebuilt)
	cleanup := func() {
		_ = os.Remove(work)
		_ = os.Remove(work + ".part")
		_ = os.Remove(rebuilt)
		_ = os.Remove(final + ".part")
	}
	type pullResult struct {
		bytes int64
		man   syncManifest
		stats syncDBReconstructStats
	}
	downloadAndRebuild := func(keys []string, useBaseline bool) (pullResult, error, bool) {
		var res pullResult
		n, derr := s.downloadSyncArchive(ctx, base, work, ctl, keys)
		if derr != nil {
			return res, derr, false
		}
		man, merr := readSyncManifestFromArchive(work)
		if merr != nil {
			return res, merr, false
		}
		baseForChunks := ""
		if useBaseline {
			baseForChunks = baselinePath
		}
		stats, rerr := reconstructSyncDB(work, rebuilt, baseForChunks, man)
		if rerr != nil {
			return res, rerr, true
		}
		if verr := validateSyncSnapshot(rebuilt); verr != nil {
			return res, verr, true
		}
		return pullResult{bytes: n, man: man, stats: stats}, nil, false
	}
	pulled, err, badBase := downloadAndRebuild(known, len(known) > 0)
	if err != nil && badBase && len(known) > 0 && ctx.Err() == nil {
		// A missing/corrupt baseline can make the reconstructed snapshot fail
		// verification; retry once with no baseline so the server sends every
		// chunk. The running DB and baseline file are still untouched here.
		slog.Warn("incremental sync database failed; retrying full snapshot", "err", err)
		_ = os.Remove(work)
		_ = os.Remove(work + ".part")
		_ = os.Remove(rebuilt)
		if werr := ctl.wait(ctx); werr != nil {
			cleanup()
			return nil, werr
		}
		pulled, err, _ = downloadAndRebuild(nil, false)
	}
	if err != nil {
		cleanup()
		return nil, err
	}
	n := pulled.bytes
	manifest := pulled.man
	dbStats := pulled.stats
	if err := ctl.wait(ctx); err != nil {
		cleanup()
		return nil, err
	}
	imgCount, imgBytes, err := s.pullSyncImages(ctx, base, manifest, ctl)
	if err != nil {
		cleanup()
		return nil, err
	}
	if err := ctl.wait(ctx); err != nil {
		cleanup()
		return nil, err
	}
	// Skip the restart when the pulled snapshot is semantically identical to
	// this machine's current data (e.g. a sync that only pushed local progress
	// or found no remote changes). Compare before entering the commit lock; a
	// comparison failure falls through to the normal apply/restart path.
	unchanged := false
	if match, merr := s.syncSnapshotMatchesLocal(ctx, s.dataDir, rebuilt); merr != nil {
		slog.Warn("sync snapshot compare failed; applying snapshot", "err", merr)
	} else {
		unchanged = match
	}
	if unchanged {
		ctl.mu.Lock()
		wasCanceled, ctxErr := ctl.canceled, ctx.Err()
		if wasCanceled || ctxErr != nil {
			ctl.mu.Unlock()
			cleanup()
			if wasCanceled {
				return nil, errSyncCanceled
			}
			return nil, ctxErr
		}
		ctl.committing = true
		ctl.paused = false
		ctl.mu.Unlock()
		ctl.signal()
		s.setSyncProgress(syncProgressState{Phase: "saving"})
		// Keep the manifest/baseline bookkeeping in step with the primary even
		// though the local DB is already equivalent and needs no apply.
		if err := s.writePrevSyncManifest(manifest); err != nil {
			cleanup()
			return nil, fmt.Errorf("保存同步清单失败：%w", err)
		}
		basePath := filepath.Join(s.dataDir, syncBaselineName)
		if err := copyFile(rebuilt, basePath+".tmp"); err != nil {
			cleanup()
			return nil, fmt.Errorf("保存同步基线失败：%w", err)
		}
		if err := os.Rename(basePath+".tmp", basePath); err != nil {
			cleanup()
			return nil, fmt.Errorf("保存同步基线失败：%w", err)
		}
		cleanup()
		state.BaseURL = base
		state.LastSyncAt = startBookmark
		state.LastResult = "ok"
		state.LastError = ""
		state.LastBytes = n + imgBytes
		state.LastImages = imgCount
		if err := s.writeSyncState(state); err != nil {
			return nil, fmt.Errorf("保存同步状态失败：%w", err)
		}
		slog.Info("sync snapshot unchanged; skipping local restart", "bytes", n,
			"db_chunks_total", dbStats.TotalChunks, "db_chunks_fetched", dbStats.DownloadedChunks,
			"images", imgCount)
		return map[string]any{
			"ok": true, "bytes": n + imgBytes, "restart_required": false, "unchanged": true,
			"pushed_progress": len(req.Progress), "pushed_work_state": len(req.WorkState),
			"images_fetched":  imgCount,
			"db_chunks_total": dbStats.TotalChunks, "db_chunks_fetched": dbStats.DownloadedChunks,
			"db_chunks_reused": dbStats.ReusedChunks, "db_chunks_bytes": dbStats.DownloadedBytes,
		}, nil
	}
	// Commit section: enter under ctl.mu and set committing=true so cancelRun
	// cannot succeed from here on. Only after this point do prev manifest,
	// final tar and sync.json advance together (cancelRun refuses afterwards
	// and /api/sync/cancel returns canceled=false).
	ctl.mu.Lock()
	wasCanceled, ctxErr := ctl.canceled, ctx.Err()
	if wasCanceled || ctxErr != nil {
		ctl.mu.Unlock()
		cleanup()
		if wasCanceled {
			return nil, errSyncCanceled
		}
		return nil, ctxErr
	}
	ctl.committing = true
	ctl.paused = false
	ctl.mu.Unlock()
	ctl.signal()

	s.setSyncProgress(syncProgressState{Phase: "saving"})
	incomingPart := final + ".part"
	if err := writeIncomingSyncArchive(work, rebuilt, incomingPart); err != nil {
		cleanup()
		return nil, fmt.Errorf("打包同步快照失败：%w", err)
	}
	if err := s.writePrevSyncManifest(manifest); err != nil {
		cleanup()
		return nil, fmt.Errorf("保存同步清单失败：%w", err)
	}
	if err := os.Rename(incomingPart, final); err != nil {
		cleanup()
		return nil, err
	}
	cleanup()
	state.BaseURL = base
	state.LastSyncAt = startBookmark
	state.LastResult = "ok"
	state.LastError = ""
	state.LastBytes = n + imgBytes
	state.LastImages = imgCount
	if err := s.writeSyncState(state); err != nil {
		// final + prev manifest are already consistent with downloaded
		// images; keep them so a later restart can apply a complete snapshot.
		return nil, fmt.Errorf("保存同步状态失败：%w", err)
	}
	slog.Info("sync snapshot downloaded", "bytes", n,
		"db_chunks_total", dbStats.TotalChunks, "db_chunks_fetched", dbStats.DownloadedChunks,
		"db_chunks_reused", dbStats.ReusedChunks, "db_chunk_bytes", dbStats.DownloadedBytes,
		"images", imgCount, "image_bytes", imgBytes)
	return map[string]any{
		"ok": true, "bytes": n + imgBytes, "restart_required": true, "unchanged": false,
		"pushed_progress": len(req.Progress), "pushed_work_state": len(req.WorkState),
		"images_fetched":  imgCount,
		"db_chunks_total": dbStats.TotalChunks, "db_chunks_fetched": dbStats.DownloadedChunks,
		"db_chunks_reused": dbStats.ReusedChunks, "db_chunks_bytes": dbStats.DownloadedBytes,
	}, nil
}

// cleanStaleSyncPartFiles removes orphaned .part originals in images/ left
// behind by an unclean shutdown. Called at the start of runSync while syncMu
// is held and before this run writes any .part of its own; WalkDir never
// creates images/ when it does not exist.
func (s *server) cleanStaleSyncPartFiles() {
	root := filepath.Join(s.dataDir, "images")
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d != nil && !d.IsDir() && strings.HasSuffix(d.Name(), ".part") {
			_ = os.Remove(p)
		}
		return nil
	})
}

// readSyncManifestFromArchive pulls manifest.json out of the downloaded
// archive (first entry) without extracting anything to disk. A manifest
// without the images list or database chunk list comes from a primary backend
// older than this build; applying it would swap in an incomplete snapshot,
// so the pull is refused instead.
func readSyncManifestFromArchive(tarPath string) (syncManifest, error) {
	var man syncManifest
	f, err := os.Open(tarPath)
	if err != nil {
		return man, err
	}
	defer f.Close()
	tr := tar.NewReader(f)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return man, errors.New("归档里没有 manifest.json")
		}
		if err != nil {
			return man, err
		}
		if path.Clean(strings.TrimPrefix(hdr.Name, "./")) != syncArchiveManifest || hdr.Typeflag != tar.TypeReg {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(tr, 64<<20))
		if err != nil {
			return man, err
		}
		if err := json.Unmarshal(b, &man); err != nil {
			return man, err
		}
		if man.Images == nil {
			return man, errors.New("主后端版本太旧（清单里没有图片列表），请先升级主后端再同步")
		}
		if man.DBChunks == nil {
			return man, errors.New("主后端版本太旧（清单里没有数据库分块信息），请先升级主后端再同步")
		}
		return man, nil
	}
}

// planSyncImages decides which originals the pull must fetch. With a previous
// manifest it trusts matching entries (size check only); without one (first
// sync after upgrading to incremental pulls, or after the manifest was lost)
// it verifies every existing local original by size + sha1, so a machine that
// already has images/ does not download the whole tree again.
func (s *server) planSyncImages(ctx context.Context, man syncManifest, ctl *syncRunControl) (map[string]syncImageEntry, error) {
	prev := s.readPrevSyncManifest()
	have := make(map[string]syncImageEntry, len(prev.Images))
	for _, e := range prev.Images {
		have[e.Path] = e
	}
	cold := len(prev.Images) == 0
	if cold {
		s.setSyncProgress(syncProgressState{
			Phase:       "checking_images",
			ImagesTotal: len(man.Images),
		})
	}
	want := make(map[string]syncImageEntry)
	for i, e := range man.Images {
		if err := ctl.wait(ctx); err != nil {
			return nil, err
		}
		if cold && (i+1)%64 == 0 {
			s.setSyncProgress(syncProgressState{
				Phase:       "checking_images",
				ImagesDone:  i + 1,
				ImagesTotal: len(man.Images),
			})
		}
		if e.SHA1 == "" {
			continue
		}
		if pe, ok := have[e.Path]; ok && pe.SHA1 == e.SHA1 {
			if st, err := os.Stat(filepath.Join(s.dataDir, filepath.FromSlash(e.Path))); err == nil && st.Size() == e.Size {
				continue
			}
		} else if s.localSyncImageMatches(e) {
			continue
		}
		want[e.Path] = e
	}
	if cold {
		s.setSyncProgress(syncProgressState{
			Phase:       "checking_images",
			ImagesDone:  len(man.Images),
			ImagesTotal: len(man.Images),
		})
	}
	return want, nil
}

// localSyncImageMatches reports whether the local original already holds
// exactly the bytes the primary's manifest lists (size + SHA-1). Besides cold
// start it also skips originals already verified on disk during an earlier
// canceled run that never updated the prev manifest.
func (s *server) localSyncImageMatches(e syncImageEntry) bool {
	if e.Path == "" || e.SHA1 == "" || e.Size <= 0 {
		return false
	}
	rel, ok := syncSafeImageRel(e.Path)
	if !ok {
		return false
	}
	full := filepath.Join(s.dataDir, rel)
	st, err := os.Stat(full)
	if err != nil || !st.Mode().IsRegular() || st.Size() != e.Size {
		return false
	}
	h, err := hashFileSHA1(full)
	return err == nil && h == e.SHA1
}

// pullSyncImages diffs the new manifest against the previous one kept from
// the last successful sync and downloads only new/changed originals, merging
// them into images/. Files are fetched in batches through POST
// /api/sync/images. Nothing on disk or in the running DB is deleted: a
// poster that vanished on the primary is simply not referenced by the new
// DB, and derivatives of an overwritten original are invalidated by the
// mtime check in derivativeFresh (the new original is always newer than any
// derivative made from the old one).
func (s *server) pullSyncImages(ctx context.Context, base string, man syncManifest, ctl *syncRunControl) (int, int64, error) {
	want, err := s.planSyncImages(ctx, man, ctl)
	if err != nil {
		return 0, 0, err
	}
	if len(want) == 0 {
		return 0, 0, nil
	}
	paths := slices.Sorted(maps.Keys(want))
	totalImages := len(want)
	var wantBytes int64
	for _, e := range want {
		wantBytes += e.Size
	}
	s.setSyncProgress(syncProgressState{
		Phase:       "downloading_images",
		Total:       wantBytes,
		ImagesTotal: totalImages,
	})
	total := 0
	var totalBytes int64
	for start := 0; start < len(paths); start += syncImagesBatchMax {
		end := min(start+syncImagesBatchMax, len(paths))
		baseImages := total
		baseBytes := totalBytes
		n, b, err := s.downloadSyncImageBatch(ctx, base, paths[start:end], want, ctl, func(count int, bytes int64) {
			s.setSyncProgress(syncProgressState{
				Phase:       "downloading_images",
				Done:        baseBytes + bytes,
				Total:       wantBytes,
				ImagesDone:  baseImages + count,
				ImagesTotal: totalImages,
			})
		})
		if err != nil {
			return total, totalBytes, err
		}
		total += n
		totalBytes += b
	}
	return total, totalBytes, nil
}

func (s *server) downloadSyncImageBatch(ctx context.Context, base string, paths []string, want map[string]syncImageEntry, ctl *syncRunControl, onFile func(count int, bytes int64)) (int, int64, error) {
	body, err := json.Marshal(map[string][]string{"paths": paths})
	if err != nil {
		return 0, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/sync/images", bytes.NewReader(body))
	if err != nil {
		return 0, 0, fmt.Errorf("base_url 无效：%w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, 0, fmt.Errorf("拉取图片失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, 0, fmt.Errorf("后端返回 HTTP %d（图片）", resp.StatusCode)
	}
	if err := os.MkdirAll(filepath.Join(s.dataDir, syncImagesDir), 0o755); err != nil {
		return 0, 0, err
	}
	count := 0
	var bytesWritten int64
	tr := tar.NewReader(resp.Body)
	for {
		if err := ctl.wait(ctx); err != nil {
			return count, bytesWritten, err
		}
		hdr, err := tr.Next()
		if err == io.EOF {
			return count, bytesWritten, nil
		}
		if err != nil {
			return count, bytesWritten, fmt.Errorf("图片流中断：%w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		rel, ok := syncSafeImageRel(hdr.Name)
		if !ok {
			continue
		}
		// Only files this batch asked for, and only bytes that match the
		// manifest: a corrupted or substituted image must never land.
		entry, ok := want[filepath.ToSlash(rel)]
		if !ok {
			continue
		}
		full := filepath.Join(s.dataDir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return count, bytesWritten, err
		}
		tmp := full + ".part"
		out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return count, bytesWritten, err
		}
		h := sha1.New()
		n, copyErr := io.Copy(io.MultiWriter(out, h), tr)
		closeErr := out.Close()
		if copyErr != nil || closeErr != nil {
			_ = os.Remove(tmp)
			return count, bytesWritten, errors.Join(copyErr, closeErr)
		}
		if n != entry.Size || hex.EncodeToString(h.Sum(nil)) != entry.SHA1 {
			_ = os.Remove(tmp)
			return count, bytesWritten, fmt.Errorf("图片 %s 校验失败（收到 %d 字节，清单 %d）", rel, n, entry.Size)
		}
		if err := os.Rename(tmp, full); err != nil {
			_ = os.Remove(tmp)
			return count, bytesWritten, err
		}
		count++
		bytesWritten += n
		if onFile != nil {
			onFile(count, bytesWritten)
		}
	}
}

// syncBaselineChunks lists the content hashes of the clean snapshot last
// applied on this machine (deduped, sorted). Missing/unreadable baseline
// yields nil so the export sends every chunk and the pull rebuilds from
// scratch.
func (s *server) syncBaselineChunks() []string {
	f, err := os.Open(filepath.Join(s.dataDir, syncBaselineName))
	if err != nil {
		return nil
	}
	defer f.Close()
	seen := map[string]struct{}{}
	if err := scanSyncChunks(f, func(_ int64, _ []byte, h string) error {
		seen[h] = struct{}{}
		return nil
	}); err != nil {
		return nil
	}
	out := make([]string, 0, len(seen))
	for h := range seen {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

func (s *server) prevSyncManifestPath() string {
	return filepath.Join(s.dataDir, syncManifestPrev)
}

func (s *server) readPrevSyncManifest() syncManifest {
	var man syncManifest
	b, err := os.ReadFile(s.prevSyncManifestPath())
	if err != nil {
		return man
	}
	_ = json.Unmarshal(b, &man)
	return man
}

func (s *server) writePrevSyncManifest(man syncManifest) error {
	b, err := json.Marshal(man)
	if err != nil {
		return err
	}
	return writeFileAtomic(s.prevSyncManifestPath(), b)
}

func (s *server) handleSyncPause(w http.ResponseWriter, r *http.Request) {
	if !s.pauseSync() {
		writeError(w, http.StatusConflict, "当前没有正在运行的同步")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "paused": true})
}

func (s *server) handleSyncResume(w http.ResponseWriter, r *http.Request) {
	s.resumeSync()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "paused": false})
}

func (s *server) handleSyncCancel(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "canceled": s.cancelSync()})
}

func (s *server) handleSyncRun(w http.ResponseWriter, r *http.Request) {
	if !s.syncMu.TryLock() {
		writeError(w, http.StatusConflict, "同步进行中，请稍候")
		return
	}
	defer s.syncMu.Unlock()
	ctx, cancel := context.WithCancel(r.Context())
	var stopServe func() bool
	if s.serveCtx != nil {
		stopServe = context.AfterFunc(s.serveCtx, cancel)
	}
	ctl := newSyncRunControl(cancel)
	s.setSyncControl(ctl)
	s.setSyncProgress(syncProgressState{Phase: "pushing"})
	defer func() {
		s.setSyncControl(nil)
		if stopServe != nil {
			stopServe()
		}
		cancel()
		s.setSyncProgress(syncProgressState{})
	}()
	st := s.readSyncState()
	if st.BaseURL == "" {
		writeError(w, http.StatusBadRequest, "请先填写后端地址")
		return
	}
	res, err := s.runSync(ctx, st.BaseURL, ctl)
	if err != nil {
		// A canceled run is not a failure: leave sync.json and the previous
		// image manifest as they were so the next run starts from the same
		// place (no sync-incoming.tar is left for restart to apply).
		if ctl.isCanceled() || ctx.Err() != nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "canceled": true})
			return
		}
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
// database, replace vela.db / folder-covers, keep this machine's 115 cookie
// (setting) — everything else comes from the snapshot. images/ is NOT touched
// here: originals were merged in place by pullSyncImages during the pull, and
// derivative files are left as they are — the snapshot carries no
// thumb_path/mid_path, and derivativeFresh regenerates any derivative older
// than its original on first view.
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

	// Keep the clean snapshot just applied as the incremental-sync baseline.
	// Copy before the local 115 cookie is inserted below, and never point at
	// the running vela.db (progress writes / lazy thumbnail columns mutate it).
	basePath := filepath.Join(dataDir, syncBaselineName)
	if err := copyFile(dbPath, basePath+".tmp"); err != nil {
		slog.Warn("sync baseline copy failed; next sync downloads a full snapshot", "err", err)
		_ = os.Remove(basePath)
		_ = os.Remove(basePath + ".tmp")
	} else if err := os.Rename(basePath+".tmp", basePath); err != nil {
		slog.Warn("sync baseline rename failed; next sync downloads a full snapshot", "err", err)
		_ = os.Remove(basePath + ".tmp")
		_ = os.Remove(basePath)
	}

	for _, dir := range []string{"folder-covers"} {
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
