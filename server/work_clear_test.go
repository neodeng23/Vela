package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/neodeng23/Vela/core/model"
)

func TestClearWorkScrape(t *testing.T) {
	s, db := newTestServer(t)
	now := model.Now()
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('J','jav','115','root',?)`, now)
	wid := mustInsert(t, db, `INSERT INTO work (kind, jav_number, title, original_title, year, release_date, duration_sec,
		synopsis, critic_rating, maker, label, director, series_name, tmdb_id, imdb_id, external_ids, field_owners,
		is_favorite, climax_count, created_at, updated_at)
		VALUES ('jav','ABC-123','刮削标题','Orig Title',2020,'2020-01-02',5400,'syn',8.5,'maker','label','dir','series','tmdb','imdb','{}',
		'{"title":"scrape:javdb","cover":"user","actors":"scrape:javdb"}',1,3,?,?)`, now, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','ABC-123.mp4','ABC-123.mp4',0,1,?)`, lib, wid, now)
	pid := mustInsert(t, db, `INSERT INTO person (name, normalized_name, kind, updated_at, created_at) VALUES ('某演员','某演员','person',?,?)`, now, now)
	mustInsert(t, db, `INSERT INTO work_person (work_id, person_id, role) VALUES (?,?,'actress')`, wid, pid)
	tid := mustInsert(t, db, `INSERT INTO tag (name, normalized_name) VALUES ('标签A','标签a')`)
	mustInsert(t, db, `INSERT INTO work_tag (work_id, tag_id, source) VALUES (?,?,'user')`, wid, tid)
	mustInsert(t, db, `INSERT INTO scrape_record (work_id, source, status, scraped_at) VALUES (?,'javdb','ok',?)`, wid, now)
	mustInsert(t, db, `INSERT INTO image (kind, work_id, path, created_at) VALUES ('poster', ?, 'images/p.jpg', ?)`, wid, now)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/works/%d/scrape/clear", wid), nil)
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear scrape = %d %s", rec.Code, rec.Body.String())
	}
	var title, owners string
	var orig, syn, maker, tmdb sql.NullString
	var year, dur sql.NullInt64
	var rating sql.NullFloat64
	if err := db.QueryRow(`SELECT title, original_title, year, release_date, duration_sec, synopsis, critic_rating, maker, tmdb_id, field_owners FROM work WHERE id=?`, wid).
		Scan(&title, &orig, &year, new(sql.NullString), &dur, &syn, &rating, &maker, &tmdb, &owners); err != nil {
		t.Fatal(err)
	}
	if title != "ABC-123" {
		t.Errorf("title = %q, want jav_number ABC-123", title)
	}
	if orig.Valid || year.Valid || dur.Valid || syn.Valid || rating.Valid || maker.Valid || tmdb.Valid {
		t.Errorf("metadata not cleared: orig=%v year=%v dur=%v syn=%v rating=%v maker=%v tmdb=%v", orig, year, dur, syn, rating, maker, tmdb)
	}
	if owners != "{}" {
		t.Errorf("field_owners = %q, want {}", owners)
	}
	for _, q := range []string{
		`SELECT COUNT(*) FROM work_person WHERE work_id = ?`,
		`SELECT COUNT(*) FROM work_tag WHERE work_id = ?`,
		`SELECT COUNT(*) FROM scrape_record WHERE work_id = ?`,
	} {
		var n int
		if err := db.QueryRow(q, wid).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s = %d (err %v), want 0", q, n, err)
		}
	}
	var imgCount, fav, climax int
	_ = db.QueryRow(`SELECT COUNT(*) FROM image WHERE work_id = ?`, wid).Scan(&imgCount)
	_ = db.QueryRow(`SELECT is_favorite, climax_count FROM work WHERE id = ?`, wid).Scan(&fav, &climax)
	if imgCount != 1 || fav != 1 || climax != 3 {
		t.Errorf("untouched things changed: images=%d fav=%d climax=%d", imgCount, fav, climax)
	}

	// No jav_number → title falls back to the first video file's name.
	w2 := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','Scraped Movie',?,?)`, now, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','美国队长3.mkv','欧美电影/美国队长3.mkv',0,1,?)`, lib, w2, now)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/works/%d/scrape/clear", w2), nil)
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear scrape movie = %d %s", rec.Code, rec.Body.String())
	}
	_ = db.QueryRow(`SELECT title FROM work WHERE id=?`, w2).Scan(&title)
	if title != "美国队长3" {
		t.Errorf("movie title = %q, want file stem 美国队长3", title)
	}

	// Nothing to fall back to → keep the current title.
	w3 := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('series','孤剧',?,?)`, now, now)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/works/%d/scrape/clear", w3), nil)
	s.routes().ServeHTTP(rec, req)
	_ = db.QueryRow(`SELECT title FROM work WHERE id=?`, w3).Scan(&title)
	if title != "孤剧" {
		t.Errorf("series title = %q, want kept 孤剧", title)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/works/999999/scrape/clear", nil)
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("missing work = %d, want 404", rec.Code)
	}
}

