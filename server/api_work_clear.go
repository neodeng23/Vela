package main

import (
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/neodeng23/Vela/core/model"
)

// handleClearWorkScrape implements POST /api/works/{id}/scrape/clear: wipe the
// work's scraped text info and return it to the unscraped state.
//
// Clears: all scrape-managed metadata columns (the title falls back to
// jav_number, else the first video file's name), cast/director credits, tags
// (user tags included), scrape_record rows and field_owners — all inside one
// transaction (model.ClearWorkScrape). Files, play progress, user dims
// (favorite / watched / rating / climax) and images are untouched — the cover
// has its own DELETE /api/works/{id}/cover.
func (s *server) handleClearWorkScrape(w http.ResponseWriter, r *http.Request) {
	id, err := strconvParseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid work id")
		return
	}
	ctx := r.Context()
	wk, err := s.q.GetWork(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "work not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// 标题回到刮削前的样子：有番号用番号，否则用第一个视频文件的文件名。
	title := strings.TrimSpace(wk.JavNumber.String)
	if title == "" {
		if files, ferr := s.q.ListMediaFilesByWork(ctx, sql.NullInt64{Int64: id, Valid: true}); ferr == nil {
			for _, f := range files {
				if f.FileKind != "video" {
					continue
				}
				base := strings.TrimSpace(strings.TrimSuffix(f.FileName, filepath.Ext(f.FileName)))
				if base != "" {
					title = base
					break
				}
			}
		}
	}
	if title == "" {
		title = wk.Title
	}
	if err := model.ClearWorkScrape(ctx, s.db, id, title); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "title": title})
}

// handleDeleteWorkCover implements DELETE /api/works/{id}/cover: remove every
// image attached to the work (poster, backdrop, still) and their files, and
// drop the "cover" owner so a later scrape may set a cover again. The rows and
// the owner go in one transaction; the files are removed only after it commits.
func (s *server) handleDeleteWorkCover(w http.ResponseWriter, r *http.Request) {
	id, err := strconvParseID(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid work id")
		return
	}
	if s.dataDir == "" {
		writeError(w, http.StatusInternalServerError, "data dir unavailable")
		return
	}
	ctx := r.Context()
	if _, err := s.q.GetWork(ctx, id); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "work not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	imgs, err := s.q.ListWorkImages(ctx, sql.NullInt64{Int64: id, Valid: true})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var ids []int64
	var files []string
	for _, im := range imgs {
		if im.Kind != "poster" && im.Kind != "backdrop" && im.Kind != "still" {
			continue
		}
		ids = append(ids, im.ID)
		files = append(files, im.Path)
		if im.ThumbPath.Valid {
			files = append(files, im.ThumbPath.String)
		}
		if im.MidPath.Valid {
			files = append(files, im.MidPath.String)
		}
	}
	if err := model.DeleteWorkCover(ctx, s.db, id, ids); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	imagesRoot := filepath.Join(s.dataDir, "images")
	for _, rel := range files {
		if rel == "" {
			continue
		}
		full := filepath.Join(s.dataDir, filepath.FromSlash(rel))
		if !pathWithin(imagesRoot, full) {
			continue
		}
		_ = os.Remove(full)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "removed": len(ids)})
}
