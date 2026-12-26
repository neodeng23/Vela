package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/neodeng23/Vela/core/imageinfo"
	"github.com/neodeng23/Vela/core/model"
)

const folderCoverMaxBytes = 16 << 20

type folderCoverRow struct {
	LibraryID  int64
	Path       string
	WorkID     int64
	CustomPath string
	UpdatedAt  string
}

func (s *server) loadFolderCovers(ctx context.Context, libID int64) (map[string]folderCoverRow, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT library_id, folder_path, COALESCE(work_id, 0), custom_path, updated_at
FROM folder_cover WHERE library_id = ?`, libID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]folderCoverRow{}
	for rows.Next() {
		var row folderCoverRow
		if err := rows.Scan(&row.LibraryID, &row.Path, &row.WorkID, &row.CustomPath, &row.UpdatedAt); err != nil {
			return nil, err
		}
		out[row.Path] = row
	}
	return out, rows.Err()
}

func (s *server) folderCoverURL(ctx context.Context, row folderCoverRow) (string, string) {
	if row.CustomPath != "" {
		q := url.Values{}
		q.Set("path", row.Path)
		q.Set("v", row.UpdatedAt)
		return fmt.Sprintf("/api/libraries/%d/folder-cover/file?%s", row.LibraryID, q.Encode()), "custom"
	}
	if row.WorkID > 0 {
		var posterID int64
		_ = s.db.QueryRowContext(ctx, `
SELECT i.id FROM image i
WHERE i.kind = 'poster' AND i.work_id IN (?, COALESCE((SELECT series_id FROM work WHERE id = ?), -1))
ORDER BY CASE WHEN i.work_id = ? THEN 0 ELSE 1 END, i.id LIMIT 1`,
			row.WorkID, row.WorkID, row.WorkID).Scan(&posterID)
		if posterID > 0 {
			return posterURL(posterID) + "?w=640", "work"
		}
		return "", ""
	}
	return "", ""
}

func (s *server) getLibraryForFolderCover(w http.ResponseWriter, r *http.Request) (model.Library, bool) {
	libID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || libID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid library id")
		return model.Library{}, false
	}
	lib, err := s.q.GetLibrary(r.Context(), libID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "library not found")
		return model.Library{}, false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return model.Library{}, false
	}
	return lib, true
}

func (s *server) folderExists(ctx context.Context, libID int64, path string) (bool, error) {
	if path == "" {
		return true, nil
	}
	prefix := path + "/"
	var n int
	err := s.db.QueryRowContext(ctx, `
SELECT COUNT(*) FROM media_file
WHERE library_id = ? AND valid = 1 AND substr(relative_path, 1, length(?)) = ?`,
		libID, prefix, prefix).Scan(&n)
	return n > 0, err
}

func validFolderCoverPath(w http.ResponseWriter, r *http.Request, raw string) (string, bool) {
	path, ok := normalizeFolderPath(raw)
	if !ok || path == ".." {
		writeError(w, http.StatusBadRequest, "invalid folder path")
		return "", false
	}
	return path, true
}

// handleFolderCoverCandidates lists works/series with a poster under a folder
// (recursively), for "use a video's cover" in the folder cover picker.
func (s *server) handleFolderCoverCandidates(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.getLibraryForFolderCover(w, r)
	if !ok {
		return
	}
	path, ok := validFolderCoverPath(w, r, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	prefix := ""
	if path != "" {
		prefix = path + "/"
		exists, err := s.folderExists(r.Context(), lib.ID, path)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !exists {
			writeError(w, http.StatusNotFound, "folder not found")
			return
		}
	}
	rows, err := s.db.QueryContext(r.Context(), `
SELECT * FROM (
  SELECT w.id, w.kind, w.title, COALESCE(w.year, 0),
         COALESCE(w.series_id, 0), COALESCE(sw.title, ''), COALESCE(w.episode_number, 0),
         COALESCE((SELECT i.id FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1),
                  (SELECT i.id FROM image i WHERE i.work_id = w.series_id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0) AS poster_id
  FROM media_file mf
  JOIN work w ON w.id = mf.work_id
  LEFT JOIN work sw ON sw.id = w.series_id
  WHERE mf.library_id = ? AND mf.valid = 1 AND substr(mf.relative_path, 1, length(?)) = ?
  ORDER BY mf.relative_path ASC
) WHERE poster_id > 0`, lib.ID, prefix, prefix)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	type candidate struct {
		WorkID        int64  `json:"work_id"`
		Title         string `json:"title"`
		Kind          string `json:"kind"`
		Year          int64  `json:"year,omitempty"`
		PosterID      int64  `json:"poster_id"`
		Poster        string `json:"poster"`
		EpisodeNumber int64  `json:"-"`
	}
	seen := map[string]bool{}
	items := []candidate{}
	for rows.Next() {
		var id, year, seriesID, epNum, posterID int64
		var kind, title, seriesTitle string
		if err := rows.Scan(&id, &kind, &title, &year, &seriesID, &seriesTitle, &epNum, &posterID); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		key := fmt.Sprintf("work:%d", id)
		displayTitle, displayKind, workID := title, kind, id
		if kind == "episode" && seriesID > 0 {
			key = fmt.Sprintf("series:%d", seriesID)
			workID = seriesID
			displayKind = "series"
			if strings.TrimSpace(seriesTitle) != "" {
				displayTitle = seriesTitle
			}
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		items = append(items, candidate{
			WorkID: workID, Title: displayTitle, Kind: displayKind, Year: year,
			PosterID: posterID, Poster: posterURL(posterID) + "?w=300",
		})
		if len(items) >= 200 {
			break
		}
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"folder": path, "items": items})
}

func (s *server) oldCustomCoverPath(ctx context.Context, libID int64, path string) string {
	var custom string
	_ = s.db.QueryRowContext(ctx, `SELECT custom_path FROM folder_cover WHERE library_id=? AND folder_path=?`, libID, path).Scan(&custom)
	return custom
}

func (s *server) removeCustomCoverFile(rel string) {
	if rel == "" || s.dataDir == "" {
		return
	}
	root := filepath.Join(s.dataDir, "folder-covers")
	full := filepath.Join(s.dataDir, filepath.FromSlash(rel))
	if pathWithin(root, full) {
		_ = os.Remove(full)
	}
}

func (s *server) upsertFolderCover(ctx context.Context, libID int64, path string, workID int64, customPath string) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO folder_cover (library_id, folder_path, work_id, custom_path, updated_at)
VALUES (?, ?, NULLIF(?, 0), ?, ?)
ON CONFLICT(library_id, folder_path) DO UPDATE SET
  work_id = excluded.work_id,
  custom_path = excluded.custom_path,
  updated_at = excluded.updated_at`,
		libID, path, workID, customPath, model.Now())
	return err
}

