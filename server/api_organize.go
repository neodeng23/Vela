package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/neodeng23/Vela/core/model"
)

// emptyFolderJSON is one directory that contains no files anywhere beneath it.
// CID/ParentCID are only set for 115 libraries (needed to delete it there).
type emptyFolderJSON struct {
	Path      string `json:"path"`
	CID       string `json:"cid,omitempty"`
	ParentCID string `json:"parent_cid,omitempty"`
	Depth     int    `json:"depth"`
}

type emptyFolderJobDetail struct {
	Phase        string            `json:"phase"`
	LibraryID    int64             `json:"library_id"`
	LibraryName  string            `json:"library_name"`
	DirsScanned  int               `json:"dirs_scanned"`
	EmptyFolders []emptyFolderJSON `json:"empty_folders"`
	Done         bool              `json:"done"`
}

// handleCheckEmptyFolders starts a background job that walks the library tree
// (local filesystem or 115 directory listing) and reports every directory
// that has no files below it. The result lands in the job detail.
func (s *server) handleCheckEmptyFolders(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid library id")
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
	if lib.Source == "115" && s.files115() == nil {
		writeError(w, http.StatusServiceUnavailable, "115 is not configured")
		return
	}
	libID := sql.NullInt64{Int64: lib.ID, Valid: true}
	running, err := s.q.HasRunningJobForLibrary(ctx, model.HasRunningJobForLibraryParams{Type: "organize", LibraryID: libID})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if running > 0 {
		writeError(w, http.StatusConflict, "该媒体库已有空文件夹检测任务在运行")
		return
	}
	now := model.Now()
	detail, _ := json.Marshal(emptyFolderJobDetail{Phase: "starting", LibraryID: lib.ID, LibraryName: lib.Name, EmptyFolders: []emptyFolderJSON{}})
	res, err := s.q.InsertJob(ctx, model.InsertJobParams{
		Type: "organize", LibraryID: libID, Status: "running", Progress: 0,
		Detail: nsStr(string(detail)), CreatedAt: now, StartedAt: nsStr(now),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	jobID, _ := res.LastInsertId()
	go s.runEmptyFolderCheck(jobID, lib)
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": jobID})
}

func (s *server) runEmptyFolderCheck(jobID int64, lib model.Library) {
	ctx, done := s.registerJobCancel(jobID)
	defer done()
	writeProgress := func(phase string, scanned int, empties []emptyFolderJSON, finished bool, prog float64) {
		if empties == nil {
			empties = []emptyFolderJSON{}
		}
		detail, _ := json.Marshal(emptyFolderJobDetail{
			Phase: phase, LibraryID: lib.ID, LibraryName: lib.Name,
			DirsScanned: scanned, EmptyFolders: empties, Done: finished,
		})
		_ = s.q.UpdateJobProgress(context.Background(), model.UpdateJobProgressParams{
			Progress: prog, Detail: nsStr(string(detail)), ID: jobID,
		})
	}
	var empties []emptyFolderJSON
	var scanned int
	var err error
	lastReport := time.Time{}
	report := func() {
		if time.Since(lastReport) < 700*time.Millisecond {
			return
		}
		lastReport = time.Now()
		writeProgress("scanning", scanned, empties, false, 0)
	}
	switch lib.Source {
	case "115":
		cli := s.files115()
		if cli == nil {
			err = errors.New("115 is not configured")
			break
		}
		rootCID := lib.RootCid.String
		if rootCID == "" {
			err = errors.New("115 媒体库缺少 root_cid")
			break
		}
		root := &orgDirNode{cid: rootCID, path: "", depth: 0}
		err = walk115Dir(ctx, cli, root, &scanned, report)
		if err == nil {
			collectEmptyFolders(root, &empties)
		}
	case "local":
		rootPath := lib.RootPath.String
		if rootPath == "" {
			err = errors.New("本地媒体库缺少 root_path")
			break
		}
		var root *orgDirNode
		root, err = walkLocalDir(rootPath, "", 0, &scanned, report)
		if err == nil {
			collectEmptyFolders(root, &empties)
		}
	default:
		err = errors.New("unsupported library source")
	}
	now := model.Now()
	bg := context.Background()
	if err != nil {
		status := "failed"
		if ctx.Err() != nil {
			status = "canceled"
		}
		writeProgress("failed", scanned, empties, true, 1)
		_ = s.q.FinishJob(bg, model.FinishJobParams{
			Status: status, Progress: 1, Detail: nsStr("{}"), Error: nsStr(err.Error()),
			FinishedAt: nsStr(now), ID: jobID,
		})
		return
	}
	if empties == nil {
		empties = []emptyFolderJSON{}
	}
	sortEmptyFolders(empties)
	writeProgress("done", scanned, empties, true, 1)
	_ = s.q.FinishJob(bg, model.FinishJobParams{
		Status: "done", Progress: 1, Detail: nsStr(mustJSON(emptyFolderJobDetail{
			Phase: "done", LibraryID: lib.ID, LibraryName: lib.Name,
			DirsScanned: scanned, EmptyFolders: empties, Done: true,
		})), FinishedAt: nsStr(now), ID: jobID,
	})
	slog.Info("empty folder check done", "library", lib.Name, "job", jobID, "dirs", scanned, "empty", len(empties))
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

type orgDirNode struct {
	cid      string
	path     string
	depth    int
	children []*orgDirNode
	hasFile  bool
	empty    bool
}

// walk115Dir lists one 115 directory (paged) and descends into subdirectories.
// The 115 client's limiter paces every request, so this runs as a job.
func walk115Dir(ctx context.Context, cli files115, dir *orgDirNode, scanned *int, report func()) error {
	offset := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		entries, total, err := cli.ListDir(ctx, dir.cid, offset, 1150)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.IsDir {
				child := &orgDirNode{cid: e.ID, path: joinRelPath(dir.path, e.Name), depth: dir.depth + 1}
				dir.children = append(dir.children, child)
				if err := walk115Dir(ctx, cli, child, scanned, report); err != nil {
					return err
				}
				continue
			}
			dir.hasFile = true
		}
		offset += len(entries)
		if len(entries) == 0 || offset >= total {
			break
		}
	}
	*scanned++
	report()
	return nil
}

func walkLocalDir(abs, rel string, depth int, scanned *int, report func()) (*orgDirNode, error) {
	n := &orgDirNode{path: rel, depth: depth}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() {
			child, cerr := walkLocalDir(filepath.Join(abs, e.Name()), joinRelPath(rel, e.Name()), depth+1, scanned, report)
			if cerr != nil {
				return nil, cerr
			}
			n.children = append(n.children, child)
			continue
		}
		n.hasFile = true
	}
	*scanned++
	report()
	return n, nil
}

