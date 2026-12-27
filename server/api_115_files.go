package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

// Direct 115 file operations addressed by 115 fid/cid (not by Vela media_file
// id). Used by the download staging workflow: files sitting in a 115 folder
// outside every Vela library have no media_file row, so the /api/files/{id}/*
// endpoints cannot reach them. See docs/req-115-file-ops.md.

type v115Item struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	IsDir    bool   `json:"is_dir"`
	Size     int64  `json:"size"`
	Pickcode string `json:"pickcode"`
}

// handle115Files lists every entry (dirs + files) under a 115 cid.
// handle115Browse stays the directory-only picker.
func (s *server) handle115Files(w http.ResponseWriter, r *http.Request) {
	cli := s.files115()
	if cli == nil {
		writeError(w, http.StatusServiceUnavailable, "115 is not configured")
		return
	}
	cid := strings.TrimSpace(r.URL.Query().Get("cid"))
	if cid == "" {
		cid = "0"
	}
	entries, err := cli.ListAllDir(r.Context(), cid)
	if err != nil {
		writeFileOpError(w, err)
		return
	}
	items := make([]v115Item, 0, len(entries))
	for _, e := range entries {
		items = append(items, v115Item{
			ID:       e.ID,
			Name:     e.Name,
			IsDir:    e.IsDir,
			Size:     e.Size,
			Pickcode: e.Pickcode,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"cid": cid, "items": items})
}

// handle115FileRename renames one 115 file (single fid per request; the 115
// rename API itself is single-file — batching belongs to the caller).
func (s *server) handle115FileRename(w http.ResponseWriter, r *http.Request) {
	cli := s.files115()
	if cli == nil {
		writeError(w, http.StatusServiceUnavailable, "115 is not configured")
		return
	}
	var req struct {
		FID  string `json:"fid"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	req.FID = strings.TrimSpace(req.FID)
	req.Name = strings.TrimSpace(req.Name)
	if req.FID == "" {
		writeError(w, http.StatusBadRequest, "fid is required")
		return
	}
	if req.Name == "" || strings.Contains(req.Name, "/") {
		writeError(w, http.StatusBadRequest, "name is required and must not contain '/'")
		return
	}
	if err := cli.Rename(r.Context(), req.FID, req.Name); err != nil {
		writeFileOpError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "fid": req.FID, "name": req.Name})
}

// handle115FilesDelete moves 115 files to the 115 recycle bin (batch).
func (s *server) handle115FilesDelete(w http.ResponseWriter, r *http.Request) {
	cli := s.files115()
	if cli == nil {
		writeError(w, http.StatusServiceUnavailable, "115 is not configured")
		return
	}
	var req struct {
		FIDs      []string `json:"fids"`
		ParentCID string   `json:"parent_cid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if len(req.FIDs) == 0 {
		writeError(w, http.StatusBadRequest, "fids is required")
		return
	}
	req.ParentCID = strings.TrimSpace(req.ParentCID)
	if req.ParentCID == "" {
		writeError(w, http.StatusBadRequest, "parent_cid is required")
		return
	}
	if err := cli.Delete(r.Context(), req.FIDs, req.ParentCID); err != nil {
		writeFileOpError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "deleted": len(req.FIDs)})
}

// handle115FilesMove moves 115 files into target_cid (batch).
func (s *server) handle115FilesMove(w http.ResponseWriter, r *http.Request) {
	cli := s.files115()
	if cli == nil {
		writeError(w, http.StatusServiceUnavailable, "115 is not configured")
		return
	}
	var req struct {
		FIDs      []string `json:"fids"`
		TargetCID string   `json:"target_cid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json body")
		return
	}
	if len(req.FIDs) == 0 {
		writeError(w, http.StatusBadRequest, "fids is required")
		return
	}
	req.TargetCID = strings.TrimSpace(req.TargetCID)
	if req.TargetCID == "" {
		writeError(w, http.StatusBadRequest, "target_cid is required")
		return
	}
	if err := cli.Move(r.Context(), req.FIDs, req.TargetCID); err != nil {
		writeFileOpError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "moved": len(req.FIDs)})
}
