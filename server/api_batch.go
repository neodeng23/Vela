package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/scrape"
)

type batchWorksRequest struct {
	Action          string  `json:"action"`
	WorkIDs         []int64 `json:"work_ids"`
	TargetLibraryID int64   `json:"target_library_id"`
	TargetCID       string  `json:"target_cid"`
	TargetPath      string  `json:"target_path"`
	// action=tag: add/remove Tag on every selected work.
	Tag   string `json:"tag"`
	TagOp string `json:"tag_operation"`
	// action=watched: set is_watched on every selected work.
	Watched *bool `json:"watched"`
}

type batchWorksItem struct {
	WorkID       int64  `json:"work_id"`
	FileID       int64  `json:"file_id"`
	FileName     string `json:"file_name"`
	OK           bool   `json:"ok"`
	Error        string `json:"error,omitempty"`
	LibraryID    int64  `json:"library_id,omitempty"`
	RelativePath string `json:"relative_path,omitempty"`
}

// handleBatchWorks dispatches the content-page batch actions. delete / move
// walk every valid file of each selected work (sequential, partial failures
// reported per file); tag / watched are work-level; scrape starts one scrape
// job over the selected works.
func (s *server) handleBatchWorks(w http.ResponseWriter, r *http.Request) {
	var req batchWorksRequest
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	switch req.Action {
	case "tag":
		s.handleBatchTag(w, r, req)
		return
	case "watched":
		s.handleBatchWatched(w, r, req)
		return
	case "scrape":
		s.handleBatchScrape(w, r, req)
		return
	case "delete", "move":
	default:
		writeError(w, http.StatusBadRequest, "action must be delete, move, tag, watched or scrape")
		return
	}
	if len(req.WorkIDs) == 0 || len(req.WorkIDs) > 200 {
		writeError(w, http.StatusBadRequest, "work_ids must contain 1-200 ids")
		return
	}
	ctx := r.Context()
	results := make([]batchWorksItem, 0)
	failed := 0
	for _, wid := range req.WorkIDs {
		if wid <= 0 {
			continue
		}
		work, err := s.q.GetWork(ctx, wid)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				results = append(results, batchWorksItem{WorkID: wid, OK: false, Error: "work not found"})
				failed++
				continue
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		// A series work carries no media_file rows of its own: batch actions
		// apply to every valid file of the series' episode works.
		var files []model.MediaFile
		if work.Kind == "series" {
			files, err = s.q.ListSeriesValidMediaFiles(ctx, sql.NullInt64{Int64: wid, Valid: true})
		} else {
			files, err = s.q.ListMediaFilesByWork(ctx, sql.NullInt64{Int64: wid, Valid: true})
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if len(files) == 0 {
			results = append(results, batchWorksItem{WorkID: wid, OK: false, Error: "no valid media files"})
			failed++
			continue
		}
		for _, f := range files {
			item := batchWorksItem{WorkID: wid, FileID: f.ID, FileName: f.FileName}
			lib, err := s.q.GetLibrary(ctx, f.LibraryID)
			if err != nil {
				item.Error = err.Error()
				results = append(results, item)
				failed++
				continue
			}
			if req.Action == "delete" {
				if _, err := s.deleteMediaFile(ctx, f, lib); err != nil {
					item.Error = opErrorMessage(err)
				} else {
					item.OK = true
				}
			} else {
				out, err := s.moveMediaFile(ctx, f, lib, req.TargetLibraryID, req.TargetCID, req.TargetPath)
				if err != nil {
					item.Error = opErrorMessage(err)
				} else {
					item.OK = true
					if v, ok := out["library_id"].(int64); ok {
						item.LibraryID = v
					}
					if v, ok := out["relative_path"].(string); ok {
						item.RelativePath = v
					}
				}
			}
			if !item.OK {
				failed++
			}
			results = append(results, item)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": failed == 0, "total": len(results), "failed": failed, "results": results,
	})
}

func opErrorMessage(err error) string {
	var he *httpStatusError
	if errors.As(err, &he) {
		return he.msg
	}
	return err.Error()
}

// handleBatchTag adds or removes one tag on every selected work (creates the
// tag as a "user" tag when adding and it does not exist yet).
func (s *server) handleBatchTag(w http.ResponseWriter, r *http.Request, req batchWorksRequest) {
	op := strings.ToLower(strings.TrimSpace(req.TagOp))
	name := strings.TrimSpace(req.Tag)
	if op != "add" && op != "remove" {
		writeError(w, http.StatusBadRequest, "tag_operation must be add or remove")
		return
	}
	if name == "" {
		writeError(w, http.StatusBadRequest, "tag is required")
		return
	}
	if len(req.WorkIDs) == 0 || len(req.WorkIDs) > 200 {
		writeError(w, http.StatusBadRequest, "work_ids must contain 1-200 ids")
		return
	}
	ctx := r.Context()
	norm := scrape.NormalizeName(name)
	var tagID int64
	if op == "add" {
		tag, err := s.q.GetTagByNormalizedName(ctx, norm)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			res, cerr := s.q.CreateTag(ctx, model.CreateTagParams{
				Name: name, NormalizedName: norm, Source: sql.NullString{String: "user", Valid: true},
			})
			if cerr != nil {
				writeError(w, http.StatusInternalServerError, cerr.Error())
				return
			}
			tagID, _ = res.LastInsertId()
		case err != nil:
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		default:
			tagID = tag.ID
		}
	} else if tag, err := s.q.GetTagByNormalizedName(ctx, norm); err == nil {
		tagID = tag.ID
	}
	results := make([]batchWorksItem, 0, len(req.WorkIDs))
	failed := 0
	for _, wid := range req.WorkIDs {
		if wid <= 0 {
			continue
		}
		item := batchWorksItem{WorkID: wid}
		if _, err := s.q.GetWork(ctx, wid); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				item.Error = "work not found"
			} else {
				item.Error = err.Error()
			}
		} else if op == "add" {
			if err := s.q.InsertWorkTag(ctx, model.InsertWorkTagParams{
				WorkID: wid, TagID: tagID, Source: sql.NullString{String: "user", Valid: true},
			}); err != nil {
				item.Error = err.Error()
			} else {
				item.OK = true
			}
		} else if tagID == 0 {
			item.OK = true // tag never existed: nothing to remove
		} else if err := s.q.DeleteWorkTag(ctx, model.DeleteWorkTagParams{WorkID: wid, TagID: tagID}); err != nil {
			item.Error = err.Error()
		} else {
			item.OK = true
		}
		if !item.OK {
			failed++
		}
		results = append(results, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": failed == 0, "total": len(results), "failed": failed, "results": results,
	})
}

