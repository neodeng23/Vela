package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestAddedSortFollowsNewestValidFile(t *testing.T) {
	s, db := newTestServer(t)
	root := t.TempDir()
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('J','jav','local',?,'2026-12-01T00:00:00Z')`, root)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	lib2Res, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('new','jav','local',?,'2026-12-01T00:00:00Z')`, root)
	if err != nil {
		t.Fatal(err)
	}
	lib2ID, _ := lib2Res.LastInsertId()
	mk := func(title, created string) int64 {
		res, err := db.Exec(`INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav',?,?,?,?)`, title, title+"-001", created, created)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	mkFile := func(lib, workID int64, name, created string, valid int) int64 {
		res, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at)
		                     VALUES (?, ?, 'video', 5, ?, ?, 'matched', ?, ?)`, lib, workID, name, name, valid, created)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		return id
	}
	x := mk("X", "2026-12-01T00:00:00Z")
	y := mk("Y", "2026-12-02T00:00:00Z")
	z := mk("Z", "2026-12-01T00:00:00Z")
	mkFile(libID, x, "X-001.mp4", "2026-12-01T00:00:00Z", 1)
	mkFile(libID, y, "Y-001.mp4", "2026-12-02T00:00:00Z", 1)
	mkFile(libID, z, "Z-001.mp4", "2026-12-01T00:00:00Z", 1)
	// Z gets a newer duplicate file (e.g. an LTX copy landing in another library).
	newFile := mkFile(lib2ID, z, "Z-001-LTX.mp4", "2026-12-05T00:00:00Z", 1)

	h := s.routes()
	orderIn := func(lib int64, query string) string {
		rec := doRequest(h, http.MethodGet, "/api/works?library="+strconv.FormatInt(lib, 10)+"&"+query, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("list %s = %d %s", query, rec.Code, rec.Body.String())
		}
		var out struct {
			Items []struct {
				Title string `json:"title"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		titles := make([]string, len(out.Items))
		for i, it := range out.Items {
			titles[i] = it.Title
		}
		return strings.Join(titles, "")
	}
	if got := orderIn(libID, "sort=added"); got != "ZYX" {
		t.Fatalf("sort=added with new file in another library = %s, want ZYX", got)
	}
	// The library that holds only the new file shows just Z, sorted by its time.
	if got := orderIn(lib2ID, "sort=added"); got != "Z" {
		t.Fatalf("sort=added in new library = %s, want Z", got)
	}
	// Dropping the new file (keep old version) puts Z back on the old time.
	if _, err := db.Exec(`UPDATE media_file SET valid = 0 WHERE id = ?`, newFile); err != nil {
		t.Fatal(err)
	}
	if got := orderIn(libID, "sort=added"); got != "YZX" {
		t.Fatalf("sort=added after removing new file = %s, want YZX", got)
	}
}
