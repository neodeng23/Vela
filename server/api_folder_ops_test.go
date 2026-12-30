package main

import (
	"database/sql"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/neodeng23/Vela/core/c115"
)

func TestDeleteLocalFolderRemovesTreeAndPrunesWork(t *testing.T) {
	s, db := newTestServer(t)
	root := t.TempDir()
	now := "2026-12-30T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('L','movie','local',?,?)`, root, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	// A work with two files inside the folder, plus one unrelated work outside.
	w1, _ := db.Exec(`INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie', 'Inside', ?, ?)`, now, now)
	w1ID, _ := w1.LastInsertId()
	w2, _ := db.Exec(`INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie', 'Outside', ?, ?)`, now, now)
	w2ID, _ := w2.LastInsertId()
	if err := os.MkdirAll(filepath.Join(root, "show", "S1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "show", "S1", "ep1.mkv"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "show", "S1", "ep2.mkv"), []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "other", "keep.mkv"), []byte("3"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		workID int64
		rel    string
	}{
		{w1ID, "show/S1/ep1.mkv"},
		{w1ID, "show/S1/ep2.mkv"},
		{w2ID, "other/keep.mkv"},
	} {
		if _, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at)
			VALUES (?, ?, 'video', ?, ?, ?, 'matched', 1, ?)`, libID, row.workID, 10, row.rel, filepath.Base(row.rel), now); err != nil {
			t.Fatal(err)
		}
	}
	h := s.routes()
	base := "/api/libraries/" + strconv.FormatInt(libID, 10) + "/folders/delete"

	if rec := doRequest(h, http.MethodPost, base, `{"path":""}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("delete root path = %d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(h, http.MethodPost, base, `{"path":"../show"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("delete outside path = %d %s", rec.Code, rec.Body.String())
	}
	rec := doRequest(h, http.MethodPost, base, `{"path":"show"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"deleted_files":2`) || !strings.Contains(rec.Body.String(), `"deleted_works":1`) {
		t.Fatalf("delete folder = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "show")); !os.IsNotExist(err) {
		t.Fatalf("folder still exists after delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "other", "keep.mkv")); err != nil {
		t.Fatalf("file outside folder was removed: %v", err)
	}
	var valid int
	if err := db.QueryRow(`SELECT COUNT(*) FROM media_file WHERE work_id = ? AND valid = 1`, w1ID).Scan(&valid); err != nil {
		t.Fatal(err)
	}
	if valid != 0 {
		t.Fatalf("inside work still has %d valid files", valid)
	}
	var w1Count, w2Count int
	_ = db.QueryRow(`SELECT COUNT(*) FROM work WHERE id = ?`, w1ID).Scan(&w1Count)
	_ = db.QueryRow(`SELECT COUNT(*) FROM work WHERE id = ?`, w2ID).Scan(&w2Count)
	if w1Count != 0 || w2Count != 1 {
		t.Fatalf("works after prune = w1:%d w2:%d, want 0/1", w1Count, w2Count)
	}
}

func TestMoveLocalFolderRenamesAndUpdatesMediaFiles(t *testing.T) {
	s, db := newTestServer(t)
	rootA := t.TempDir()
	rootB := t.TempDir()
	now := "2026-12-30T00:00:00Z"
	aRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('A','movie','local',?,?)`, rootA, now)
	libA, _ := aRes.LastInsertId()
	bRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('B','movie','local',?,?)`, rootB, now)
	libB, _ := bRes.LastInsertId()
	wRes, _ := db.Exec(`INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie', 'X', ?, ?)`, now, now)
	workID, _ := wRes.LastInsertId()
	if err := os.MkdirAll(filepath.Join(rootA, "show", "S1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootA, "show", "S1", "ep1.mkv"), []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(rootB, "dest"), 0o755); err != nil {
		t.Fatal(err)
	}
	fRes, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at)
		VALUES (?, ?, 'video', 10, 'show/S1/ep1.mkv', 'ep1.mkv', 'matched', 1, ?)`, libA, workID, now)
	if err != nil {
		t.Fatal(err)
	}
	fileID, _ := fRes.LastInsertId()
	h := s.routes()
	base := "/api/libraries/" + strconv.FormatInt(libA, 10) + "/folders/move"

	// Moving into itself or into its own subtree is rejected.
	if rec := doRequest(h, http.MethodPost, base, `{"path":"show","target_library_id":`+strconv.FormatInt(libA, 10)+`,"target_path":"show"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("move into itself = %d %s", rec.Code, rec.Body.String())
	}
	// Moving to its current location is rejected.
	if rec := doRequest(h, http.MethodPost, base, `{"path":"show","target_library_id":`+strconv.FormatInt(libA, 10)+`,"target_path":""}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("move to same place = %d %s", rec.Code, rec.Body.String())
	}
	rec := doRequest(h, http.MethodPost, base, `{"path":"show","target_library_id":`+strconv.FormatInt(libB, 10)+`,"target_path":"dest"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"moved_files":1`) || !strings.Contains(rec.Body.String(), `"relative_path":"dest/show"`) {
		t.Fatalf("move folder = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(rootA, "show")); !os.IsNotExist(err) {
		t.Fatalf("source folder still exists")
	}
	if _, err := os.Stat(filepath.Join(rootB, "dest", "show", "S1", "ep1.mkv")); err != nil {
		t.Fatalf("moved file missing: %v", err)
	}
	var gotLib int64
	var gotRel string
	if err := db.QueryRow(`SELECT library_id, relative_path FROM media_file WHERE id = ?`, fileID).Scan(&gotLib, &gotRel); err != nil {
		t.Fatal(err)
	}
	if gotLib != libB || gotRel != "dest/show/S1/ep1.mkv" {
		t.Fatalf("db after folder move = lib %d rel %q", gotLib, gotRel)
	}
}

func Test115FolderDeleteAndMove(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-30T00:00:00Z"
	libRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('J','jav','115','root',?)`, now)
	libID, _ := libRes.LastInsertId()
	tRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('K','jav','115','root2',?)`, now)
	targetLibID, _ := tRes.LastInsertId()
	wRes, _ := db.Exec(`INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav', 'X', ?, ?)`, now, now)
	workID, _ := wRes.LastInsertId()
	fRes, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, cid, pickcode, parent_cid, size_bytes, relative_path, file_name, match_status, valid, created_at)
		VALUES (?, ?, 'video', 'fid1', 'pc1', 'foldercid', 100, '动作/子/a.mp4', 'a.mp4', 'matched', 1, ?)`, libID, workID, now)
	if err != nil {
		t.Fatal(err)
	}
	fileID, _ := fRes.LastInsertId()
	fRes2, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, cid, pickcode, parent_cid, size_bytes, relative_path, file_name, match_status, valid, created_at)
		VALUES (?, ?, 'video', 'fid2', 'pc2', 'delcid', 100, '动作/删/b.mp4', 'b.mp4', 'matched', 1, ?)`, libID, workID, now)
	if err != nil {
		t.Fatal(err)
	}
	delFileID, _ := fRes2.LastInsertId()
	fake := &fakeFiles115{chains: map[string]struct {
		name      string
		ancestors []c115.PathNode
	}{
		"root":      {name: "J", ancestors: []c115.PathNode{{ID: "0", Name: "115Root"}}},
		"root2":     {name: "K", ancestors: []c115.PathNode{{ID: "0", Name: "115Root"}}},
		"actioncid": {name: "动作", ancestors: []c115.PathNode{{ID: "0", Name: "115Root"}, {ID: "root", Name: "J"}}},
		"foldercid": {name: "子", ancestors: []c115.PathNode{{ID: "0", Name: "115Root"}, {ID: "root", Name: "J"}, {ID: "actioncid", Name: "动作"}}},
		"delcid":    {name: "删", ancestors: []c115.PathNode{{ID: "0", Name: "115Root"}, {ID: "root", Name: "J"}, {ID: "actioncid", Name: "动作"}}},
		"targetcid": {name: "目标", ancestors: []c115.PathNode{{ID: "0", Name: "115Root"}, {ID: "root2", Name: "K"}}},
	}}
	s.fs = fake
	h := s.routes()
	moveBase := "/api/libraries/" + strconv.FormatInt(libID, 10) + "/folders/move"

	// Moving a folder into itself is rejected.
	if rec := doRequest(h, http.MethodPost, moveBase, `{"path":"动作/子","target_library_id":`+strconv.FormatInt(targetLibID, 10)+`,"target_cid":"foldercid"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("move into itself = %d %s", rec.Code, rec.Body.String())
	}
	rec := doRequest(h, http.MethodPost, moveBase, `{"path":"动作/子","target_library_id":`+strconv.FormatInt(targetLibID, 10)+`,"target_cid":"targetcid"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"relative_path":"目标/子"`) {
		t.Fatalf("115 move folder = %d %s", rec.Code, rec.Body.String())
	}
	if len(fake.movedFIDs) != 1 || fake.movedFIDs[0] != "foldercid" || fake.movedTo != "targetcid" {
		t.Fatalf("115 move call = %v -> %q", fake.movedFIDs, fake.movedTo)
	}
	var gotLib int64
	var gotRel, gotParent string
	if err := db.QueryRow(`SELECT library_id, relative_path, parent_cid FROM media_file WHERE id = ?`, fileID).Scan(&gotLib, &gotRel, &gotParent); err != nil {
		t.Fatal(err)
	}
	if gotLib != targetLibID || gotRel != "目标/子/a.mp4" || gotParent != "foldercid" {
		t.Fatalf("db after 115 move = lib %d rel %q parent %q", gotLib, gotRel, gotParent)
	}

	// Deleting a folder uses the direct child file's parent_cid and the
	// folder's own category chain for the parent directory cid.
	rec = doRequest(h, http.MethodPost, "/api/libraries/"+strconv.FormatInt(libID, 10)+"/folders/delete", `{"path":"动作/删"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"deleted_files":1`) {
		t.Fatalf("115 delete folder = %d %s", rec.Code, rec.Body.String())
	}
	if len(fake.deletedFIDs) != 1 || fake.deletedFIDs[0] != "delcid" || fake.deleteP != "actioncid" {
		t.Fatalf("115 delete call = %v parent %q", fake.deletedFIDs, fake.deleteP)
	}
	var valid int
	// The deleted file's row may be gone entirely when its work is pruned.
	if err := db.QueryRow(`SELECT COALESCE(MAX(valid), 0) FROM media_file WHERE id = ?`, delFileID).Scan(&valid); err != nil {
		t.Fatal(err)
	}
	if valid != 0 {
		t.Fatalf("115 folder delete left valid=%d", valid)
	}
	if err := db.QueryRow(`SELECT valid FROM media_file WHERE id = ?`, fileID).Scan(&valid); err != nil {
		t.Fatal(err)
	}
	if valid != 1 {
		t.Fatalf("moved file should stay valid, got valid=%d", valid)
	}
}

func TestMoveMediaFileRematchesAcrossLibraryKinds(t *testing.T) {
	s, db := newTestServer(t)
	rootA := t.TempDir()
	rootB := t.TempDir()
	now := "2026-12-30T00:00:00Z"
	aRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('A','jav','local',?,?)`, rootA, now)
	libA, _ := aRes.LastInsertId()
	bRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('B','movie','local',?,?)`, rootB, now)
	libB, _ := bRes.LastInsertId()
	wRes, _ := db.Exec(`INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav', 'Old', 'ABC-123', ?, ?)`, now, now)
	oldWork, _ := wRes.LastInsertId()
	if err := os.WriteFile(filepath.Join(rootA, "ABC-123.mp4"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	fRes, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, parsed_number, match_status, valid, created_at)
		VALUES (?, ?, 'video', 1, 'ABC-123.mp4', 'ABC-123.mp4', 'ABC-123', 'matched', 1, ?)`, libA, oldWork, now)
	if err != nil {
		t.Fatal(err)
	}
	fileID, _ := fRes.LastInsertId()
	h := s.routes()
	rec := doRequest(h, http.MethodPost, "/api/files/"+strconv.FormatInt(fileID, 10)+"/move",
		`{"target_library_id":`+strconv.FormatInt(libB, 10)+`}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("move = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(rootB, "ABC-123.mp4")); err != nil {
		t.Fatalf("file not moved: %v", err)
	}
	var gotLib, gotWork int64
	var parsed sql.NullString
	if err := db.QueryRow(`SELECT library_id, COALESCE(work_id, 0), parsed_number FROM media_file WHERE id = ?`, fileID).Scan(&gotLib, &gotWork, &parsed); err != nil {
		t.Fatal(err)
	}
	if gotLib != libB || gotWork == oldWork || parsed.Valid {
		t.Fatalf("after move row = lib %d work %d (old %d) parsed %v", gotLib, gotWork, oldWork, parsed)
	}
	var newKind string
	_ = db.QueryRow(`SELECT kind FROM work WHERE id = ?`, gotWork).Scan(&newKind)
	if newKind != "movie" {
		t.Fatalf("new work kind = %q, want movie", newKind)
	}
	var oldCount int
	_ = db.QueryRow(`SELECT COUNT(*) FROM work WHERE id = ?`, oldWork).Scan(&oldCount)
	if oldCount != 0 {
		t.Fatalf("old jav work was not pruned")
	}
}

func TestMoveLocalFolderRematchesIntoMovieLibrary(t *testing.T) {
	s, db := newTestServer(t)
	rootA := t.TempDir()
	rootB := t.TempDir()
	now := "2026-12-30T00:00:00Z"
	aRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('A','jav','local',?,?)`, rootA, now)
	libA, _ := aRes.LastInsertId()
	bRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('B','movie','local',?,?)`, rootB, now)
	libB, _ := bRes.LastInsertId()
	wRes, _ := db.Exec(`INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav', 'Old', 'ABC-123', ?, ?)`, now, now)
	oldWork, _ := wRes.LastInsertId()
	if err := os.MkdirAll(filepath.Join(rootA, "show"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(rootB, "dest"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootA, "show", "ABC-123.mp4"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	fRes, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, parsed_number, match_status, valid, created_at)
		VALUES (?, ?, 'video', 1, 'show/ABC-123.mp4', 'ABC-123.mp4', 'ABC-123', 'matched', 1, ?)`, libA, oldWork, now)
	if err != nil {
		t.Fatal(err)
	}
	fileID, _ := fRes.LastInsertId()
	h := s.routes()
	rec := doRequest(h, http.MethodPost, "/api/libraries/"+strconv.FormatInt(libA, 10)+"/folders/move",
		`{"path":"show","target_library_id":`+strconv.FormatInt(libB, 10)+`,"target_path":"dest"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("move folder = %d %s", rec.Code, rec.Body.String())
	}
	var gotLib, gotWork int64
	var gotRel string
	var parsed sql.NullString
	if err := db.QueryRow(`SELECT library_id, COALESCE(work_id, 0), relative_path, parsed_number FROM media_file WHERE id = ?`, fileID).Scan(&gotLib, &gotWork, &gotRel, &parsed); err != nil {
		t.Fatal(err)
	}
	if gotLib != libB || gotRel != "dest/show/ABC-123.mp4" || gotWork == oldWork || parsed.Valid {
		t.Fatalf("after folder move row = lib %d work %d (old %d) rel %q parsed %v", gotLib, gotWork, oldWork, gotRel, parsed)
	}
	var newKind string
	_ = db.QueryRow(`SELECT kind FROM work WHERE id = ?`, gotWork).Scan(&newKind)
	if newKind != "movie" {
		t.Fatalf("new work kind = %q, want movie", newKind)
	}
}
