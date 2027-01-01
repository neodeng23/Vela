package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// A two-file same-film duplicate group on a local library: replace deletes
// the deleted copy and moves the kept copy to its exact path (no rescan).
func TestWorkDuplicateReplaceLocal(t *testing.T) {
	s, db := newTestServer(t)
	root := t.TempDir()
	now := "2026-12-24T00:00:00Z"
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('L','jav','local',?,?)`, root, now)
	work := mustInsert(t, db, `INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav','T','ABC-001',?,?)`, now, now)
	writeFile := func(rel, content string) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("a/old.mp4", "old")
	writeFile("b/new.mp4", "new")
	oldID := mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, sha1, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 'OLD', 3, 'a/old.mp4', 'old.mp4', 'matched', 1, ?)`, lib, work, now)
	newID := mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, sha1, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 'NEW', 3, 'b/new.mp4', 'new.mp4', 'matched', 1, ?)`, lib, work, "2026-12-30T00:00:00Z")
	h := s.routes()

	rec := doRequest(h, http.MethodPost, "/api/duplicates/works/replace",
		`{"keep_file_id":`+strconv.FormatInt(newID, 10)+`,"delete_file_id":`+strconv.FormatInt(oldID, 10)+`}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("replace = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		OK            bool   `json:"ok"`
		RelativePath  string `json:"relative_path"`
		FileName      string `json:"file_name"`
		DeletedFileID int64  `json:"deleted_file_id"`
		KeepFileID    int64  `json:"keep_file_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.OK || out.RelativePath != "a/old.mp4" || out.FileName != "old.mp4" || out.DeletedFileID != oldID || out.KeepFileID != newID {
		t.Fatalf("replace response = %+v (%s)", out, rec.Body.String())
	}
	// The kept file now sits at the deleted file's path with its content.
	got, err := os.ReadFile(filepath.Join(root, "a", "old.mp4"))
	if err != nil || string(got) != "new" {
		t.Fatalf("replaced file content = %q err=%v", got, err)
	}
	if _, err := os.Stat(filepath.Join(root, "b", "new.mp4")); !os.IsNotExist(err) {
		t.Fatalf("kept file still at old path: %v", err)
	}
	// The kept row follows; the deleted row is gone.
	var rel, name string
	var libID int64
	if err := db.QueryRow(`SELECT library_id, relative_path, file_name FROM media_file WHERE id = ?`, newID).Scan(&libID, &rel, &name); err != nil {
		t.Fatal(err)
	}
	if libID != lib || rel != "a/old.mp4" || name != "old.mp4" {
		t.Fatalf("kept row = lib %d %q %q", libID, rel, name)
	}
	var oldRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM media_file WHERE id = ?`, oldID).Scan(&oldRows); err != nil {
		t.Fatal(err)
	}
	if oldRows != 0 {
		t.Fatalf("deleted row count = %d", oldRows)
	}
	// The work survives with its remaining file; the group is gone.
	var works, valid int
	if err := db.QueryRow(`SELECT COUNT(*) FROM work WHERE id = ?`, work).Scan(&works); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM media_file WHERE work_id = ? AND valid = 1`, work).Scan(&valid); err != nil {
		t.Fatal(err)
	}
	if works != 1 || valid != 1 {
		t.Fatalf("work=%d valid=%d", works, valid)
	}
	rec = doRequest(h, http.MethodGet, "/api/duplicates/works", "")
	var listing struct {
		TotalGroups int `json:"total_groups"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listing); err != nil {
		t.Fatal(err)
	}
	if listing.TotalGroups != 0 {
		t.Fatalf("groups after replace = %d", listing.TotalGroups)
	}
}

// Replace is for two-file groups only; three-file groups are left alone.
func TestWorkDuplicateReplaceRejectsThreeFileGroup(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-24T00:00:00Z"
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('L','jav','local',?,?)`, t.TempDir(), now)
	work := mustInsert(t, db, `INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav','T','ABC-002',?,?)`, now, now)
	ids := []int64{}
	for i, rel := range []string{"a/1.mp4", "a/2.mp4", "a/3.mp4"} {
		ids = append(ids, mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, sha1, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', ?, 10, ?, ?, 'matched', 1, ?)`,
			lib, work, "S"+strconv.Itoa(i), rel, filepath.Base(rel), now))
	}
	h := s.routes()
	rec := doRequest(h, http.MethodPost, "/api/duplicates/works/replace",
		`{"keep_file_id":`+strconv.FormatInt(ids[0], 10)+`,"delete_file_id":`+strconv.FormatInt(ids[1], 10)+`}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("3-file group replace = %d %s", rec.Code, rec.Body.String())
	}
	var valid int
	if err := db.QueryRow(`SELECT COUNT(*) FROM media_file WHERE work_id = ? AND valid = 1`, work).Scan(&valid); err != nil {
		t.Fatal(err)
	}
	if valid != 3 {
		t.Fatalf("valid files changed: %d", valid)
	}
}

// 115 libraries: replace deletes the deleted file's fid and moves + renames
// the kept file into the deleted file's folder and name.
func TestWorkDuplicateReplace115(t *testing.T) {
	s, db := newTestServer(t)
	ff := &fakeFiles115{}
	s.fs = ff
	now := "2026-12-24T00:00:00Z"
	libJ := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('J','jav','115','rootJ',?)`, now)
	libNew := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('new','jav','115','rootN',?)`, now)
	work := mustInsert(t, db, `INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav','T','JUY-300',?,?)`, now, now)
	delID := mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, cid, parent_cid, sha1, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 'D1', 'pdel', 'OLD', 100, '山岸琴音/JUY-300.mp4', 'JUY-300.mp4', 'matched', 1, ?)`, libJ, work, now)
	keepID := mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, cid, parent_cid, sha1, size_bytes, relative_path, file_name, match_status, valid, created_at) VALUES (?, ?, 'video', 'K1', 'pnew', 'NEW', 100, 'JUY-300-LTX.mp4', 'JUY-300-LTX.mp4', 'matched', 1, ?)`, libNew, work, "2026-12-30T00:00:00Z")
	h := s.routes()
	rec := doRequest(h, http.MethodPost, "/api/duplicates/works/replace",
		`{"keep_file_id":`+strconv.FormatInt(keepID, 10)+`,"delete_file_id":`+strconv.FormatInt(delID, 10)+`}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("replace115 = %d %s", rec.Code, rec.Body.String())
	}
	if len(ff.deletedFIDs) != 1 || ff.deletedFIDs[0] != "D1" || ff.deleteP != "pdel" {
		t.Fatalf("delete call = %v parent=%q", ff.deletedFIDs, ff.deleteP)
	}
	if ff.movedFID != "K1" || ff.movedTo != "pdel" {
		t.Fatalf("move call = %q -> %q", ff.movedFID, ff.movedTo)
	}
	if ff.renamedFID != "K1" || ff.renamedTo != "JUY-300.mp4" {
		t.Fatalf("rename call = %q -> %q", ff.renamedFID, ff.renamedTo)
	}
	var libID int64
	var parent, rel, name string
	if err := db.QueryRow(`SELECT library_id, parent_cid, relative_path, file_name FROM media_file WHERE id = ?`, keepID).Scan(&libID, &parent, &rel, &name); err != nil {
		t.Fatal(err)
	}
	if libID != libJ || parent != "pdel" || rel != "山岸琴音/JUY-300.mp4" || name != "JUY-300.mp4" {
		t.Fatalf("kept row after 115 replace = lib %d %q %q %q", libID, parent, rel, name)
	}
	var delValid int
	if err := db.QueryRow(`SELECT valid FROM media_file WHERE id = ?`, delID).Scan(&delValid); err != nil {
		t.Fatal(err)
	}
	if delValid != 0 {
		t.Fatalf("deleted row valid = %d", delValid)
	}
}
