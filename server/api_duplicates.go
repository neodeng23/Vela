package main

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/neodeng23/Vela/core/model"
)

type duplicateFileJSON struct {
	ID            int64  `json:"id"`
	LibraryID     int64  `json:"library_id"`
	LibraryName   string `json:"library_name"`
	LibrarySource string `json:"library_source"`
	WorkID        int64  `json:"work_id,omitempty"`
	WorkTitle     string `json:"work_title,omitempty"`
	WorkKind      string `json:"work_kind,omitempty"`
	JavNumber     string `json:"jav_number,omitempty"`
	PosterID      int64  `json:"poster_id,omitempty"`
	FileName      string `json:"file_name"`
	RelativePath  string `json:"relative_path"`
	SizeBytes     int64  `json:"size_bytes"`
	DurationSec   int64  `json:"duration_sec,omitempty"`
	Width         int64  `json:"width,omitempty"`
	Height        int64  `json:"height,omitempty"`
	CreatedAt     string `json:"created_at"`
}

type duplicateGroupJSON struct {
	Sha1        string              `json:"sha1"`
	Count       int                 `json:"count"`
	SizeBytes   int64               `json:"size_bytes"`
	WastedBytes int64               `json:"wasted_bytes"`
	Files       []duplicateFileJSON `json:"files"`
}

func duplicateGroups(rows []model.ListDuplicateMediaFilesRow) []duplicateGroupJSON {
	groups := []duplicateGroupJSON{}
	index := map[string]int{}
	for _, r := range rows {
		if r.Sha1.String == "" {
			continue
		}
		i, ok := index[r.Sha1.String]
		if !ok {
			groups = append(groups, duplicateGroupJSON{Sha1: r.Sha1.String, SizeBytes: r.SizeBytes})
			i = len(groups) - 1
			index[r.Sha1.String] = i
		}
		groups[i].Files = append(groups[i].Files, duplicateFileJSON{
			ID: r.ID, LibraryID: r.LibraryID, LibraryName: r.LibraryName, LibrarySource: r.LibrarySource,
			WorkID: r.WorkID.Int64, WorkTitle: r.WorkTitle, WorkKind: r.WorkKind, JavNumber: r.JavNumber,
			PosterID: r.PosterID, FileName: r.FileName, RelativePath: r.RelativePath,
			SizeBytes: r.SizeBytes, DurationSec: r.DurationSec.Int64,
			Width: r.Width.Int64, Height: r.Height.Int64, CreatedAt: r.CreatedAt,
		})
	}
	for i := range groups {
		groups[i].Count = len(groups[i].Files)
		if groups[i].Count > 1 {
			groups[i].WastedBytes = groups[i].SizeBytes * int64(groups[i].Count-1)
		}
	}
	return groups
}

func (s *server) handleListDuplicateMedia(w http.ResponseWriter, r *http.Request) {
	rows, err := s.q.ListDuplicateMediaFiles(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	groups := duplicateGroups(rows)
	var wasted, files int64
	for _, g := range groups {
		wasted += g.WastedBytes
		files += int64(g.Count)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": groups, "total_groups": len(groups), "total_files": files, "wasted_bytes": wasted,
	})
}

type resolveDuplicateRequest struct {
	KeepFileID    int64   `json:"keep_file_id"`
	DeleteFileIDs []int64 `json:"delete_file_ids"`
}

type resolveDuplicateItem struct {
	FileID int64  `json:"file_id"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
}

func (s *server) handleResolveDuplicateMedia(w http.ResponseWriter, r *http.Request) {
	var req resolveDuplicateRequest
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.KeepFileID <= 0 || len(req.DeleteFileIDs) == 0 || len(req.DeleteFileIDs) > 100 {
		writeError(w, http.StatusBadRequest, "keep_file_id and 1-100 delete_file_ids are required")
		return
	}
	ctx := r.Context()
	keep, err := s.q.GetMediaFile(ctx, req.KeepFileID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (keep.Valid == 0 || keep.FileKind != "video")) {
		writeError(w, http.StatusNotFound, "keep file not found or not a valid video")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !keep.Sha1.Valid || keep.Sha1.String == "" {
		writeError(w, http.StatusBadRequest, "keep file has no content hash")
		return
	}
	seen := map[int64]bool{req.KeepFileID: true}
	results := make([]resolveDuplicateItem, 0, len(req.DeleteFileIDs))
	deleted, failed := 0, 0
	for _, fid := range req.DeleteFileIDs {
		if fid <= 0 || seen[fid] {
			results = append(results, resolveDuplicateItem{FileID: fid, Error: "duplicate or invalid file id"})
			failed++
			continue
		}
		seen[fid] = true
		f, ferr := s.q.GetMediaFile(ctx, fid)
		if errors.Is(ferr, sql.ErrNoRows) || (ferr == nil && (f.Valid == 0 || f.FileKind != "video")) {
			results = append(results, resolveDuplicateItem{FileID: fid, Error: "file not found or not a valid video"})
			failed++
			continue
		}
		if ferr != nil {
			results = append(results, resolveDuplicateItem{FileID: fid, Error: ferr.Error()})
			failed++
			continue
		}
		if !f.Sha1.Valid || f.Sha1.String != keep.Sha1.String {
			results = append(results, resolveDuplicateItem{FileID: fid, Error: "file is not in the same duplicate group"})
			failed++
			continue
		}
		lib, lerr := s.q.GetLibrary(ctx, f.LibraryID)
		if lerr != nil {
			results = append(results, resolveDuplicateItem{FileID: fid, Error: lerr.Error()})
			failed++
			continue
		}
		if derr := s.deleteMediaFile(ctx, f, lib); derr != nil {
			results = append(results, resolveDuplicateItem{FileID: fid, Error: opErrorMessage(derr)})
			failed++
			continue
		}
		results = append(results, resolveDuplicateItem{FileID: fid, OK: true})
		deleted++
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": failed == 0, "keep_file_id": req.KeepFileID,
		"deleted": deleted, "failed": failed, "results": results,
	})
}
