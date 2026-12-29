package main

import (
	"database/sql"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type imageCleanupResult struct {
	RemovedRows  int `json:"removed_rows"`
	RemovedFiles int `json:"removed_files"`
	Kept         int `json:"kept"`
}

// handleImageCleanup drops image rows whose owner references are all gone and
// removes files under <dataDir>/images that no remaining image row points to.
func (s *server) handleImageCleanup(w http.ResponseWriter, r *http.Request) {
	if s.dataDir == "" {
		writeError(w, http.StatusInternalServerError, "data dir unavailable")
		return
	}
	ctx := r.Context()
	s.imageMu.Lock()
	defer s.imageMu.Unlock()

	imgs, err := s.q.ListAllImages(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	valid := func(query string) (map[int64]bool, error) {
		rows, err := s.db.QueryContext(ctx, query)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := map[int64]bool{}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return nil, err
			}
			out[id] = true
		}
		return out, rows.Err()
	}
	works, err := valid(`SELECT id FROM work`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	persons, err := valid(`SELECT id FROM person`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	mediaFiles, err := valid(`SELECT id FROM media_file WHERE valid = 1`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	res := imageCleanupResult{}
	keep := map[string]bool{}
	addKeep := func(rel sql.NullString) {
		if rel.Valid && rel.String != "" {
			keep[filepath.ToSlash(filepath.Clean(filepath.FromSlash(rel.String)))] = true
		}
	}
	removeRel := func(rel sql.NullString) {
		if !rel.Valid || rel.String == "" {
			return
		}
		full := filepath.Join(s.dataDir, filepath.FromSlash(rel.String))
		if !pathWithin(filepath.Join(s.dataDir, "images"), full) {
			return
		}
		if err := os.Remove(full); err == nil {
			res.RemovedFiles++
		}
	}
	for _, im := range imgs {
		refs := 0
		if im.WorkID.Valid && works[im.WorkID.Int64] {
			refs++
		}
		if im.PersonID.Valid && persons[im.PersonID.Int64] {
			refs++
		}
		if im.MediaFileID.Valid && mediaFiles[im.MediaFileID.Int64] {
			refs++
		}
		if refs == 0 {
			removeRel(sql.NullString{String: im.Path, Valid: im.Path != ""})
			removeRel(im.ThumbPath)
			removeRel(im.MidPath)
			if err := s.q.DeleteImageByID(ctx, im.ID); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			res.RemovedRows++
			continue
		}
		res.Kept++
		addKeep(sql.NullString{String: im.Path, Valid: im.Path != ""})
		addKeep(im.ThumbPath)
		addKeep(im.MidPath)
	}

	imagesDir := filepath.Join(s.dataDir, "images")
	_ = filepath.WalkDir(imagesDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, rerr := filepath.Rel(s.dataDir, p)
		if rerr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(filepath.Clean(rel))
		if keep[relSlash] {
			return nil
		}
		if strings.HasSuffix(relSlash, ".tmp") || strings.HasSuffix(relSlash, ".part") || os.Remove(p) == nil {
			if !strings.HasSuffix(relSlash, ".tmp") && !strings.HasSuffix(relSlash, ".part") {
				res.RemovedFiles++
			}
		}
		return nil
	})
	writeJSON(w, http.StatusOK, res)
}
