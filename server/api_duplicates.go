package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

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
	dismissed, _ := s.q.ListDuplicateDismissals(r.Context(), "media")
	skip := map[string]bool{}
	for _, k := range dismissed {
		skip[k] = true
	}
	visible := make([]duplicateGroupJSON, 0, len(groups))
	ignored := 0
	for _, g := range groups {
		if skip[g.Sha1] {
			ignored++
			continue
		}
		visible = append(visible, g)
	}
	var wasted, files int64
	for _, g := range visible {
		wasted += g.WastedBytes
		files += int64(g.Count)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": visible, "total_groups": len(visible), "total_files": files,
		"wasted_bytes": wasted, "ignored_groups": ignored,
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
	results, deleted, failed := s.deleteDuplicateFiles(ctx, req.KeepFileID, req.DeleteFileIDs, func(f model.MediaFile) bool {
		return f.Sha1.Valid && f.Sha1.String == keep.Sha1.String
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": failed == 0, "keep_file_id": req.KeepFileID,
		"deleted": deleted, "failed": failed, "results": results,
	})
}

// deleteDuplicateFiles deletes the given files after confirming each one is a
// valid video that belongs to the same duplicate group as keepFileID (the
// belongs callback encodes the group predicate).
func (s *server) deleteDuplicateFiles(ctx context.Context, keepFileID int64, deleteIDs []int64, belongs func(model.MediaFile) bool) ([]resolveDuplicateItem, int, int) {
	seen := map[int64]bool{keepFileID: true}
	results := make([]resolveDuplicateItem, 0, len(deleteIDs))
	deleted, failed := 0, 0
	for _, fid := range deleteIDs {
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
		if !belongs(f) {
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
		if _, derr := s.deleteMediaFile(ctx, f, lib); derr != nil {
			results = append(results, resolveDuplicateItem{FileID: fid, Error: opErrorMessage(derr)})
			failed++
			continue
		}
		results = append(results, resolveDuplicateItem{FileID: fid, OK: true})
		deleted++
	}
	return results, deleted, failed
}

// workDuplicateGroupJSON is a group of valid video files that all belong to
// the same scraped film: either several files under one work, or works that
// resolve to the same identity (jav_number / tmdb_id / imdb_id / scrape id).
type workDuplicateGroupJSON struct {
	Key         string              `json:"key"`
	Reason      string              `json:"reason"`
	Title       string              `json:"title"`
	Kind        string              `json:"kind,omitempty"`
	JavNumber   string              `json:"jav_number,omitempty"`
	Count       int                 `json:"count"`
	SizeBytes   int64               `json:"size_bytes"`
	WastedBytes int64               `json:"wasted_bytes"`
	Files       []duplicateFileJSON `json:"files"`
}

type dupFileEntry struct {
	file duplicateFileJSON
	work int64
	sha1 string
	keys []string
}

type dupUnionFind struct {
	parent []int
}

func (u *dupUnionFind) find(i int) int {
	for u.parent[i] != i {
		u.parent[i] = u.parent[u.parent[i]]
		i = u.parent[i]
	}
	return i
}

func (u *dupUnionFind) union(a, b int) {
	ra, rb := u.find(a), u.find(b)
	if ra == rb {
		return
	}
	if ra < rb {
		u.parent[rb] = ra
	} else {
		u.parent[ra] = rb
	}
}

// listWorkDuplicateGroups groups valid video files by scraped work identity.
// The identity keys are: the work itself, its jav_number, tmdb_id, imdb_id and
// any ok scrape_record source id. Files sharing any key are one group.
func (s *server) listWorkDuplicateGroups(ctx context.Context) ([]workDuplicateGroupJSON, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT mf.id, mf.library_id, l.name, l.source, COALESCE(mf.work_id, 0), COALESCE(w.title, ''), COALESCE(w.kind, ''),
       COALESCE(w.jav_number, ''), COALESCE(w.tmdb_id, ''), COALESCE(w.imdb_id, ''), COALESCE(mf.sha1, ''),
       COALESCE((SELECT i.id FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0),
       mf.file_name, mf.relative_path, mf.size_bytes, COALESCE(mf.duration_sec, 0),
       COALESCE(mf.width, 0), COALESCE(mf.height, 0), mf.created_at
FROM media_file mf
JOIN library l ON l.id = mf.library_id
LEFT JOIN work w ON w.id = mf.work_id
WHERE mf.valid = 1 AND mf.file_kind = 'video'
ORDER BY mf.work_id, mf.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var entries []dupFileEntry
	for rows.Next() {
		var e dupFileEntry
		var f duplicateFileJSON
		var workID, posterID, dur, w, h int64
		var jav, tmdb, imdb, sha string
		if err := rows.Scan(&f.ID, &f.LibraryID, &f.LibraryName, &f.LibrarySource, &workID, &f.WorkTitle, &f.WorkKind,
			&jav, &tmdb, &imdb, &sha, &posterID, &f.FileName, &f.RelativePath, &f.SizeBytes, &dur, &w, &h, &f.CreatedAt); err != nil {
			return nil, err
		}
		f.WorkID = workID
		f.JavNumber = jav
		f.PosterID = posterID
		f.DurationSec = dur
		f.Width = w
		f.Height = h
		e.file = f
		e.work = workID
		e.sha1 = sha
		if workID > 0 {
			e.keys = append(e.keys, "work:"+itoa64(workID))
		}
		if j := normJavNumber(jav); j != "" {
			e.keys = append(e.keys, "jav:"+j)
		}
		if tmdb != "" {
			e.keys = append(e.keys, "tmdb:"+tmdb)
		}
		if imdb != "" {
			e.keys = append(e.keys, "imdb:"+imdb)
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// scrape_record identities (source + source id) shared across works.
	srcKeys := map[int64][]string{}
	if sr, serr := s.db.QueryContext(ctx, `SELECT work_id, source, source_id FROM scrape_record WHERE status = 'ok' AND COALESCE(source_id, '') != ''`); serr == nil {
		for sr.Next() {
			var wid int64
			var source, sid string
			if sr.Scan(&wid, &source, &sid) == nil && wid > 0 {
				srcKeys[wid] = append(srcKeys[wid], "src:"+source+":"+sid)
			}
		}
		sr.Close()
	}
	for i := range entries {
		if extra := srcKeys[entries[i].work]; len(extra) > 0 {
			entries[i].keys = append(entries[i].keys, extra...)
		}
	}
	uf := &dupUnionFind{parent: make([]int, len(entries))}
	for i := range uf.parent {
		uf.parent[i] = i
	}
	firstByKey := map[string]int{}
	for i, e := range entries {
		for _, k := range e.keys {
			if prev, ok := firstByKey[k]; ok {
				uf.union(prev, i)
			} else {
				firstByKey[k] = i
			}
		}
	}
	members := map[int][]int{}
	for i := range entries {
		r := uf.find(i)
		members[r] = append(members[r], i)
	}
	groups := []workDuplicateGroupJSON{}
	for root, idxs := range members {
		if len(idxs) < 2 {
			continue
		}
		g := workDuplicateGroupJSON{Files: make([]duplicateFileJSON, 0, len(idxs))}
		sameWork := true
		firstWork := entries[idxs[0]].work
		var maxSize int64
		for _, i := range idxs {
			e := entries[i]
			g.Files = append(g.Files, e.file)
			g.SizeBytes += e.file.SizeBytes
			if e.file.SizeBytes > maxSize {
				maxSize = e.file.SizeBytes
			}
			if e.work != firstWork || e.work == 0 {
				sameWork = false
			}
		}
		g.Count = len(g.Files)
		g.WastedBytes = g.SizeBytes - maxSize
		g.Title = g.Files[0].WorkTitle
		g.Kind = g.Files[0].WorkKind
		g.JavNumber = g.Files[0].JavNumber
		if sameWork {
			g.Key = "work:" + itoa64(firstWork)
			g.Reason = classifySameWorkGroup(idxs, entries)
			if g.Reason == "multi_disc" {
				g.WastedBytes = 0
			}
		} else {
			g.Reason = "same_film"
			g.Key = entries[idxs[0]].keys[0]
		}
		if g.Key == "" {
			g.Key = "group:" + itoa64(int64(root))
		}
		groups = append(groups, g)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].WastedBytes != groups[j].WastedBytes {
			return groups[i].WastedBytes > groups[j].WastedBytes
		}
		return groups[i].Key < groups[j].Key
	})
	return groups, nil
}

func (s *server) handleListWorkDuplicateMedia(w http.ResponseWriter, r *http.Request) {
	groups, err := s.listWorkDuplicateGroups(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	dismissed, _ := s.q.ListDuplicateDismissals(r.Context(), "works")
	skip := map[string]bool{}
	for _, k := range dismissed {
		skip[k] = true
	}
	dups := make([]workDuplicateGroupJSON, 0, len(groups))
	multi := make([]workDuplicateGroupJSON, 0)
	var wasted, files int64
	ignored := 0
	for _, g := range groups {
		if skip[g.Key] {
			ignored++
			continue
		}
		if g.Reason == "multi_disc" {
			multi = append(multi, g)
			continue
		}
		dups = append(dups, g)
		wasted += g.WastedBytes
		files += int64(g.Count)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": dups, "multi_disc_items": multi,
		"total_groups": len(dups), "total_files": files, "wasted_bytes": wasted,
		"multi_disc_groups": len(multi), "ignored_groups": ignored,
	})
}

// handleDismissDuplicate records "not duplicates (keep all)" for one group so
// it stops showing up in the duplicate list; restore clears dismissals.
func (s *server) handleDismissDuplicate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind string `json:"kind"`
		Key  string `json:"key"`
	}
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if (req.Kind != "media" && req.Kind != "works") || strings.TrimSpace(req.Key) == "" {
		writeError(w, http.StatusBadRequest, "kind (media|works) and key are required")
		return
	}
	if err := s.q.InsertDuplicateDismissal(r.Context(), model.InsertDuplicateDismissalParams{
		Kind: req.Kind, GroupKey: req.Key, CreatedAt: model.Now(),
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *server) handleRestoreDuplicates(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if kind != "media" && kind != "works" {
		writeError(w, http.StatusBadRequest, "kind (media|works) is required")
		return
	}
	key := r.URL.Query().Get("key")
	var err error
	if key != "" {
		err = s.q.DeleteDuplicateDismissal(r.Context(), model.DeleteDuplicateDismissalParams{Kind: kind, GroupKey: key})
	} else {
		err = s.q.DeleteDuplicateDismissalsByKind(r.Context(), kind)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *server) handleResolveWorkDuplicateMedia(w http.ResponseWriter, r *http.Request) {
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
	groups, err := s.listWorkDuplicateGroups(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var groupFiles map[int64]bool
	for _, g := range groups {
		found := false
		for _, f := range g.Files {
			if f.ID == req.KeepFileID {
				found = true
				break
			}
		}
		if found {
			if g.Reason == "multi_disc" {
				writeError(w, http.StatusBadRequest, "multi-disc/multi-part files are not duplicates and cannot be deleted here")
				return
			}
			groupFiles = map[int64]bool{}
			for _, f := range g.Files {
				groupFiles[f.ID] = true
			}
			break
		}
	}
	if groupFiles == nil {
		writeError(w, http.StatusBadRequest, "keep file is not part of a same-film duplicate group")
		return
	}
	results, deleted, failed := s.deleteDuplicateFiles(ctx, req.KeepFileID, req.DeleteFileIDs, func(f model.MediaFile) bool {
		return groupFiles[f.ID]
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": failed == 0, "keep_file_id": req.KeepFileID,
		"deleted": deleted, "failed": failed, "results": results,
	})
}

// replaceDuplicateRequest: keep_file_id is the copy that survives,
// delete_file_id is the copy that gets deleted (the kept file then takes its
// place).
type replaceDuplicateRequest struct {
	KeepFileID   int64 `json:"keep_file_id"`
	DeleteFileID int64 `json:"delete_file_id"`
}

// handleReplaceWorkDuplicate replaces one file of a two-file same-film
// duplicate group with the other: the deleted copy is removed and the kept
// copy is moved to the deleted copy's exact location (library, folder and
// file name) through the storage's own API (115 move + rename, local
// os.Rename). The kept media_file row follows the file, so no rescan or
// rescrape is needed. Only two-file groups qualify.
func (s *server) handleReplaceWorkDuplicate(w http.ResponseWriter, r *http.Request) {
	var req replaceDuplicateRequest
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.KeepFileID <= 0 || req.DeleteFileID <= 0 || req.KeepFileID == req.DeleteFileID {
		writeError(w, http.StatusBadRequest, "keep_file_id and delete_file_id are required")
		return
	}
	ctx := r.Context()
	groups, err := s.listWorkDuplicateGroups(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	var groupFiles map[int64]bool
	groupCount := 0
	groupReason := ""
	for _, g := range groups {
		found := false
		for _, f := range g.Files {
			if f.ID == req.KeepFileID {
				found = true
				break
			}
		}
		if !found {
			continue
		}
		groupCount = g.Count
		groupReason = g.Reason
		groupFiles = map[int64]bool{}
		for _, f := range g.Files {
			groupFiles[f.ID] = true
		}
		break
	}
	if groupFiles == nil {
		writeError(w, http.StatusBadRequest, "keep file is not part of a same-film duplicate group")
		return
	}
	if groupReason == "multi_disc" {
		writeError(w, http.StatusBadRequest, "multi-disc/multi-part files are not duplicates and cannot be replaced")
		return
	}
	if groupCount != 2 || !groupFiles[req.DeleteFileID] {
		writeError(w, http.StatusBadRequest, "replace needs both files of a two-file duplicate group")
		return
	}
	keep, err := s.q.GetMediaFile(ctx, req.KeepFileID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (keep.Valid == 0 || keep.FileKind != "video")) {
		writeError(w, http.StatusNotFound, "keep file not found or not a valid video")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	del, err := s.q.GetMediaFile(ctx, req.DeleteFileID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (del.Valid == 0 || del.FileKind != "video")) {
		writeError(w, http.StatusNotFound, "delete file not found or not a valid video")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	libKeep, err := s.q.GetLibrary(ctx, keep.LibraryID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	libDel, err := s.q.GetLibrary(ctx, del.LibraryID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if libKeep.Source != libDel.Source {
		writeError(w, http.StatusBadRequest, "cannot replace across 115 and local libraries")
		return
	}
	if !strings.EqualFold(filepath.Ext(keep.FileName), filepath.Ext(del.FileName)) {
		writeError(w, http.StatusBadRequest, "file extensions differ; cannot rename the kept file to the deleted file's name")
		return
	}

	// 1) delete the copy being replaced (storage API + media_file invalid).
	workDeleted, err := s.deleteMediaFile(ctx, del, libDel)
	if err != nil {
		writeOpError(w, err)
		return
	}
	// 2) move the kept file to the deleted file's exact location.
	switch libDel.Source {
	case "115":
		cli := s.files115()
		if cli == nil {
			writeError(w, http.StatusServiceUnavailable, "115 is not configured")
			return
		}
		fid := keep.Cid.String
		if fid == "" {
			writeError(w, http.StatusConflict, "file has no 115 cid")
			return
		}
		targetCID := del.ParentCid.String
		if targetCID == "" {
			writeError(w, http.StatusConflict, "deleted file has no 115 folder")
			return
		}
		if keep.ParentCid.String != targetCID {
			if err := cli.Move(ctx, []string{fid}, targetCID); err != nil {
				writeFileOpError(w, err)
				return
			}
		}
		if keep.FileName != del.FileName {
			if err := cli.Rename(ctx, fid, del.FileName); err != nil {
				writeFileOpError(w, err)
				return
			}
		}
	case "local":
		oldFull := filepath.Join(libKeep.RootPath.String, filepath.FromSlash(keep.RelativePath))
		newFull := filepath.Join(libDel.RootPath.String, filepath.FromSlash(del.RelativePath))
		if err := os.Rename(oldFull, newFull); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		// (library_id, relative_path) is unique for local rows: the
		// invalidated row's path must be freed before the kept row takes it.
		if _, err := s.db.ExecContext(ctx, `DELETE FROM media_file WHERE id = ?`, del.ID); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	default:
		writeError(w, http.StatusBadGateway, "unsupported library source")
		return
	}
	// 3) the kept row follows the file to its new location (same work and the
	// same name the deleted duplicate already had — nothing to re-parse).
	if err := s.q.UpdateMediaFileLocation(ctx, model.UpdateMediaFileLocationParams{
		LibraryID: del.LibraryID, ParentCid: del.ParentCid, RelativePath: del.RelativePath, FileName: del.FileName, ID: keep.ID,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE play_progress SET media_file_id = ? WHERE media_file_id = ?`, keep.ID, del.ID); err != nil {
		slog.Warn("repoint play_progress after replace failed", "keep", keep.ID, "deleted", del.ID, "err", err)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "keep_file_id": keep.ID, "deleted_file_id": del.ID,
		"library_id": del.LibraryID, "relative_path": del.RelativePath, "file_name": del.FileName,
		"work_deleted": workDeleted,
	})
}

var multiPartNameRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:cd|disc|disk|part|pt)[\s._-]?0*\d+|(?:whole|hd|part|pt|cd|disc|disk)[-_ ]?\d+$|[-_ ]\d{1,2}(?:[-_. ]|$)|\d[a-d]$`)

// looksMultiPartFile reports whether a file name looks like one part/disc of a
// multi-part video (cd1, part2, -1-, _3, trailing A/B/C after digits).
func looksMultiPartFile(name string) bool {
	stem := name
	if i := strings.LastIndex(stem, "."); i > 0 {
		stem = stem[:i]
	}
	return multiPartNameRe.MatchString(stem)
}

// classifySameWorkGroup distinguishes a multi-disc/multi-part work (files are
// different segments of one work) from a same-work duplicate (two copies of
// the same video under one work): identical content hashes or near-identical
// duration/size count as duplicates; part-like names or differing durations
// are multi-disc.
func classifySameWorkGroup(idxs []int, entries []dupFileEntry) string {
	for i := 0; i < len(idxs); i++ {
		for j := i + 1; j < len(idxs); j++ {
			a, b := entries[idxs[i]], entries[idxs[j]]
			if a.sha1 != "" && a.sha1 == b.sha1 {
				return "same_work"
			}
		}
	}
	for _, i := range idxs {
		if looksMultiPartFile(entries[i].file.FileName) {
			return "multi_disc"
		}
	}
	minDur, maxDur, durCount := int64(0), int64(0), 0
	for _, i := range idxs {
		d := entries[i].file.DurationSec
		if d <= 0 {
			continue
		}
		durCount++
		if minDur == 0 || d < minDur {
			minDur = d
		}
		if d > maxDur {
			maxDur = d
		}
	}
	if durCount == 0 {
		// no probe durations to tell parts apart: keep it as a duplicate group
		// so the user can decide (or dismiss it as "not duplicates").
		return "same_work"
	}
	tolerance := int64(1)
	if maxDur >= 120 {
		tolerance = 5
	}
	if durCount >= 2 && maxDur-minDur <= tolerance {
		// all copies have the same runtime: duplicate encodes/copies.
		return "same_work"
	}
	return "multi_disc"
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func itoa64(v int64) string {
	return strconv.FormatInt(v, 10)
}

// normJavNumber upper-cases a jav number for duplicate identity matching.
func normJavNumber(v string) string {
	out := make([]rune, 0, len(v))
	for _, r := range v {
		switch r {
		case ' ', '\t', '-', '_':
			continue
		}
		if r >= 'a' && r <= 'z' {
			r = r - 'a' + 'A'
		}
		out = append(out, r)
	}
	return string(out)
}
