package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"sort"

	"log/slog"

	"github.com/neodeng23/Vela/core/c115"
	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/naming"
	"github.com/neodeng23/Vela/core/scan"
)

func writeFileOpError(w http.ResponseWriter, err error) {
	switch {
	case c115.IsKind(err, c115.KindDuplicate):
		writeError(w, http.StatusConflict, err.Error())
	case c115.IsKind(err, c115.KindAuth):
		writeError(w, http.StatusBadGateway, err.Error())
	case c115.IsKind(err, c115.KindRisk):
		writeError(w, http.StatusTooManyRequests, err.Error())
	default:
		writeError(w, http.StatusBadGateway, err.Error())
	}
}

func validFileName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`) && !strings.ContainsRune(name, 0)
}

func pathWithin(root, full string) bool {
	rootClean := filepath.Clean(root)
	fullClean := filepath.Clean(full)
	return fullClean == rootClean || strings.HasPrefix(fullClean, rootClean+string(os.PathSeparator))
}

// handleFileRename renames one media file: 115 uses files/batch_rename
// (same extension only), local uses os.Rename; the media_file row follows.
func (s *server) handleFileRename(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid file id")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := jsonDecoderBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	name := strings.TrimSpace(req.Name)
	if !validFileName(name) {
		writeError(w, http.StatusBadRequest, "invalid file name")
		return
	}
	ctx := r.Context()
	f, err := s.q.GetMediaFile(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && f.Valid == 0) {
		writeError(w, http.StatusNotFound, "media file not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	lib, err := s.q.GetLibrary(ctx, f.LibraryID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !strings.EqualFold(filepath.Ext(f.FileName), filepath.Ext(name)) {
		writeError(w, http.StatusBadRequest, "extension cannot be changed")
		return
	}
	relDir := path.Dir(f.RelativePath)
	newRel := name
	if relDir != "." && relDir != "/" && relDir != "" {
		newRel = relDir + "/" + name
	}
	switch lib.Source {
	case "115":
		cli := s.files115()
		if cli == nil {
			writeError(w, http.StatusServiceUnavailable, "115 is not configured")
			return
		}
		fid := f.Cid.String
		if fid == "" {
			writeError(w, http.StatusConflict, "file has no 115 cid")
			return
		}
		if err := cli.Rename(ctx, fid, name); err != nil {
			writeFileOpError(w, err)
			return
		}
	case "local":
		oldFull := filepath.Join(lib.RootPath.String, filepath.FromSlash(f.RelativePath))
		if err := os.Rename(oldFull, filepath.Join(filepath.Dir(oldFull), name)); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	default:
		writeError(w, http.StatusBadGateway, "unsupported library source")
		return
	}
	if err := s.q.UpdateMediaFileLocation(ctx, model.UpdateMediaFileLocationParams{
		LibraryID: f.LibraryID, ParentCid: f.ParentCid, RelativePath: newRel, FileName: name, ID: f.ID,
	}); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// A rename is usually a correction of the number/title: re-parse and
	// re-match this file right away instead of waiting for the next scan.
	if err := (&scan.Scanner{Q: s.q}).RematchFile(ctx, lib, f.ID); err != nil {
		slog.Warn("rematch after rename failed", "file", f.ID, "err", err)
	}
	newWorkID, workChanged := f.WorkID, false
	if updated, gerr := s.q.GetMediaFile(ctx, f.ID); gerr == nil {
		if updated.WorkID.Valid != f.WorkID.Valid || (updated.WorkID.Valid && updated.WorkID.Int64 != f.WorkID.Int64) {
			workChanged = true
		}
		newWorkID = updated.WorkID
	}
	var workIDOut any
	if newWorkID.Valid {
		workIDOut = newWorkID.Int64
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "file_name": name, "relative_path": newRel,
		"work_id": workIDOut, "work_changed": workChanged,
	})
}

type httpStatusError struct {
	status int
	msg    string
}

func (e *httpStatusError) Error() string { return e.msg }

func writeOpError(w http.ResponseWriter, err error) {
	var he *httpStatusError
	if errors.As(err, &he) {
		writeError(w, he.status, he.msg)
		return
	}
	writeFileOpError(w, err)
}

// deleteMediaFile deletes one file at its source (115 recycle bin / local
// os.Remove), marks the media_file row invalid and prunes the work once no
// valid file is left — a deleted file takes its record with it (no orphan
// works). Returns true when the work was deleted.
func (s *server) deleteMediaFile(ctx context.Context, f model.MediaFile, lib model.Library) (bool, error) {
	switch lib.Source {
	case "115":
		cli := s.files115()
		if cli == nil {
			return false, &httpStatusError{http.StatusServiceUnavailable, "115 is not configured"}
		}
		fid := f.Cid.String
		if fid == "" {
			return false, &httpStatusError{http.StatusConflict, "file has no 115 cid"}
		}
		if err := cli.Delete(ctx, []string{fid}, f.ParentCid.String); err != nil {
			return false, err
		}
	case "local":
		full := filepath.Join(lib.RootPath.String, filepath.FromSlash(f.RelativePath))
		if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
			return false, &httpStatusError{http.StatusInternalServerError, err.Error()}
		}
	default:
		return false, &httpStatusError{http.StatusBadGateway, "unsupported library source"}
	}
	if err := s.q.MarkMediaFileInvalid(ctx, f.ID); err != nil {
		return false, &httpStatusError{http.StatusInternalServerError, err.Error()}
	}
	if f.FileKind == "image" {
		s.removeImageThumbs(f.ID)
	}
	if !f.WorkID.Valid {
		return false, nil
	}
	deleted, err := s.q.PruneOrphanWork(ctx, f.WorkID.Int64)
	if err != nil {
		slog.Warn("prune orphan work failed", "work", f.WorkID.Int64, "err", err)
		return false, nil
	}
	return deleted, nil
}

// handleFileDelete deletes one media file: 115 goes to the recycle bin
// (rb/delete), local is os.Remove; the media_file row is marked invalid.
func (s *server) handleFileDelete(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid file id")
		return
	}
	ctx := r.Context()
	f, err := s.q.GetMediaFile(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && f.Valid == 0) {
		writeError(w, http.StatusNotFound, "media file not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	lib, err := s.q.GetLibrary(ctx, f.LibraryID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	workDeleted, err := s.deleteMediaFile(ctx, f, lib)
	if err != nil {
		writeOpError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "work_deleted": workDeleted})
}

// relativePathFor115Move rebuilds the moved file's relative path inside the
// target library: the 115 category chain for targetCID is walked and the
// library root's own chain is trimmed off the front. Falls back to the bare
// file name when the chain cannot be resolved.
func (s *server) relativePathFor115Move(ctx context.Context, cli files115, targetCID, rootCID, fileName string) string {
	chain := func(cid string) ([]string, bool) {
		if cid == "" {
			return nil, false
		}
		name, ancestors, err := cli.CategoryPath(ctx, cid)
		if err != nil || name == "" {
			return nil, false
		}
		out := make([]string, 0, len(ancestors)+1)
		for _, a := range ancestors {
			out = append(out, a.Name)
		}
		return append(out, name), true
	}
	tChain, ok := chain(targetCID)
	if !ok {
		return fileName
	}
	if rootCID == "" || targetCID == rootCID {
		return fileName
	}
	rChain, ok := chain(rootCID)
	if !ok || len(rChain) == 0 || len(rChain) > len(tChain) {
		return fileName
	}
	for i := range rChain {
		if rChain[i] != tChain[i] {
			return fileName
		}
	}
	parts := append(append([]string{}, tChain[len(rChain):]...), fileName)
	return strings.Join(parts, "/")
}

// rematchMovedFile re-parses and re-matches one media_file after its library
// or path changed. The move itself already succeeded, so failures are logged
// rather than failing the request.
func (s *server) rematchMovedFile(ctx context.Context, lib model.Library, fileID int64) {
	if err := (&scan.Scanner{Q: s.q}).RematchFile(ctx, lib, fileID); err != nil {
		slog.Warn("rematch after move failed", "file", fileID, "err", err)
	}
}

// moveMediaFile moves one file to targetLibraryID (or its current library)
// and folder (115 targetCID / local targetPath), updating media_file.
func (s *server) moveMediaFile(ctx context.Context, f model.MediaFile, lib model.Library, targetLibraryID int64, targetCID, targetPath string) (map[string]any, error) {
	if targetLibraryID <= 0 {
		targetLibraryID = f.LibraryID
	}
	tlib, err := s.q.GetLibrary(ctx, targetLibraryID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, &httpStatusError{http.StatusNotFound, "target library not found"}
	}
	if err != nil {
		return nil, &httpStatusError{http.StatusInternalServerError, err.Error()}
	}
	if lib.Source != tlib.Source {
		return nil, &httpStatusError{http.StatusBadRequest, "cannot move between 115 and local libraries"}
	}
	switch lib.Source {
	case "115":
		cli := s.files115()
		if cli == nil {
			return nil, &httpStatusError{http.StatusServiceUnavailable, "115 is not configured"}
		}
		fid := f.Cid.String
		if fid == "" {
			return nil, &httpStatusError{http.StatusConflict, "file has no 115 cid"}
		}
		cid := strings.TrimSpace(targetCID)
		if cid == "" {
			cid = tlib.RootCid.String
		}
		if cid == "" {
			return nil, &httpStatusError{http.StatusBadRequest, "target_cid or a 115 target library is required"}
		}
		if err := cli.Move(ctx, []string{fid}, cid); err != nil {
			return nil, err
		}
		newRel := s.relativePathFor115Move(ctx, cli, cid, tlib.RootCid.String, f.FileName)
		if err := s.q.UpdateMediaFileLocation(ctx, model.UpdateMediaFileLocationParams{
			LibraryID:    targetLibraryID,
			ParentCid:    sql.NullString{String: cid, Valid: true},
			RelativePath: newRel, FileName: f.FileName, ID: f.ID,
		}); err != nil {
			return nil, &httpStatusError{http.StatusInternalServerError, err.Error()}
		}
		s.rematchMovedFile(ctx, tlib, f.ID)
		return map[string]any{"ok": true, "library_id": targetLibraryID, "parent_cid": cid, "relative_path": newRel}, nil
	case "local":
		root := tlib.RootPath.String
		if root == "" {
			return nil, &httpStatusError{http.StatusBadGateway, "target library has no root path"}
		}
		targetDirRel := strings.TrimSpace(targetPath)
		targetDir := filepath.Join(root, filepath.FromSlash(targetDirRel))
		if !pathWithin(root, targetDir) {
			return nil, &httpStatusError{http.StatusBadRequest, "target path is outside the library root"}
		}
		oldFull := filepath.Join(lib.RootPath.String, filepath.FromSlash(f.RelativePath))
		newFull := filepath.Join(targetDir, f.FileName)
		if err := os.Rename(oldFull, newFull); err != nil {
			return nil, &httpStatusError{http.StatusInternalServerError, err.Error()}
		}
		newRel := f.FileName
		if rel := filepath.ToSlash(filepath.Clean(filepath.Join(targetDirRel, f.FileName))); rel != "." {
			newRel = rel
		}
		if err := s.q.UpdateMediaFileLocation(ctx, model.UpdateMediaFileLocationParams{
			LibraryID: targetLibraryID, ParentCid: sql.NullString{}, RelativePath: newRel, FileName: f.FileName, ID: f.ID,
		}); err != nil {
			return nil, &httpStatusError{http.StatusInternalServerError, err.Error()}
		}
		s.rematchMovedFile(ctx, tlib, f.ID)
		return map[string]any{"ok": true, "library_id": targetLibraryID, "relative_path": newRel}, nil
	default:
		return nil, &httpStatusError{http.StatusBadGateway, "unsupported library source"}
	}
}

// handleFileMove moves one media file into a target library / folder: 115
// uses files/move (fids + destination cid), local uses os.Rename. Cross-library
// moves update media_file.library_id.
func (s *server) handleFileMove(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid file id")
		return
	}
	var req struct {
		TargetLibraryID int64  `json:"target_library_id"`
		TargetCID       string `json:"target_cid"`
		TargetPath      string `json:"target_path"`
	}
	if err := jsonDecoderBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	ctx := r.Context()
	f, err := s.q.GetMediaFile(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && f.Valid == 0) {
		writeError(w, http.StatusNotFound, "media file not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	lib, err := s.q.GetLibrary(ctx, f.LibraryID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	out, err := s.moveMediaFile(ctx, f, lib, req.TargetLibraryID, req.TargetCID, req.TargetPath)
	if err != nil {
		writeOpError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handle115Browse lists every subdirectory under a 115 cid (move / mkdir
// picker). 115 pages its listing, so one call silently cuts large folders
// (e.g. J has ~300 performer folders) — page through until the total is read.
func (s *server) handle115Browse(w http.ResponseWriter, r *http.Request) {
	cli := s.files115()
	if cli == nil {
		writeError(w, http.StatusServiceUnavailable, "115 is not configured")
		return
	}
	cid := strings.TrimSpace(r.URL.Query().Get("cid"))
	if cid == "" {
		cid = "0"
	}
	var entries []c115.Entry
	offset := 0
	for {
		page, total, err := cli.ListDir(r.Context(), cid, offset, 1150)
		if err != nil {
			writeFileOpError(w, err)
			return
		}
		entries = append(entries, page...)
		offset += len(page)
		if len(page) == 0 || offset >= total {
			break
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return naming.CompareFolderNames(entries[i].Name, entries[j].Name) < 0 })
	dirs := []map[string]any{}
	for _, e := range entries {
		if e.IsDir {
			dirs = append(dirs, map[string]any{"id": e.ID, "name": e.Name})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"cid": cid, "dirs": dirs})
}

// handle115CategoryPath returns one 115 directory's own name and its ancestor
// chain (cid + name, root first). The move dialog uses it to rebuild its
// breadcrumb after jumping to a folder found by the all-library folder search.
func (s *server) handle115CategoryPath(w http.ResponseWriter, r *http.Request) {
	cid := strings.TrimSpace(r.URL.Query().Get("cid"))
	if cid == "" {
		writeError(w, http.StatusBadRequest, "cid is required")
		return
	}
	cli := s.files115()
	if cli == nil {
		writeError(w, http.StatusServiceUnavailable, "115 is not configured")
		return
	}
	name, ancestors, err := cli.CategoryPath(r.Context(), cid)
	if err != nil {
		writeFileOpError(w, err)
		return
	}
	chain := make([]map[string]any, 0, len(ancestors))
	for _, a := range ancestors {
		chain = append(chain, map[string]any{"cid": a.ID, "name": a.Name})
	}
	writeJSON(w, http.StatusOK, map[string]any{"cid": cid, "name": name, "ancestors": chain})
}

// handleFSBrowse lists subdirectories under a local library directory.
func (s *server) handleFSBrowse(w http.ResponseWriter, r *http.Request) {
	libID, err := strconv.ParseInt(r.URL.Query().Get("library_id"), 10, 64)
	if err != nil || libID <= 0 {
		writeError(w, http.StatusBadRequest, "library_id is required")
		return
	}
	lib, err := s.q.GetLibrary(r.Context(), libID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if lib.Source != "local" {
		writeError(w, http.StatusBadRequest, "not a local library")
		return
	}
	root := lib.RootPath.String
	rel := strings.TrimSpace(r.URL.Query().Get("path"))
	dir := filepath.Join(root, filepath.FromSlash(rel))
	if !pathWithin(root, dir) {
		writeError(w, http.StatusBadRequest, "path is outside the library root")
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		writeError(w, http.StatusNotFound, "directory not found")
		return
	}
	dirs := []string{}
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, e.Name())
		}
	}
	sort.SliceStable(dirs, func(i, j int) bool { return naming.CompareFolderNames(dirs[i], dirs[j]) < 0 })
	writeJSON(w, http.StatusOK, map[string]any{"path": filepath.ToSlash(rel), "dirs": dirs})
}

// handleCreateFolder creates a subdirectory in a library (115 files/add or
// local os.MkdirAll).
func (s *server) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LibraryID  int64  `json:"library_id"`
		ParentCID  string `json:"parent_cid"`
		ParentPath string `json:"parent_path"`
		Name       string `json:"name"`
	}
	if err := jsonDecoderBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	name := strings.TrimSpace(req.Name)
	if !validFileName(name) {
		writeError(w, http.StatusBadRequest, "invalid folder name")
		return
	}
	ctx := r.Context()
	lib, err := s.q.GetLibrary(ctx, req.LibraryID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	switch lib.Source {
	case "115":
		cli := s.files115()
		if cli == nil {
			writeError(w, http.StatusServiceUnavailable, "115 is not configured")
			return
		}
		parent := strings.TrimSpace(req.ParentCID)
		if parent == "" {
			parent = lib.RootCid.String
		}
		if parent == "" {
			writeError(w, http.StatusBadRequest, "parent_cid or a 115 library root is required")
			return
		}
		id, err := cli.Mkdir(ctx, parent, name)
		if err != nil {
			writeFileOpError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "name": name})
	case "local":
		root := lib.RootPath.String
		parent := filepath.Join(root, filepath.FromSlash(req.ParentPath))
		if !pathWithin(root, parent) {
			writeError(w, http.StatusBadRequest, "parent path is outside the library root")
			return
		}
		full := filepath.Join(parent, name)
		if err := os.MkdirAll(full, 0o755); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		rel, _ := filepath.Rel(root, full)
		writeJSON(w, http.StatusOK, map[string]any{"path": filepath.ToSlash(rel), "name": name})
	default:
		writeError(w, http.StatusBadGateway, "unsupported library source")
	}
}
