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

	"github.com/neodeng23/Vela/core/c115"
	"github.com/neodeng23/Vela/core/model"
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
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "file_name": name, "relative_path": newRel})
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
		if err := cli.Delete(ctx, []string{fid}, f.ParentCid.String); err != nil {
			writeFileOpError(w, err)
			return
		}
	case "local":
		full := filepath.Join(lib.RootPath.String, filepath.FromSlash(f.RelativePath))
		if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	default:
		writeError(w, http.StatusBadGateway, "unsupported library source")
		return
	}
	if err := s.q.MarkMediaFileInvalid(ctx, id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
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
	targetLibID := req.TargetLibraryID
	if targetLibID <= 0 {
		targetLibID = f.LibraryID
	}
	tlib, err := s.q.GetLibrary(ctx, targetLibID)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "target library not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if lib.Source != tlib.Source {
		writeError(w, http.StatusBadRequest, "cannot move between 115 and local libraries")
		return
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
		targetCID := strings.TrimSpace(req.TargetCID)
		if targetCID == "" {
			targetCID = tlib.RootCid.String
		}
		if targetCID == "" {
			writeError(w, http.StatusBadRequest, "target_cid or a 115 target library is required")
			return
		}
		if err := cli.Move(ctx, []string{fid}, targetCID); err != nil {
			writeFileOpError(w, err)
			return
		}
		newRel := s.relativePathFor115Move(ctx, cli, targetCID, tlib.RootCid.String, f.FileName)
		if err := s.q.UpdateMediaFileLocation(ctx, model.UpdateMediaFileLocationParams{
			LibraryID:    targetLibID,
			ParentCid:    sql.NullString{String: targetCID, Valid: true},
			RelativePath: newRel, FileName: f.FileName, ID: f.ID,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "library_id": targetLibID, "parent_cid": targetCID, "relative_path": newRel})
	case "local":
		root := tlib.RootPath.String
		if root == "" {
			writeError(w, http.StatusBadGateway, "target library has no root path")
			return
		}
		targetDirRel := strings.TrimSpace(req.TargetPath)
		targetDir := filepath.Join(root, filepath.FromSlash(targetDirRel))
		if !pathWithin(root, targetDir) {
			writeError(w, http.StatusBadRequest, "target path is outside the library root")
			return
		}
		oldFull := filepath.Join(lib.RootPath.String, filepath.FromSlash(f.RelativePath))
		newFull := filepath.Join(targetDir, f.FileName)
		if err := os.Rename(oldFull, newFull); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		newRel := f.FileName
		if rel := filepath.ToSlash(filepath.Clean(filepath.Join(targetDirRel, f.FileName))); rel != "." {
			newRel = rel
		}
		if err := s.q.UpdateMediaFileLocation(ctx, model.UpdateMediaFileLocationParams{
			LibraryID: targetLibID, ParentCid: sql.NullString{}, RelativePath: newRel, FileName: f.FileName, ID: f.ID,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "library_id": targetLibID, "relative_path": newRel})
	default:
		writeError(w, http.StatusBadGateway, "unsupported library source")
	}
}

// handle115Browse lists directories under a 115 cid (move / mkdir picker).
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
	entries, _, err := cli.ListDir(r.Context(), cid, 0, 200)
	if err != nil {
		writeFileOpError(w, err)
		return
	}
	dirs := []map[string]any{}
	for _, e := range entries {
		if e.IsDir {
			dirs = append(dirs, map[string]any{"id": e.ID, "name": e.Name})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"cid": cid, "dirs": dirs})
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
