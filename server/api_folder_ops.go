package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/neodeng23/Vela/core/model"
)

// folderMediaRow is one valid media_file row below a folder path.
type folderMediaRow struct {
	ID           int64
	WorkID       sql.NullInt64
	Cid          string
	ParentCid    string
	RelativePath string
	FileName     string
	FileKind     string
}

// folderMediaRows lists valid media files directly or recursively below
// folderPath. relative_path is compared slash-normalized with an exact prefix
// (LIKE would treat _/% as wildcards and is ASCII-case-insensitive).
func (s *server) folderMediaRows(ctx context.Context, libraryID int64, folderPath string) ([]folderMediaRow, error) {
	prefix := folderPath + "/"
	rows, err := s.db.QueryContext(ctx, `
SELECT id, work_id, COALESCE(cid, ''), COALESCE(parent_cid, ''),
       REPLACE(relative_path, char(92), '/'), file_name, file_kind
FROM media_file
WHERE library_id = ? AND valid = 1
  AND substr(REPLACE(relative_path, char(92), '/'), 1, length(?)) = ?
ORDER BY id`, libraryID, prefix, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []folderMediaRow
	for rows.Next() {
		var r folderMediaRow
		if err := rows.Scan(&r.ID, &r.WorkID, &r.Cid, &r.ParentCid, &r.RelativePath, &r.FileName, &r.FileKind); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// resolve115Folder finds the 115 directory cid (and its parent cid) for a
// library-relative folder path. Prefer a direct child file's parent_cid (no
// API call); otherwise walk a descendant's CategoryPath chain against the
// library root chain.
func (s *server) resolve115Folder(ctx context.Context, cli files115, lib model.Library, folderPath string, rows []folderMediaRow) (folderCID, parentCID string, err error) {
	for _, r := range rows {
		if path.Dir(r.RelativePath) == folderPath && r.ParentCid != "" {
			folderCID = r.ParentCid
			break
		}
	}
	rootCID := lib.RootCid.String
	if folderCID == "" {
		if rootCID == "" {
			return "", "", errors.New("115 媒体库缺少 root_cid")
		}
		rootName, rootAnc, cerr := cli.CategoryPath(ctx, rootCID)
		if cerr != nil || rootName == "" {
			return "", "", fmt.Errorf("无法解析 115 库根目录：%v", cerr)
		}
		rootChain := make([]string, 0, len(rootAnc)+1)
		for _, a := range rootAnc {
			rootChain = append(rootChain, a.Name)
		}
		rootChain = append(rootChain, rootName)
		expected := append(append([]string{}, rootChain...), strings.Split(folderPath, "/")...)
		for _, r := range rows {
			if r.ParentCid == "" {
				continue
			}
			pName, pAnc, perr := cli.CategoryPath(ctx, r.ParentCid)
			if perr != nil || pName == "" {
				continue
			}
			names := make([]string, 0, len(pAnc)+1)
			ids := make([]string, 0, len(pAnc)+1)
			for _, a := range pAnc {
				names = append(names, a.Name)
				ids = append(ids, a.ID)
			}
			names = append(names, pName)
			ids = append(ids, r.ParentCid)
			if len(names) < len(expected) || len(ids) < len(expected) {
				continue
			}
			match := true
			for i := range expected {
				if names[i] != expected[i] {
					match = false
					break
				}
			}
			if match {
				folderCID = ids[len(expected)-1]
				break
			}
		}
	}
	if folderCID == "" {
		return "", "", fmt.Errorf("无法解析 115 文件夹 id：%s", path.Base(folderPath))
	}
	if _, anc, cerr := cli.CategoryPath(ctx, folderCID); cerr == nil && len(anc) > 0 {
		parentCID = anc[len(anc)-1].ID
	}
	if parentCID == "" && rootCID != "" && !strings.Contains(folderPath, "/") {
		parentCID = rootCID
	}
	if parentCID == "" {
		return "", "", fmt.Errorf("无法解析 115 文件夹父目录 id：%s", path.Base(folderPath))
	}
	return folderCID, parentCID, nil
}

// invalidateFolderMediaFiles marks every row invalid and prunes works that
// lost their last valid file. Returns how many works were pruned.
func (s *server) invalidateFolderMediaFiles(ctx context.Context, rows []folderMediaRow) (int, error) {
	workIDs := map[int64]struct{}{}
	for _, row := range rows {
		if err := s.q.MarkMediaFileInvalid(ctx, row.ID); err != nil {
			return 0, err
		}
		if row.FileKind == "image" {
			s.removeImageThumbs(row.ID)
		}
		if row.WorkID.Valid {
			workIDs[row.WorkID.Int64] = struct{}{}
		}
	}
	ids := make([]int64, 0, len(workIDs))
	for id := range workIDs {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	deleted := 0
	for _, id := range ids {
		ok, err := s.q.PruneOrphanWork(ctx, id)
		if err != nil {
			slog.Warn("prune orphan work failed", "work", id, "err", err)
			continue
		}
		if ok {
			deleted++
		}
	}
	return deleted, nil
}

// handleDeleteLibraryFolder deletes one folder and everything below it:
// 115 moves the directory to the recycle bin; local removes the tree. All
// valid media_file rows below it are tombstoned and orphan works pruned.
func (s *server) handleDeleteLibraryFolder(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid library id")
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	folderPath, ok := normalizeFolderPath(req.Path)
	if !ok || folderPath == "" {
		writeError(w, http.StatusBadRequest, "invalid folder path")
		return
	}
	ctx := r.Context()
	lib, err := s.q.GetLibrary(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rows, err := s.folderMediaRows(ctx, lib.ID, folderPath)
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
		if len(rows) == 0 {
			writeError(w, http.StatusNotFound, "folder not found")
			return
		}
		folderCID, parentCID, rerr := s.resolve115Folder(ctx, cli, lib, folderPath, rows)
		if rerr != nil {
			writeError(w, http.StatusBadGateway, rerr.Error())
			return
		}
		if derr := cli.Delete(ctx, []string{folderCID}, parentCID); derr != nil {
			writeFileOpError(w, derr)
			return
		}
	case "local":
		root := lib.RootPath.String
		if root == "" {
			writeError(w, http.StatusBadGateway, "library has no root path")
			return
		}
		full := filepath.Join(root, filepath.FromSlash(folderPath))
		if !pathWithin(root, full) || full == filepath.Clean(root) {
			writeError(w, http.StatusBadRequest, "folder path is outside the library root")
			return
		}
		st, serr := os.Stat(full)
		if serr != nil {
			if os.IsNotExist(serr) {
				writeError(w, http.StatusNotFound, "folder not found")
				return
			}
			writeError(w, http.StatusInternalServerError, serr.Error())
			return
		}
		if !st.IsDir() {
			writeError(w, http.StatusBadRequest, "not a folder")
			return
		}
		if rerr := os.RemoveAll(full); rerr != nil {
			writeError(w, http.StatusInternalServerError, rerr.Error())
			return
		}
	default:
		writeError(w, http.StatusBadGateway, "unsupported library source")
		return
	}
	deletedWorks, err := s.invalidateFolderMediaFiles(ctx, rows)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "path": folderPath, "deleted_files": len(rows), "deleted_works": deletedWorks,
	})
}

// handleMoveLibraryFolder moves one folder (and its media files) to a target
// library folder with the same rules as moving a single media file.
func (s *server) handleMoveLibraryFolder(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid library id")
		return
	}
	var req struct {
		Path            string `json:"path"`
		TargetLibraryID int64  `json:"target_library_id"`
		TargetCID       string `json:"target_cid"`
		TargetPath      string `json:"target_path"`
	}
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	folderPath, ok := normalizeFolderPath(req.Path)
	if !ok || folderPath == "" {
		writeError(w, http.StatusBadRequest, "invalid folder path")
		return
	}
	targetPath, ok := normalizeFolderPath(req.TargetPath)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid target path")
		return
	}
	ctx := r.Context()
	lib, err := s.q.GetLibrary(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "library not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	targetID := req.TargetLibraryID
	if targetID <= 0 {
		targetID = lib.ID
	}
	tlib, err := s.q.GetLibrary(ctx, targetID)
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
	rows, err := s.folderMediaRows(ctx, lib.ID, folderPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	folderName := path.Base(folderPath)
	var newFolderRel string
	switch lib.Source {
	case "115":
		cli := s.files115()
		if cli == nil {
			writeError(w, http.StatusServiceUnavailable, "115 is not configured")
			return
		}
		if len(rows) == 0 {
			writeError(w, http.StatusNotFound, "folder not found")
			return
		}
		folderCID, _, rerr := s.resolve115Folder(ctx, cli, lib, folderPath, rows)
		if rerr != nil {
			writeError(w, http.StatusBadGateway, rerr.Error())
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
		newFolderRel = s.relativePathFor115Move(ctx, cli, targetCID, tlib.RootCid.String, folderName)
		if tlib.ID == lib.ID && newFolderRel == folderPath {
			writeError(w, http.StatusBadRequest, "folder is already in that location")
			return
		}
		if targetCID == folderCID {
			writeError(w, http.StatusBadRequest, "cannot move folder into itself")
			return
		}
		if tName, tAnc, terr := cli.CategoryPath(ctx, targetCID); terr == nil && tName != "" {
			for _, a := range tAnc {
				if a.ID == folderCID {
					writeError(w, http.StatusBadRequest, "cannot move folder into itself")
					return
				}
			}
		}
		if merr := cli.Move(ctx, []string{folderCID}, targetCID); merr != nil {
			writeFileOpError(w, merr)
			return
		}
		for _, row := range rows {
			suffix := strings.TrimPrefix(row.RelativePath, folderPath+"/")
			if suffix == "" || suffix == row.RelativePath {
				continue
			}
			newRel := newFolderRel + "/" + suffix
			parent := sql.NullString{String: row.ParentCid, Valid: row.ParentCid != ""}
			if uerr := s.q.UpdateMediaFileLocation(ctx, model.UpdateMediaFileLocationParams{
				LibraryID: tlib.ID, ParentCid: parent, RelativePath: newRel, FileName: row.FileName, ID: row.ID,
			}); uerr != nil {
				writeError(w, http.StatusInternalServerError, uerr.Error())
				return
			}
		}
	case "local":
		srcRoot := lib.RootPath.String
		if srcRoot == "" {
			writeError(w, http.StatusBadGateway, "library has no root path")
			return
		}
		srcFull := filepath.Join(srcRoot, filepath.FromSlash(folderPath))
		if !pathWithin(srcRoot, srcFull) || srcFull == filepath.Clean(srcRoot) {
			writeError(w, http.StatusBadRequest, "folder path is outside the library root")
			return
		}
		st, serr := os.Stat(srcFull)
		if serr != nil {
			if os.IsNotExist(serr) {
				writeError(w, http.StatusNotFound, "folder not found")
				return
			}
			writeError(w, http.StatusInternalServerError, serr.Error())
			return
		}
		if !st.IsDir() {
			writeError(w, http.StatusBadRequest, "not a folder")
			return
		}
		targetRoot := tlib.RootPath.String
		if targetRoot == "" {
			writeError(w, http.StatusBadGateway, "target library has no root path")
			return
		}
		targetDir := filepath.Join(targetRoot, filepath.FromSlash(targetPath))
		if !pathWithin(targetRoot, targetDir) {
			writeError(w, http.StatusBadRequest, "target path is outside the library root")
			return
		}
		if tst, terr := os.Stat(targetDir); terr != nil || !tst.IsDir() {
			writeError(w, http.StatusBadRequest, "target folder not found")
			return
		}
		if tlib.ID == lib.ID {
			if rel, rerr := filepath.Rel(srcFull, targetDir); rerr == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))) {
				writeError(w, http.StatusBadRequest, "cannot move folder into itself")
				return
			}
		}
		newFull := filepath.Join(targetDir, filepath.Base(srcFull))
		if filepath.Clean(newFull) == filepath.Clean(srcFull) {
			writeError(w, http.StatusBadRequest, "folder is already in that location")
			return
		}
		if _, lerr := os.Lstat(newFull); lerr == nil {
			writeError(w, http.StatusConflict, "target folder already exists")
			return
		} else if !os.IsNotExist(lerr) {
			writeError(w, http.StatusInternalServerError, lerr.Error())
			return
		}
		if merr := os.Rename(srcFull, newFull); merr != nil {
			writeError(w, http.StatusInternalServerError, merr.Error())
			return
		}
		newFolderRel = folderName
		if targetPath != "" {
			newFolderRel = targetPath + "/" + folderName
		}
		for _, row := range rows {
			suffix := strings.TrimPrefix(row.RelativePath, folderPath+"/")
			if suffix == "" || suffix == row.RelativePath {
				continue
			}
			newRel := newFolderRel + "/" + suffix
			if uerr := s.q.UpdateMediaFileLocation(ctx, model.UpdateMediaFileLocationParams{
				LibraryID: tlib.ID, ParentCid: sql.NullString{}, RelativePath: newRel, FileName: row.FileName, ID: row.ID,
			}); uerr != nil {
				writeError(w, http.StatusInternalServerError, uerr.Error())
				return
			}
		}
	default:
		writeError(w, http.StatusBadGateway, "unsupported library source")
		return
	}
	// Re-parse/re-match every moved file for the target library's kind and
	// new folder path (like rename does): series grouping / JAV-vs-movie naming
	// follows the new location instead of keeping the old parse until a rescan.
	for _, row := range rows {
		s.rematchMovedFile(ctx, tlib, row.ID)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "moved_files": len(rows), "library_id": tlib.ID, "relative_path": newFolderRel,
	})
}