// PUT /api/libraries/{id}/folder-cover {"path":"...", "work_id":123}
func (s *server) handleFolderCoverSet(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.getLibraryForFolderCover(w, r)
	if !ok {
		return
	}
	var req struct {
		Path   string `json:"path"`
		WorkID int64  `json:"work_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	path, ok := validFolderCoverPath(w, r, req.Path)
	if !ok {
		return
	}
	if req.WorkID <= 0 {
		writeError(w, http.StatusBadRequest, "work_id is required")
		return
	}
	if exists, err := s.folderExists(r.Context(), lib.ID, path); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !exists {
		writeError(w, http.StatusNotFound, "folder not found")
		return
	}
	prefix := ""
	if path != "" {
		prefix = path + "/"
	}
	var matched int
	err := s.db.QueryRowContext(r.Context(), `
SELECT COUNT(*) FROM media_file mf JOIN work w ON w.id = mf.work_id
WHERE mf.library_id = ? AND mf.valid = 1 AND substr(mf.relative_path, 1, length(?)) = ?
  AND (w.id = ? OR w.series_id = ?)`, lib.ID, prefix, prefix, req.WorkID, req.WorkID).Scan(&matched)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if matched == 0 {
		writeError(w, http.StatusBadRequest, "work is not inside this folder")
		return
	}
	oldCustom := s.oldCustomCoverPath(r.Context(), lib.ID, path)
	if err := s.upsertFolderCover(r.Context(), lib.ID, path, req.WorkID, ""); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.removeCustomCoverFile(oldCustom)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": path, "work_id": req.WorkID, "cover_mode": "work"})
}

func imageExtFromContentType(ct string) string {
	switch ct {
	case "image/jpeg":
		return ".jpg"
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	}
	return ""
}

// POST /api/libraries/{id}/folder-cover (multipart: path, file)
func (s *server) handleFolderCoverUpload(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.getLibraryForFolderCover(w, r)
	if !ok {
		return
	}
	if s.dataDir == "" {
		writeError(w, http.StatusInternalServerError, "data dir unavailable")
		return
	}
	if err := r.ParseMultipartForm(folderCoverMaxBytes + (1 << 20)); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form")
		return
	}
	path, ok := validFolderCoverPath(w, r, r.FormValue("path"))
	if !ok {
		return
	}
	if exists, err := s.folderExists(r.Context(), lib.ID, path); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	} else if !exists {
		writeError(w, http.StatusNotFound, "folder not found")
		return
	}
	file, _, ferr := r.FormFile("file")
	if ferr != nil {
		writeError(w, http.StatusBadRequest, "file is required")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, folderCoverMaxBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "read upload failed")
		return
	}
	if len(data) == 0 || len(data) > folderCoverMaxBytes {
		writeError(w, http.StatusBadRequest, "image must be between 1 byte and 16 MiB")
		return
	}
	if _, _, derr := imageinfo.Dimensions(data); derr != nil {
		writeError(w, http.StatusBadRequest, "unsupported image format")
		return
	}
	ct := http.DetectContentType(data)
	ext := imageExtFromContentType(ct)
	if ext == "" {
		writeError(w, http.StatusBadRequest, "unsupported image format")
		return
	}
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:16]) + ext
	rel := filepath.ToSlash(filepath.Join("folder-covers", strconv.FormatInt(lib.ID, 10), name))
	full := filepath.Join(s.dataDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := os.Rename(tmp, full); err != nil {
		_ = os.Remove(tmp)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	oldCustom := s.oldCustomCoverPath(r.Context(), lib.ID, path)
	if err := s.upsertFolderCover(r.Context(), lib.ID, path, 0, rel); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if oldCustom != "" && oldCustom != rel {
		s.removeCustomCoverFile(oldCustom)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": path, "cover_mode": "custom"})
}

// DELETE /api/libraries/{id}/folder-cover?path=...
func (s *server) handleFolderCoverDelete(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.getLibraryForFolderCover(w, r)
	if !ok {
		return
	}
	path, ok := validFolderCoverPath(w, r, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	oldCustom := s.oldCustomCoverPath(r.Context(), lib.ID, path)
	if _, err := s.db.ExecContext(r.Context(), `DELETE FROM folder_cover WHERE library_id = ? AND folder_path = ?`, lib.ID, path); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.removeCustomCoverFile(oldCustom)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": path})
}

// GET /api/libraries/{id}/folder-cover/file?path=...&v=...
func (s *server) handleFolderCoverFile(w http.ResponseWriter, r *http.Request) {
	lib, ok := s.getLibraryForFolderCover(w, r)
	if !ok {
		return
	}
	path, ok := validFolderCoverPath(w, r, r.URL.Query().Get("path"))
	if !ok {
		return
	}
	if s.dataDir == "" {
		writeError(w, http.StatusNotFound, "cover not found")
		return
	}
	var custom string
	err := s.db.QueryRowContext(r.Context(), `SELECT custom_path FROM folder_cover WHERE library_id=? AND folder_path=?`, lib.ID, path).Scan(&custom)
	if errors.Is(err, sql.ErrNoRows) || custom == "" {
		writeError(w, http.StatusNotFound, "cover not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	root := filepath.Join(s.dataDir, "folder-covers")
	full := filepath.Join(s.dataDir, filepath.FromSlash(custom))
	if !pathWithin(root, full) {
		writeError(w, http.StatusBadRequest, "invalid cover path")
		return
	}
	f, err := os.Open(full)
	if err != nil {
		writeError(w, http.StatusNotFound, "cover not found")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	switch strings.ToLower(filepath.Ext(full)) {
	case ".jpg", ".jpeg":
		w.Header().Set("Content-Type", "image/jpeg")
	case ".png":
		w.Header().Set("Content-Type", "image/png")
	case ".webp":
		w.Header().Set("Content-Type", "image/webp")
	case ".gif":
		w.Header().Set("Content-Type", "image/gif")
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, filepath.Base(full), st.ModTime(), f)
}