func TestDeleteWorkCover(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	now := model.Now()
	wid := mustInsert(t, db, `INSERT INTO work (kind, title, field_owners, created_at, updated_at) VALUES ('movie','W','{"cover":"user","title":"scrape:tmdb"}',?,?)`, now, now)
	write := func(rel string) {
		full := filepath.Join(s.dataDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	paths := []string{
		"images/work_1/poster.jpg",
		"images/work_1/poster.thumb.jpg",
		"images/work_1/still.jpg",
		"images/work_1/backdrop.jpg",
	}
	for _, p := range paths {
		write(p)
	}
	imm := func(q string, args ...any) {
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	imm(`INSERT INTO image (kind, work_id, path, thumb_path, created_at) VALUES ('poster', ?, ?, ?, ?)`, wid, paths[0], paths[1], now)
	imm(`INSERT INTO image (kind, work_id, path, created_at) VALUES ('still', ?, ?, ?)`, wid, paths[2], now)
	imm(`INSERT INTO image (kind, work_id, path, created_at) VALUES ('backdrop', ?, ?, ?)`, wid, paths[3], now)
	// A person avatar must survive the work cover delete.
	pid := mustInsert(t, db, `INSERT INTO person (name, normalized_name, kind, updated_at, created_at) VALUES ('P','p','person',?,?)`, now, now)
	avatarPath := "images/person_1/avatar.jpg"
	write(avatarPath)
	imm(`INSERT INTO image (kind, person_id, path, created_at) VALUES ('avatar', ?, ?, ?)`, pid, avatarPath, now)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/works/%d/cover", wid), nil)
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete cover = %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		OK      bool `json:"ok"`
		Removed int  `json:"removed"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || !body.OK || body.Removed != 3 {
		t.Fatalf("body = %s (err %v)", rec.Body.String(), err)
	}
	var workImgs int
	_ = db.QueryRow(`SELECT COUNT(*) FROM image WHERE work_id = ?`, wid).Scan(&workImgs)
	if workImgs != 0 {
		t.Errorf("work images left = %d", workImgs)
	}
	for _, p := range paths {
		if _, err := os.Stat(filepath.Join(s.dataDir, filepath.FromSlash(p))); !os.IsNotExist(err) {
			t.Errorf("file not removed: %s", p)
		}
	}
	if _, err := os.Stat(filepath.Join(s.dataDir, filepath.FromSlash(avatarPath))); err != nil {
		t.Errorf("avatar file must stay: %v", err)
	}
	var avatarCount int
	_ = db.QueryRow(`SELECT COUNT(*) FROM image WHERE person_id = ?`, pid).Scan(&avatarCount)
	if avatarCount != 1 {
		t.Errorf("avatar rows = %d, want 1", avatarCount)
	}
	var owners string
	_ = db.QueryRow(`SELECT field_owners FROM work WHERE id = ?`, wid).Scan(&owners)
	var m map[string]string
	if err := json.Unmarshal([]byte(owners), &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["cover"]; ok || m["title"] != "scrape:tmdb" {
		t.Errorf("field_owners after delete = %v", m)
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodDelete, "/api/works/999999/cover", nil)
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("missing work = %d, want 404", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "work not found") {
		t.Errorf("404 body = %s", rec.Body.String())
	}
}

// A failure halfway through the clear must roll everything back: if the
// scrape_record delete failed while the fields were already cleared, the work
// would look unscraped yet keep its ok record and never be picked up by a
// library rescrape again.
func TestClearWorkScrapeRollsBackOnFailure(t *testing.T) {
	s, db := newTestServer(t)
	now := model.Now()
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('J','jav','115','root',?)`, now)
	wid := mustInsert(t, db, `INSERT INTO work (kind, jav_number, title, maker, field_owners, created_at, updated_at)
		VALUES ('jav','ABC-123','刮削标题','maker','{"title":"scrape:javdb"}',?,?)`, now, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','ABC-123.mp4','ABC-123.mp4',0,1,?)`, lib, wid, now)
	pid := mustInsert(t, db, `INSERT INTO person (name, normalized_name, kind, updated_at, created_at) VALUES ('某演员','某演员','person',?,?)`, now, now)
	mustInsert(t, db, `INSERT INTO work_person (work_id, person_id, role) VALUES (?,?,'actress')`, wid, pid)
	tid := mustInsert(t, db, `INSERT INTO tag (name, normalized_name) VALUES ('标签A','标签a')`)
	mustInsert(t, db, `INSERT INTO work_tag (work_id, tag_id, source) VALUES (?,?,'user')`, wid, tid)
	mustInsert(t, db, `INSERT INTO scrape_record (work_id, source, status, scraped_at) VALUES (?,'javdb','ok',?)`, wid, now)

	if _, err := db.Exec(`CREATE TRIGGER fail_scrape_record BEFORE DELETE ON scrape_record BEGIN SELECT RAISE(ABORT, 'boom'); END`); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/works/%d/scrape/clear", wid), nil)
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("clear scrape with failing delete = %d %s, want 500", rec.Code, rec.Body.String())
	}
	var title, maker, owners string
	if err := db.QueryRow(`SELECT title, maker, field_owners FROM work WHERE id=?`, wid).Scan(&title, &maker, &owners); err != nil {
		t.Fatal(err)
	}
	if title != "刮削标题" || maker != "maker" || owners != `{"title":"scrape:javdb"}` {
		t.Errorf("partial clear left behind: title=%q maker=%q owners=%q", title, maker, owners)
	}
	for _, q := range []string{
		`SELECT COUNT(*) FROM work_person WHERE work_id = ?`,
		`SELECT COUNT(*) FROM work_tag WHERE work_id = ?`,
		`SELECT COUNT(*) FROM scrape_record WHERE work_id = ?`,
	} {
		var n int
		if err := db.QueryRow(q, wid).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s = %d (err %v), want 1 after rollback", q, n, err)
		}
	}

	// Removing the obstacle makes the same call succeed.
	if _, err := db.Exec(`DROP TRIGGER fail_scrape_record`); err != nil {
		t.Fatal(err)
	}
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/works/%d/scrape/clear", wid), nil)
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear scrape after drop trigger = %d %s", rec.Code, rec.Body.String())
	}
	_ = db.QueryRow(`SELECT title FROM work WHERE id=?`, wid).Scan(&title)
	if title != "ABC-123" {
		t.Errorf("title = %q, want ABC-123", title)
	}
}

