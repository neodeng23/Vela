package main

import (
	"archive/tar"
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

// ── Cross-machine data snapshot: GET /api/sync/export + POST /api/sync/pull ──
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

type syncPullRequest struct {
	BaseURL string `json:"base_url"`
}

func (s *server) handleSyncPull(w http.ResponseWriter, r *http.Request) {
	var req syncPullRequest
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	base := strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	if base == "" || !(strings.HasPrefix(base, "http://") || strings.HasPrefix(base, "https://")) {
		writeError(w, http.StatusBadRequest, "base_url 需以 http:// 或 https:// 开头")
		return
	}
	if s.dataDir == "" {
		writeError(w, http.StatusInternalServerError, "data dir unavailable")
		return
	}
	tmpDir := filepath.Join(s.dataDir, "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	dst := filepath.Join(tmpDir, syncIncomingName)
	part := dst + ".part"
	_ = os.Remove(part)

	ureq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, base+"/api/sync/export", nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, "base_url 无效："+err.Error())
		return
	}
	resp, err := http.DefaultClient.Do(ureq)
	if err != nil {
		writeError(w, http.StatusBadGateway, "拉取失败："+err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("后端返回 HTTP %d", resp.StatusCode))
		return
	}
	f, err := os.Create(part)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	n, copyErr := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(part)
		writeError(w, http.StatusBadGateway, "下载中断："+copyErr.Error())
		return
	}
	if closeErr != nil {
		_ = os.Remove(part)
		writeError(w, http.StatusInternalServerError, closeErr.Error())
		return
	}
	if err := os.Rename(part, dst); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	slog.Info("sync snapshot downloaded", "bytes", n)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "bytes": n, "restart_required": true})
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
