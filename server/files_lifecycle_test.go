package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// Deleting or renaming a file must keep the work record in step with it:
// a rename re-parses and re-matches on the spot (the old work is pruned when
// it is left without files), and deleting the last file deletes the work.
func TestFileDeleteAndRenameKeepWorkRecordInStep(t *testing.T) {
	s, db := newTestServer(t)
	root := t.TempDir()
	now := "2026-12-26T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('J', 'jav', 'local', ?, ?)`, root, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	workRes, err := db.Exec(`INSERT INTO work (kind, jav_number, title, created_at, updated_at) VALUES ('jav', 'ABC-123', 'ABC-123', ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	workID, _ := workRes.LastInsertId()
	if err := os.MkdirAll(filepath.Join(root, "演员甲"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "演员甲", "ABC-123.mp4"), []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	fRes, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, parsed_number, match_status, valid, created_at)
	                      VALUES (?, ?, 'video', 5, '演员甲/ABC-123.mp4', 'ABC-123.mp4', 'ABC-123', 'matched', 1, ?)`, libID, workID, now)
	if err != nil {
		t.Fatal(err)
	}
	fid, _ := fRes.LastInsertId()
	if _, err := db.Exec(`INSERT INTO image (kind, work_id, path, created_at) VALUES ('poster', ?, 'images/old.jpg', ?)`, workID, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO scrape_record (work_id, source, status, scraped_at) VALUES (?, 'javdb', 'ok', ?)`, workID, now); err != nil {
		t.Fatal(err)
	}
	h := s.routes()

	// Rename to a corrected number: re-matched immediately to a new work, and
	// the old work (now file-less) is gone together with its images/records.
	rec := doRequest(h, http.MethodPost, "/api/files/"+strconv.FormatInt(fid, 10)+"/rename", `{"name":"XYZ-456.mp4"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename = %d %s", rec.Code, rec.Body.String())
	}
	var renamed struct {
		WorkID      *int64 `json:"work_id"`
		WorkChanged bool   `json:"work_changed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &renamed); err != nil {
		t.Fatalf("rename json: %v", err)
	}
	if !renamed.WorkChanged || renamed.WorkID == nil || *renamed.WorkID == workID {
		t.Fatalf("rename response = %s", rec.Body.String())
	}
	newWorkID := *renamed.WorkID
	var javNumber string
	if err := db.QueryRow(`SELECT jav_number FROM work WHERE id = ?`, newWorkID).Scan(&javNumber); err != nil || javNumber != "XYZ-456" {
		t.Fatalf("new work jav_number = %q err=%v", javNumber, err)
	}
	var oldCount, oldImages, oldRecords int
	_ = db.QueryRow(`SELECT COUNT(*) FROM work WHERE id = ?`, workID).Scan(&oldCount)
	_ = db.QueryRow(`SELECT COUNT(*) FROM image WHERE work_id = ?`, workID).Scan(&oldImages)
	_ = db.QueryRow(`SELECT COUNT(*) FROM scrape_record WHERE work_id = ?`, workID).Scan(&oldRecords)
	if oldCount != 0 || oldImages != 0 || oldRecords != 0 {
		t.Fatalf("old work leftovers: work=%d images=%d records=%d", oldCount, oldImages, oldRecords)
	}
	var parsed string
	if err := db.QueryRow(`SELECT parsed_number FROM media_file WHERE id = ?`, fid).Scan(&parsed); err != nil || parsed != "XYZ-456" {
		t.Fatalf("parsed_number = %q err=%v", parsed, err)
	}

	// A second file joins the same work: deleting one file keeps the work,
	// deleting the last file deletes it.
	if err := os.WriteFile(filepath.Join(root, "演员甲", "XYZ-456-cd2.mp4"), []byte("video2"), 0o644); err != nil {
		t.Fatal(err)
	}
	f2Res, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, parsed_number, match_status, valid, created_at)
	                       VALUES (?, ?, 'video', 6, '演员甲/XYZ-456-cd2.mp4', 'XYZ-456-cd2.mp4', 'XYZ-456', 'matched', 1, ?)`, libID, newWorkID, now)
	if err != nil {
		t.Fatal(err)
	}
	fid2, _ := f2Res.LastInsertId()
	rec = doRequest(h, http.MethodDelete, "/api/files/"+strconv.FormatInt(fid2, 10), "")
	if rec.Code != http.StatusOK || !containsJSONBool(rec.Body.String(), "work_deleted", false) {
		t.Fatalf("delete one of two = %d %s", rec.Code, rec.Body.String())
	}
	if n := countDB(t, db, `SELECT COUNT(*) FROM work WHERE id = ?`, newWorkID); n != 1 {
		t.Fatalf("work should survive while a file is valid: %d", n)
	}
	rec = doRequest(h, http.MethodDelete, "/api/files/"+strconv.FormatInt(fid, 10), "")
	if rec.Code != http.StatusOK || !containsJSONBool(rec.Body.String(), "work_deleted", true) {
		t.Fatalf("delete last file = %d %s", rec.Code, rec.Body.String())
	}
	if n := countDB(t, db, `SELECT COUNT(*) FROM work WHERE id = ?`, newWorkID); n != 0 {
		t.Fatalf("work should be deleted with its last file: %d", n)
	}
	if n := countDB(t, db, `SELECT COUNT(*) FROM media_file WHERE work_id = ?`, newWorkID); n != 0 {
		t.Fatalf("dead media_file rows left: %d", n)
	}
}

func countDB(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func containsJSONBool(body, key string, want bool) bool {
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		return false
	}
	v, ok := m[key].(bool)
	return ok && v == want
}