// collectEmptyFolders marks a directory empty when it has no files and every
// child directory is empty; children are emitted before their parent so the
// list can be deleted deepest-first.
func collectEmptyFolders(n *orgDirNode, out *[]emptyFolderJSON) {
	empty := !n.hasFile
	for _, c := range n.children {
		collectEmptyFolders(c, out)
		if !c.empty {
			empty = false
		}
	}
	n.empty = empty
	if empty && n.depth > 0 {
		*out = append(*out, emptyFolderJSON{Path: n.path, CID: n.cid, Depth: n.depth})
	}
}

func sortEmptyFolders(items []emptyFolderJSON) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0; j-- {
			if items[j].Depth > items[j-1].Depth || (items[j].Depth == items[j-1].Depth && items[j].Path < items[j-1].Path) {
				items[j], items[j-1] = items[j-1], items[j]
				continue
			}
			break
		}
	}
}

func joinRelPath(base, name string) string {
	if base == "" {
		return name
	}
	return base + "/" + name
}

type deleteEmptyFoldersRequest struct {
	Items []struct {
		Path      string `json:"path"`
		CID       string `json:"cid"`
		ParentCID string `json:"parent_cid"`
	} `json:"items"`
}

type deleteEmptyFolderResult struct {
	Path  string `json:"path"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// handleDeleteEmptyFolders removes the selected empty folders (115: recycle
// bin via rb/delete; local: os.Remove, which refuses non-empty directories).
func (s *server) handleDeleteEmptyFolders(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid library id")
		return
	}
	var req deleteEmptyFoldersRequest
	if err := jsonDecodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(req.Items) == 0 || len(req.Items) > 500 {
		writeError(w, http.StatusBadRequest, "items must contain 1-500 folders")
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
	results := make([]deleteEmptyFolderResult, 0, len(req.Items))
	failed := 0
	for _, it := range req.Items {
		item := deleteEmptyFolderResult{Path: it.Path}
		switch lib.Source {
		case "115":
			cli := s.files115()
			if cli == nil {
				item.Error = "115 is not configured"
				break
			}
			if it.CID == "" {
				item.Error = "missing 115 folder id"
				break
			}
			if derr := cli.Delete(ctx, []string{it.CID}, it.ParentCID); derr != nil {
				item.Error = opErrorMessage(derr)
			} else {
				item.OK = true
			}
		case "local":
			root := lib.RootPath.String
			rel := strings.TrimSpace(it.Path)
			if rel == "" || rel == "." || rel == ".." || strings.Contains(rel, "..") {
				item.Error = "invalid folder path"
				break
			}
			full := filepath.Join(root, filepath.FromSlash(rel))
			if !pathWithin(root, full) || full == filepath.Clean(root) {
				item.Error = "folder path is outside the library root"
				break
			}
			if derr := os.Remove(full); derr != nil {
				if os.IsNotExist(derr) {
					item.OK = true
				} else {
					item.Error = derr.Error()
				}
			} else {
				item.OK = true
			}
		default:
			item.Error = "unsupported library source"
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
