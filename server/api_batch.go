package main

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/neodeng23/Vela/core/model"
)

type batchWorksRequest struct {
	Action          string  `json:"action"`
	WorkIDs         []int64 `json:"work_ids"`
	TargetLibraryID int64   `json:"target_library_id"`
	TargetCID       string  `json:"target_cid"`
	TargetPath      string  `json:"target_path"`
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

// handleBatchWorks runs delete or move for every valid file of each selected
// work, sequentially (no parallel upstream writes). Partial failures are
// reported per file.
func (s *server) handleBatchWorks(w http.ResponseWriter, r *http.Request) {
	var req batchWorksRequest
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Action != "delete" && req.Action != "move" {
		writeError(w, http.StatusBadRequest, "action must be delete or move")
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
