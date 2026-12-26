package main

import (
	"database/sql"
	"net/http"
	"strconv"
)

type invalidMediaItem struct {
	ID           int64  `json:"id"`
	LibraryID    int64  `json:"library_id"`
	LibraryName  string `json:"library_name"`
	WorkID       int64  `json:"work_id,omitempty"`
	WorkTitle    string `json:"work_title,omitempty"`
	RelativePath string `json:"relative_path"`
	FileName     string `json:"file_name"`
	SizeBytes    int64  `json:"size_bytes"`
	CreatedAt    string `json:"created_at"`
}

// handleListInvalidMedia lists media_file rows marked invalid (valid=0): the
// file disappeared from 115 / local disk on a later scan and is kept as a
// tombstone until the user cleans it up.
func (s *server) handleListInvalidMedia(w http.ResponseWriter, r *http.Request) {
	limit := 300
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 1000 {
		limit = v
	}
	ctx := r.Context()
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_file WHERE valid = 0`).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT mf.id, mf.library_id, l.name, COALESCE(mf.work_id, 0), COALESCE(w.title, ''),
       mf.relative_path, mf.file_name, mf.size_bytes, mf.created_at
FROM media_file mf
JOIN library l ON l.id = mf.library_id
LEFT JOIN work w ON w.id = mf.work_id
WHERE mf.valid = 0
ORDER BY mf.id DESC LIMIT ?`, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer rows.Close()
	items := []invalidMediaItem{}
	for rows.Next() {
		var it invalidMediaItem
		var wid sql.NullInt64
		var title sql.NullString
		if err := rows.Scan(&it.ID, &it.LibraryID, &it.LibraryName, &wid, &title,
			&it.RelativePath, &it.FileName, &it.SizeBytes, &it.CreatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		it.WorkID = wid.Int64
		it.WorkTitle = title.String
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
}

// handleCleanupInvalidMedia deletes the invalid media_file tombstones.
func (s *server) handleCleanupInvalidMedia(w http.ResponseWriter, r *http.Request) {
	res, err := s.db.ExecContext(r.Context(), `DELETE FROM media_file WHERE valid = 0`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	n, _ := res.RowsAffected()
	writeJSON(w, http.StatusOK, map[string]any{"deleted": n})
}