// Same for the cover: a failure on a later image must leave every row, file
// and field owner untouched (files are only removed after the commit).
func TestDeleteWorkCoverRollsBackOnFailure(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	now := model.Now()
	wid := mustInsert(t, db, `INSERT INTO work (kind, title, field_owners, created_at, updated_at) VALUES ('movie','W','{"cover":"user","title":"scrape:tmdb"}',?,?)`, now, now)
	write := func(rel string) {
		full := filepath.Join(s.dataDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	poster, still := "images/work_1/poster.jpg", "images/work_1/still.jpg"
	write(poster)
	write(still)
	if _, err := db.Exec(`INSERT INTO image (kind, work_id, path, created_at) VALUES ('poster', ?, ?, ?)`, wid, poster, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO image (kind, work_id, path, created_at) VALUES ('still', ?, ?, ?)`, wid, still, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER fail_still BEFORE DELETE ON image WHEN OLD.kind = 'still' BEGIN SELECT RAISE(ABORT, 'boom'); END`); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/works/%d/cover", wid), nil)
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("delete cover with failing delete = %d %s, want 500", rec.Code, rec.Body.String())
	}
	var imgCount int
	_ = db.QueryRow(`SELECT COUNT(*) FROM image WHERE work_id = ?`, wid).Scan(&imgCount)
	if imgCount != 2 {
		t.Errorf("image rows after rollback = %d, want 2", imgCount)
	}
	for _, rel := range []string{poster, still} {
		if _, err := os.Stat(filepath.Join(s.dataDir, filepath.FromSlash(rel))); err != nil {
			t.Errorf("file removed despite rollback: %s (%v)", rel, err)
		}
	}
	var owners string
	_ = db.QueryRow(`SELECT field_owners FROM work WHERE id = ?`, wid).Scan(&owners)
	if !strings.Contains(owners, `"cover"`) {
		t.Errorf("field_owners after rollback = %s, want cover kept", owners)
	}
}