// handleBatchWatched sets is_watched on every selected work.
func (s *server) handleBatchWatched(w http.ResponseWriter, r *http.Request, req batchWorksRequest) {
	if req.Watched == nil {
		writeError(w, http.StatusBadRequest, "watched is required")
		return
	}
	if len(req.WorkIDs) == 0 || len(req.WorkIDs) > 200 {
		writeError(w, http.StatusBadRequest, "work_ids must contain 1-200 ids")
		return
	}
	ctx := r.Context()
	want := int64(0)
	if *req.Watched {
		want = 1
	}
	results := make([]batchWorksItem, 0, len(req.WorkIDs))
	failed := 0
	for _, wid := range req.WorkIDs {
		if wid <= 0 {
			continue
		}
		item := batchWorksItem{WorkID: wid}
		wk, err := s.q.GetWork(ctx, wid)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				item.Error = "work not found"
			} else {
				item.Error = err.Error()
			}
		} else if wk.IsWatched == want {
			item.OK = true
		} else if err := s.q.UpdateWorkUserDims(ctx, model.UpdateWorkUserDimsParams{
			IsFavorite: wk.IsFavorite, IsWatched: want, UserRating: wk.UserRating,
			ClimaxCount: wk.ClimaxCount, Scrapable: wk.Scrapable, UpdatedAt: model.Now(), ID: wid,
		}); err != nil {
			item.Error = err.Error()
		} else {
			item.OK = true
		}
		if !item.OK {
			failed++
		}
		results = append(results, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": failed == 0, "total": len(results), "failed": failed, "results": results,
	})
}

// handleBatchScrape starts one scrape job over the selected works (the job has
// no library; see enqueueScrapeWorks). Refused while a scrape is already
// running for any library one of the works belongs to.
func (s *server) handleBatchScrape(w http.ResponseWriter, r *http.Request, req batchWorksRequest) {
	if len(req.WorkIDs) == 0 || len(req.WorkIDs) > 200 {
		writeError(w, http.StatusBadRequest, "work_ids must contain 1-200 ids")
		return
	}
	ids := uniquePositiveIDs(req.WorkIDs)
	if len(ids) == 0 {
		writeError(w, http.StatusBadRequest, errNoWorkIDs.Error())
		return
	}
	ctx := r.Context()
	libIDs, err := s.workLibraryIDs(ctx, ids)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, libID := range libIDs {
		n, err := s.q.HasRunningJobForLibrary(ctx, model.HasRunningJobForLibraryParams{
			Type: "scrape", LibraryID: sql.NullInt64{Int64: libID, Valid: true},
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if n > 0 {
			writeError(w, http.StatusConflict, errScrapeRunning.Error())
			return
		}
	}
	jobID, err := s.enqueueScrapeWorks(ctx, ids, "")
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "job_id": jobID, "total": len(ids)})
}

// workLibraryIDs lists the distinct libraries owning valid media files of the
// given works.
func (s *server) workLibraryIDs(ctx context.Context, ids []int64) ([]int64, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT library_id FROM media_file WHERE valid = 1 AND work_id IN (`+ph+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
