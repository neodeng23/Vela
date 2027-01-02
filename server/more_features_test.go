package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeng23/Vela/core/model"
	"github.com/neodeng23/Vela/core/scrape"
	"github.com/neodeng23/Vela/core/transcode"
)

type serverPreviewFakeSource struct{}

func (f *serverPreviewFakeSource) Name() string          { return "javdb" }
func (f *serverPreviewFakeSource) Policy() scrape.Policy { return scrape.Policy{MaxRequests: 4} }
func (f *serverPreviewFakeSource) Search(context.Context, scrape.Query) ([]scrape.Candidate, error) {
	return []scrape.Candidate{{Source: "javdb", ID: "P1", Title: "cand"}}, nil
}
func (f *serverPreviewFakeSource) Fetch(context.Context, scrape.Candidate) (*scrape.Draft, error) {
	return &scrape.Draft{Source: "javdb", Title: "Preview Title"}, nil
}

func herrDo(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func mustInsert(t *testing.T, db *sql.DB, query string, args ...any) int64 {
	t.Helper()
	res, err := db.Exec(query, args...)
	if err != nil {
		t.Fatalf("insert failed: %v\n%s", err, query)
	}
	id, _ := res.LastInsertId()
	return id
}

func TestLibraryPatchAndScheduledScan(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	s.scrapeService().SetSource(&schedFakeSource{name: "tmdb"})
	root := t.TempDir()
	now := "2026-12-25T00:00:00Z"
	res, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('Local','movie','local',?,?)`, root, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := res.LastInsertId()
	h := s.routes()

	rec := doRequest(h, http.MethodPatch, "/api/libraries/"+strconv.FormatInt(libID, 10),
		`{"scan_settings":{"scan_interval_minutes":15}}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `scan_interval_minutes`) {
		t.Fatalf("patch library = %d %s", rec.Code, rec.Body.String())
	}
	var cfg string
	_ = db.QueryRow(`SELECT scan_settings FROM library WHERE id=?`, libID).Scan(&cfg)
	if cfg != `{"scan_interval_minutes":15}` {
		t.Fatalf("scan_settings = %s", cfg)
	}
	if rec := doRequest(h, http.MethodPatch, "/api/libraries/"+strconv.FormatInt(libID, 10), `{"scan_settings":{"scan_interval_minutes":-1}}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("negative interval = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodPatch, "/api/libraries/"+strconv.FormatInt(libID, 10), `{"scan_settings":[1,2]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("array scan_settings = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodPatch, "/api/libraries/99999", `{"visibility":"all"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("missing library = %d", rec.Code)
	}

	countJobs := func(typ string) int {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM job WHERE library_id=? AND type=?`, libID, typ).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	waitJobs := func(typ string, n int) {
		deadline := time.Now().Add(5 * time.Second)
		for {
			rows, err := db.Query(`SELECT status FROM job WHERE library_id=? AND type=? ORDER BY id`, libID, typ)
			if err != nil {
				t.Fatal(err)
			}
			var sts []string
			for rows.Next() {
				var st string
				_ = rows.Scan(&st)
				sts = append(sts, st)
			}
			rows.Close()
			if len(sts) >= n {
				done := true
				for _, st := range sts {
					if st == "running" {
						done = false
					}
				}
				if done {
					return
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %d %s jobs (have %v)", n, typ, sts)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	// Saving the interval restarted the countdown: nothing fires before the
	// interval elapses.
	saveT := time.Now()
	s.schedulerTick(t.Context(), saveT.Add(10*time.Second))
	time.Sleep(100 * time.Millisecond)
	if n := countJobs("scan"); n != 0 {
		t.Fatalf("scheduled scan fired before its interval: %d", n)
	}

	// The first scheduled run lands one interval after the save. A scan that
	// adds nothing chains no scrape.
	s.schedulerTick(t.Context(), saveT.Add(15*time.Minute))
	waitJobs("scan", 1)
	time.Sleep(100 * time.Millisecond)
	if n := countJobs("scrape"); n != 0 {
		t.Fatalf("empty scheduled scan chained a scrape: %d", n)
	}

	// The anchor moved to that run's start: not due again 10s later.
	s.schedulerTick(t.Context(), saveT.Add(15*time.Minute).Add(10*time.Second))
	time.Sleep(100 * time.Millisecond)
	if n := countJobs("scan"); n != 1 {
		t.Fatalf("scan fired before the next interval: %d", n)
	}

	// A new file appears: the next scheduled scan adds it and chains the
	// library's default scrape (works without an ok scrape_record).
	if err := os.WriteFile(filepath.Join(root, "b.mp4"), []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.schedulerTick(t.Context(), saveT.Add(30*time.Minute))
	waitJobs("scan", 2)
	waitJobs("scrape", 1)

	// Disabling the schedule clears the anchor.
	if rec := doRequest(h, http.MethodPatch, "/api/libraries/"+strconv.FormatInt(libID, 10), `{"scan_settings":{"scan_interval_minutes":0}}`); rec.Code != http.StatusOK {
		t.Fatalf("disable interval = %d", rec.Code)
	}
	if _, ok := s.scanAutoAnchor(t.Context(), libID); ok {
		t.Fatalf("anchor still present after disabling the schedule")
	}
}

// schedFakeSource keeps the chained scrape offline in tests: no candidates.
type schedFakeSource struct{ name string }

func (f *schedFakeSource) Name() string          { return f.name }
func (f *schedFakeSource) Policy() scrape.Policy { return scrape.Policy{MaxRequests: 4} }
func (f *schedFakeSource) Search(context.Context, scrape.Query) ([]scrape.Candidate, error) {
	return nil, nil
}
func (f *schedFakeSource) Fetch(context.Context, scrape.Candidate) (*scrape.Draft, error) {
	return nil, scrape.ErrNotFound
}

func TestPlayTracksRemembered(t *testing.T) {
	s, db := newTestServer(t)
	now := model.Now()
	workID := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','Film',?,?)`, now, now)
	h := s.routes()
	rec := doRequest(h, http.MethodPut, "/api/progress/"+strconv.FormatInt(workID, 10)+"/tracks", `{"audio_stream_index":1,"subtitle_stream_index":2}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("put tracks = %d %s", rec.Code, rec.Body.String())
	}
	// plain progress save must not clear remembered tracks
	if rec := doRequest(h, http.MethodPut, "/api/progress/"+strconv.FormatInt(workID, 10), `{"position_sec":42,"duration_sec":100}`); rec.Code != http.StatusOK {
		t.Fatalf("put progress = %d", rec.Code)
	}
	rec = doRequest(h, http.MethodGet, "/api/works/"+strconv.FormatInt(workID, 10), "")
	if !strings.Contains(rec.Body.String(), `"audio_stream_index":1`) || !strings.Contains(rec.Body.String(), `"subtitle_stream_index":2`) {
		t.Fatalf("detail progress = %.500s", rec.Body.String())
	}
	if rec := doRequest(h, http.MethodPut, "/api/progress/"+strconv.FormatInt(workID, 10)+"/tracks", `{"audio_stream_index":64}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad track index = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodPut, "/api/progress/99999/tracks", `{}`); rec.Code != http.StatusNotFound {
		t.Fatalf("missing work tracks = %d", rec.Code)
	}
}

func TestBatchWorksLocalMoveAndDelete(t *testing.T) {
	s, db := newTestServer(t)
	rootA, rootB := t.TempDir(), t.TempDir()
	now := model.Now()
	libA := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('A','movie','local',?,?)`, rootA, now)
	libB := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('B','movie','local',?,?)`, rootB, now)
	workID := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','M',?,?)`, now, now)
	if err := os.WriteFile(filepath.Join(rootA, "m.mp4"), []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	fileID := mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at)
	                      VALUES (?, ?, 'video', 4, 'm.mp4', 'm.mp4', 'matched', 1, ?)`, libA, workID, now)
	h := s.routes()
	rec := doRequest(h, http.MethodPost, "/api/works/batch", `{"action":"move","work_ids":[`+strconv.FormatInt(workID, 10)+`],"target_library_id":`+strconv.FormatInt(libB, 10)+`}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) || !strings.Contains(rec.Body.String(), `"failed":0`) {
		t.Fatalf("batch move = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(rootB, "m.mp4")); err != nil {
		t.Fatalf("moved file missing: %v", err)
	}
	var libNow, workNow int64
	_ = db.QueryRow(`SELECT library_id, COALESCE(work_id, 0) FROM media_file WHERE id=?`, fileID).Scan(&libNow, &workNow)
	if libNow != libB {
		t.Fatalf("library_id = %d, want %d", libNow, libB)
	}
	if workNow <= 0 || workNow == workID {
		t.Fatalf("move did not re-match into a new work: %d (old %d)", workNow, workID)
	}
	rec = doRequest(h, http.MethodPost, "/api/works/batch", `{"action":"delete","work_ids":[`+strconv.FormatInt(workNow, 10)+`]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"failed":0`) {
		t.Fatalf("batch delete = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(rootB, "m.mp4")); !os.IsNotExist(err) {
		t.Fatal("deleted file still exists")
	}
	var valid int
	_ = db.QueryRow(`SELECT COALESCE(MAX(valid), 0) FROM media_file WHERE id=?`, fileID).Scan(&valid)
	if valid != 0 {
		t.Fatalf("valid = %d", valid)
	}
	if rec := doRequest(h, http.MethodPost, "/api/works/batch", `{"action":"explode","work_ids":[1]}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad action = %d", rec.Code)
	}
}

func TestBatchWorksSeriesExpandsEpisodes(t *testing.T) {
	s, db := newTestServer(t)
	rootA, rootB := t.TempDir(), t.TempDir()
	now := model.Now()
	libA := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('A','series','local',?,?)`, rootA, now)
	libB := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('B','series','local',?,?)`, rootB, now)
	seriesID := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('series','Show',?,?)`, now, now)
	seasonID := mustInsert(t, db, `INSERT INTO season (series_id, season_number) VALUES (?, 1)`, seriesID)
	ep1 := mustInsert(t, db, `INSERT INTO work (kind, title, series_id, season_id, episode_number, created_at, updated_at) VALUES ('episode','E1',?,?,1,?,?)`, seriesID, seasonID, now, now)
	ep2 := mustInsert(t, db, `INSERT INTO work (kind, title, series_id, season_id, episode_number, created_at, updated_at) VALUES ('episode','E2',?,?,2,?,?)`, seriesID, seasonID, now, now)
	if err := os.MkdirAll(filepath.Join(rootA, "Show", "S01"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(rootB, "Show"), 0o755); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"S01E01.mp4", "S01E02.mp4"} {
		if err := os.WriteFile(filepath.Join(rootA, "Show", "S01", name), []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
		epID := ep1
		if i == 1 {
			epID = ep2
		}
		mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, created_at)
		                    VALUES (?, ?, 'video', 4, ?, ?, 'matched', 1, ?)`, libA, epID, "Show/S01/"+name, name, now)
	}
	h := s.routes()
	rec := doRequest(h, http.MethodPost, "/api/works/batch", `{"action":"move","work_ids":[`+strconv.FormatInt(seriesID, 10)+`],"target_library_id":`+strconv.FormatInt(libB, 10)+`,"target_path":"Show"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) || !strings.Contains(rec.Body.String(), `"total":2`) {
		t.Fatalf("series batch move = %d %s", rec.Code, rec.Body.String())
	}
	for _, name := range []string{"S01E01.mp4", "S01E02.mp4"} {
		if _, err := os.Stat(filepath.Join(rootB, "Show", name)); err != nil {
			t.Fatalf("moved episode file %s missing: %v", name, err)
		}
	}
	var inLibB int
	_ = db.QueryRow(`SELECT COUNT(*) FROM media_file WHERE library_id=? AND valid=1`, libB).Scan(&inLibB)
	if inLibB != 2 {
		t.Fatalf("files in libB = %d, want 2", inLibB)
	}
	// Moving re-parses the files under the target library: both episodes now
	// belong to the Show series created/matched in libB, so delete that series.
	var newSeries int64
	if err := db.QueryRow(`SELECT ew.series_id FROM media_file mf JOIN work ew ON ew.id = mf.work_id WHERE mf.library_id=? AND mf.valid=1 LIMIT 1`, libB).Scan(&newSeries); err != nil {
		t.Fatalf("re-matched series lookup: %v", err)
	}
	if newSeries <= 0 {
		t.Fatalf("re-matched files have no series")
	}
	rec = doRequest(h, http.MethodPost, "/api/works/batch", `{"action":"delete","work_ids":[`+strconv.FormatInt(newSeries, 10)+`]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) || !strings.Contains(rec.Body.String(), `"total":2`) {
		t.Fatalf("series batch delete = %d %s", rec.Code, rec.Body.String())
	}
	for _, name := range []string{"S01E01.mp4", "S01E02.mp4"} {
		if _, err := os.Stat(filepath.Join(rootB, "Show", name)); !os.IsNotExist(err) {
			t.Fatalf("deleted episode file %s still exists", name)
		}
	}
	var valid int
	_ = db.QueryRow(`SELECT COUNT(*) FROM media_file WHERE valid=1`).Scan(&valid)
	if valid != 0 {
		t.Fatalf("valid files left = %d", valid)
	}
	// A series with no valid episode files still reports the missing-files error.
	emptyID := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('series','Empty',?,?)`, now, now)
	rec = doRequest(h, http.MethodPost, "/api/works/batch", `{"action":"delete","work_ids":[`+strconv.FormatInt(emptyID, 10)+`]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `no valid media files`) {
		t.Fatalf("empty series batch = %d %s", rec.Code, rec.Body.String())
	}
}

func TestThumbsLayoutAndCache(t *testing.T) {
	l := computeThumbsLayout(60)
	if l.IntervalSec != 30 || l.Count != 2 || l.Cols != 2 || l.Rows != 1 || l.Width != 256 || l.Height != 72 {
		t.Fatalf("layout 60s = %+v", l)
	}
	l = computeThumbsLayout(7200)
	if l.IntervalSec != 30 || l.Count != 240 || l.Cols != 12 || l.Rows != 20 || l.Width != 1536 || l.Height != 1440 {
		t.Fatalf("layout 7200s = %+v", l)
	}
	if l0 := computeThumbsLayout(0); l0.Count != 1 || l0.Cols != 1 || l0.IntervalSec != 1 {
		t.Fatalf("layout 0s = %+v", l0)
	}
	if l15 := computeThumbsLayout(15); l15.IntervalSec != 1 || l15.Count != 15 {
		t.Fatalf("layout 15s = %+v", l15)
	}
	// Long films stretch the interval so the whole runtime is covered within
	// the 360-tile cap.
	if long := computeThumbsLayout(24000); long.Count > 360 || long.IntervalSec < 30 || int64(long.IntervalSec*long.Count) < 24000-int64(long.IntervalSec) {
		t.Fatalf("layout 24000s = %+v", long)
	}

	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	root := t.TempDir()
	now := model.Now()
	libID := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('L','movie','local',?,?)`, root, now)
	workID := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','M',?,?)`, now, now)
	fileID := mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, duration_sec, created_at)
                      VALUES (?, ?, 'video', 123, 'a.mp4', 'a.mp4', 'matched', 1, 60, ?)`, libID, workID, now)
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fileID, 10)+"/thumbs", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"count":2`) || !strings.Contains(rec.Body.String(), `"ready":false`) {
		t.Fatalf("thumbs meta = %d %s", rec.Code, rec.Body.String())
	}
	// Reading the meta must never start generation.
	var jobCount int
	if err := db.QueryRow(`SELECT COUNT(*) FROM job WHERE type = 'thumbs'`).Scan(&jobCount); err != nil || jobCount != 0 {
		t.Fatalf("thumbs GET started a job: count=%d err=%v", jobCount, err)
	}
	if rec := doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fileID, 10)+"/thumbs.jpg", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("thumbs before ready = %d", rec.Code)
	}
	f, _ := s.q.GetMediaFile(t.Context(), fileID)
	cachePath := s.thumbsPath(f, computeThumbsLayout(60))
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cachePath, []byte("FAKEJPEG"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec = doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fileID, 10)+"/thumbs.jpg", "")
	if rec.Code != http.StatusOK || rec.Body.String() != "FAKEJPEG" || rec.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatalf("thumbs jpg = %d %q", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fileID, 10)+"/thumbs", "")
	if !strings.Contains(rec.Body.String(), `"ready":true`) {
		t.Fatalf("thumbs meta ready = %s", rec.Body.String())
	}
}

func TestThumbsGenerateJob(t *testing.T) {
	s, db := newTestServer(t)
	now := model.Now()
	s.dataDir = t.TempDir()
	s.trans = &transcode.Manager{FFmpegPath: fakeFFmpeg(t, testNoiseJPEG(t))}

	root := t.TempDir()
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('L','movie','local',?,?)`, root, now)
	w := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','M',?,?)`, now, now)
	// 2h duration => 240 tiles => 20 chunks; exercises chunking + compose.
	f := mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, duration_sec, created_at)
	                      VALUES (?, ?, 'video', 'a.mp4', 'a.mp4', 100, 1, 7200, ?)`, lib, w, now)

	h := s.routes()
	rec := doRequest(h, http.MethodPost, "/api/files/"+strconv.FormatInt(f, 10)+"/thumbs", "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST thumbs = %d %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		JobID int64 `json:"job_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.JobID == 0 {
		t.Fatalf("POST thumbs resp = %s err=%v", rec.Body.String(), err)
	}
	deadline := time.Now().Add(10000 * time.Millisecond)
	status := ""
	for time.Now().Before(deadline) {
		job, err := s.q.GetJob(context.Background(), resp.JobID)
		if err != nil {
			t.Fatal(err)
		}
		status = job.Status
		if status == "done" || status == "failed" || status == "canceled" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if status != "done" {
		job, _ := s.q.GetJob(context.Background(), resp.JobID)
		t.Fatalf("thumbs job status = %s err=%v detail=%v", status, job.Error.String, job.Detail.String)
	}
	rec = doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(f, 10)+"/thumbs", "")
	if !strings.Contains(rec.Body.String(), `"ready":true`) {
		t.Fatalf("thumbs after job = %s", rec.Body.String())
	}
	// 115 libraries stay unsupported.
	lib115 := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('J','jav','115','root',?)`, now)
	f115 := mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, duration_sec, created_at)
	                       VALUES (?, ?, 'video', 'b.mp4', 'b.mp4', 100, 1, 60, ?)`, lib115, w, now)
	rec = doRequest(h, http.MethodPost, "/api/files/"+strconv.FormatInt(f115, 10)+"/thumbs", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("115 thumbs POST = %d %s", rec.Code, rec.Body.String())
	}
}

func TestPlaybackActivityWindow(t *testing.T) {
	s, _ := newTestServer(t)
	if s.playbackActive() {
		t.Fatal("fresh server should not be playback-active")
	}
	s.notePlaybackActivity()
	if !s.playbackActive() {
		t.Fatal("just-noted playback should be active")
	}
	s.playbackMu.Lock()
	s.playbackAt = time.Now().Add(-time.Minute)
	s.playbackMu.Unlock()
	if s.playbackActive() {
		t.Fatal("stale playback should be idle")
	}
}

func TestImageMidAndCleanup(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	if err := os.MkdirAll(filepath.Join(s.dataDir, "images"), 0o755); err != nil {
		t.Fatal(err)
	}
	now := model.Now()
	workID := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','M',?,?)`, now, now)
	img := image.NewRGBA(image.Rect(0, 0, 640, 480))
	for y := 0; y < 480; y++ {
		for x := 0; x < 640; x++ {
			img.Set(x, y, color.RGBA{R: 10, G: 100, B: 200, A: 255})
		}
	}
	f, _ := os.Create(filepath.Join(s.dataDir, "images", "p.jpg"))
	_ = jpeg.Encode(f, img, &jpeg.Options{Quality: 85})
	f.Close()
	imgID := mustInsert(t, db, `INSERT INTO image (kind, work_id, path, created_at) VALUES ('poster', ?, 'images/p.jpg', ?)`, workID, now)
	// An orphan row whose work does not exist + a stray file on disk.
	orphanID := mustInsert(t, db, `INSERT INTO image (kind, path, created_at) VALUES ('poster', 'images/orphan.jpg', ?)`, now)
	_ = os.WriteFile(filepath.Join(s.dataDir, "images", "orphan.jpg"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(s.dataDir, "images", "stray.jpg"), []byte("y"), 0o644)
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/image/"+strconv.FormatInt(imgID, 10)+"?w=800", "")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/jpeg" || rec.Body.Len() == 0 {
		t.Fatalf("mid image = %d %s len=%d", rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
	}
	var midPath sql.NullString
	_ = db.QueryRow(`SELECT mid_path FROM image WHERE id=?`, imgID).Scan(&midPath)
	if !midPath.Valid || midPath.String != "images/mid/"+strconv.FormatInt(imgID, 10)+".jpg" {
		t.Fatalf("mid_path = %+v", midPath)
	}
	rec = doRequest(h, http.MethodPost, "/api/images/cleanup", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"removed_rows":1`) || !strings.Contains(rec.Body.String(), `"kept":1`) {
		t.Fatalf("cleanup = %d %s", rec.Code, rec.Body.String())
	}
	var orphanCount int
	_ = db.QueryRow(`SELECT COUNT(*) FROM image WHERE id=?`, orphanID).Scan(&orphanCount)
	if orphanCount != 0 {
		t.Fatal("orphan image row not removed")
	}
	for _, name := range []string{"orphan.jpg", "stray.jpg"} {
		if _, err := os.Stat(filepath.Join(s.dataDir, "images", name)); !os.IsNotExist(err) {
			t.Fatalf("orphan file %s not removed", name)
		}
	}
	if _, err := os.Stat(filepath.Join(s.dataDir, "images", "p.jpg")); err != nil {
		t.Fatalf("referenced image removed: %v", err)
	}
}

func TestPersonCandidatesGfriendsMergeAnd115Subtitles(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	now := model.Now()
	p1 := mustInsert(t, db, `INSERT INTO person (name, normalized_name, kind, birthday, updated_at, created_at) VALUES ('小泽玛利亚','p1','jav_performer','1984-01-01',?,?)`, now, now)
	p2 := mustInsert(t, db, `INSERT INTO person (name, normalized_name, kind, birthday, updated_at, created_at) VALUES ('小泽玛利亞','p2','jav_performer','1984-01-01',?,?)`, now, now)
	workID := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','M',?,?)`, now, now)
	if _, err := db.Exec(`INSERT INTO work_person (work_id, person_id, role) VALUES (?, ?, 'actress')`, workID, p2); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO person_alias (person_id, alias, normalized_alias, source) VALUES (?, '小泽玛利亚', 'alias-shared', 'gfriends')`, p2); err != nil {
		t.Fatal(err)
	}
	gfPath := filepath.Join(s.dataDir, "gf.json")
	if err := os.WriteFile(gfPath, []byte(`{"Content":{"0-Hand-Storage":{"小泽玛利亚.jpg":"AI-Fix-小泽玛利亚.jpg?t=1"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.q.SetSetting(t.Context(), model.SetSettingParams{Key: "gfriends.index_path", Value: gfPath, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/persons/"+strconv.FormatInt(p1, 10)+"/merge-candidates", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"gfriends_alias"`) || !strings.Contains(rec.Body.String(), `"similar_name"`) || !strings.Contains(rec.Body.String(), `"same_birthday"`) {
		t.Fatalf("merge candidates = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/persons/"+strconv.FormatInt(p1, 10)+"/gfriends", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"display":"小泽玛利亚.jpg"`) {
		t.Fatalf("gfriends search = %d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(h, http.MethodPost, "/api/persons/"+strconv.FormatInt(p1, 10)+"/avatar", `{"category":"nope","file":"x.jpg"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad avatar import = %d %s", rec.Code, rec.Body.String())
	}
	// Successful avatar install against a local test server serving a valid image.
	if _, ferr := exec.LookPath("ffmpeg"); ferr == nil {
		src := image.NewRGBA(image.Rect(0, 0, 120, 160))
		for y := 0; y < 160; y++ {
			for x := 0; x < 120; x++ {
				src.Set(x, y, color.RGBA{R: uint8(x * 2), G: uint8(y), B: 128, A: 255})
			}
		}
		var jb bytes.Buffer
		_ = jpeg.Encode(&jb, src, &jpeg.Options{Quality: 85})
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(jb.Bytes())
		}))
		defer ts.Close()
		oldBase := gfriendsRawBase
		gfriendsRawBase = ts.URL + "/Content/"
		rec = doRequest(h, http.MethodPost, "/api/persons/"+strconv.FormatInt(p1, 10)+"/avatar", `{"category":"0-Hand-Storage","file":"AI-Fix-小泽玛利亚.jpg","crop":{"x":0,"y":0,"w":1,"h":1}}`)
		gfriendsRawBase = oldBase
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
			t.Fatalf("avatar import = %d %s", rec.Code, rec.Body.String())
		}
		var imgID, overrideID, imgW, imgH int64
		_ = db.QueryRow(`SELECT image_id, image_override_id FROM person WHERE id=?`, p1).Scan(&imgID, &overrideID)
		if imgID == 0 || overrideID != imgID {
			t.Fatalf("person avatar refs not set after import: image=%d override=%d", imgID, overrideID)
		}
		var imgPath string
		_ = db.QueryRow(`SELECT path, width, height FROM image WHERE id=?`, imgID).Scan(&imgPath, &imgW, &imgH)
		if !strings.HasPrefix(imgPath, "images/people/") || imgW != 512 || imgH != 512 {
			t.Fatalf("imported avatar path = %q dims=%dx%d", imgPath, imgW, imgH)
		}
		if _, err := os.Stat(filepath.Join(s.dataDir, filepath.FromSlash(imgPath))); err != nil {
			t.Fatalf("avatar file missing: %v", err)
		}
	}
	rec = doRequest(h, http.MethodPost, "/api/persons/merge", `{"source_id":`+strconv.FormatInt(p2, 10)+`,"target_id":`+strconv.FormatInt(p1, 10)+`}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("merge = %d %s", rec.Code, rec.Body.String())
	}
	var mergedInto sql.NullInt64
	_ = db.QueryRow(`SELECT merged_into FROM person WHERE id=?`, p2).Scan(&mergedInto)
	if !mergedInto.Valid || mergedInto.Int64 != p1 {
		t.Fatalf("merged_into = %+v", mergedInto)
	}
	var wpPerson int64
	_ = db.QueryRow(`SELECT person_id FROM work_person WHERE work_id=?`, workID).Scan(&wpPerson)
	if wpPerson != p1 {
		t.Fatalf("work_person moved to %d, want %d", wpPerson, p1)
	}
	var aliasPerson int64
	_ = db.QueryRow(`SELECT person_id FROM person_alias WHERE normalized_alias='alias-shared'`).Scan(&aliasPerson)
	if aliasPerson != p1 {
		t.Fatalf("alias person = %d, want %d", aliasPerson, p1)
	}
	if rec := doRequest(h, http.MethodPost, "/api/persons/merge", `{"source_id":`+strconv.FormatInt(p2, 10)+`,"target_id":`+strconv.FormatInt(p1, 10)+`}`); rec.Code != http.StatusConflict {
		t.Fatalf("double merge = %d", rec.Code)
	}

	// 115 sidecar subtitle listing (no network needed).
	libID := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('J','jav','115','rootcid',?)`, now)
	w2 := mustInsert(t, db, `INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav','T','ABC-123',?,?)`, now, now)
	videoID := mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, cid, size_bytes, relative_path, file_name, match_status, valid, created_at)
	                      VALUES (?, ?, 'video', 'vcid', 1000, 'ABC-123.mp4', 'ABC-123.mp4', 'matched', 1, ?)`, libID, w2, now)
	subID := mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, cid, size_bytes, relative_path, file_name, match_status, valid, created_at)
	                    VALUES (?, ?, 'subtitle', 'scid', 100, 'ABC-123.chs.srt', 'ABC-123.chs.srt', 'matched', 1, ?)`, libID, w2, now)
	if _, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, cid, size_bytes, relative_path, file_name, match_status, valid, created_at)
	                    VALUES (?, ?, 'subtitle', 's2', 100, 'ABC-123.sup', 'ABC-123.sup', 'matched', 1, ?)`, libID, w2, now); err != nil {
		t.Fatal(err)
	}
	rec = doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(videoID, 10)+"/tracks", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("115 tracks = %d %s", rec.Code, rec.Body.String())
	}
	var tr tracksJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &tr); err != nil {
		t.Fatal(err)
	}
	foundSrt, foundSup := false, false
	for _, st := range tr.Subtitles {
		if st.Key == "s115-"+strconv.FormatInt(subID, 10) && st.Convertible && st.URL != "" {
			foundSrt = true
		}
		if st.FileName == "ABC-123.sup" && !st.Convertible {
			foundSup = true
		}
	}
	if !foundSrt || !foundSup {
		t.Fatalf("115 sidecars not listed correctly: %+v", tr.Subtitles)
	}
}

func TestScrapePreviewEndpoints(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	now := model.Now()
	workID := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav','Old',?,?)`, now, now)
	svc := s.scrapeService()
	svc.SetSource(&serverPreviewFakeSource{})
	h := s.routes()
	body := bytes.NewBufferString(`{}`)
	req, _ := http.NewRequest(http.MethodPost, "/api/works/"+strconv.FormatInt(workID, 10)+"/scrape/preview", body)
	req.Header.Set("Content-Type", "application/json")
	rec := herrDo(h, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview http = %d %s", rec.Code, rec.Body.String())
	}
	var pv struct {
		Token  string `json:"token"`
		Status string `json:"status"`
		Fields []struct {
			Key      string `json:"key"`
			Proposed any    `json:"proposed"`
		} `json:"fields"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &pv); err != nil {
		t.Fatal(err)
	}
	if pv.Status != "ok" || pv.Token == "" || len(pv.Fields) == 0 {
		t.Fatalf("preview response = %s", rec.Body.String())
	}
	rec = doRequest(h, http.MethodPost, "/api/works/"+strconv.FormatInt(workID, 10)+"/scrape/apply", `{"token":"`+pv.Token+`","fields":["title"]}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("apply http = %d %s", rec.Code, rec.Body.String())
	}
	var title string
	_ = db.QueryRow(`SELECT title FROM work WHERE id=?`, workID).Scan(&title)
	if title != "Preview Title" {
		t.Fatalf("title = %q", title)
	}
	rec = doRequest(h, http.MethodPost, "/api/works/"+strconv.FormatInt(workID, 10)+"/scrape/apply", `{"token":"`+pv.Token+`","fields":["title"]}`)
	if rec.Code != http.StatusGone {
		t.Fatalf("reused token = %d", rec.Code)
	}
}

func TestThumbsActualGeneration(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg not available")
	}
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	root := t.TempDir()
	media := filepath.Join(root, "clip.mp4")
	cmd := exec.Command(ffmpeg, "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "color=c=blue:s=320x180:d=3:r=5",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", media)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg fixture failed: %v: %s", err, out)
	}
	now := model.Now()
	libID := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('L','movie','local',?,?)`, root, now)
	workID := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','M',?,?)`, now, now)
	fileID := mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, valid, duration_sec, created_at)
	                            VALUES (?, ?, 'video', 1000, 'clip.mp4', 'clip.mp4', 'matched', 1, 3, ?)`, libID, workID, now)
	h := s.routes()
	path := "/api/files/" + strconv.FormatInt(fileID, 10) + "/thumbs"
	rec := doRequest(h, http.MethodPost, path, "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("generate request = %d %s", rec.Code, rec.Body.String())
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		rec = doRequest(h, http.MethodGet, path, "")
		if strings.Contains(rec.Body.String(), `"ready":true`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("thumbs never became ready: %s", rec.Body.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
	rec = doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fileID, 10)+"/thumbs.jpg", "")
	if rec.Code != http.StatusOK || rec.Body.Len() < 100 || !bytes.HasPrefix(rec.Body.Bytes(), []byte{0xFF, 0xD8}) {
		t.Fatalf("thumbs jpeg = %d len=%d", rec.Code, rec.Body.Len())
	}
}

func TestWindowsDataDirAndRuntimeTemp(t *testing.T) {
	exe := filepath.Join("D:", "Vela", "output", "vela-server.exe")
	want := filepath.Join(filepath.Dir(exe), "vela-data")
	if got := dataDirFor("windows", exe, "/Users/neo"); got != want {
		t.Fatalf("windows data dir = %q, want %q", got, want)
	}
	if got := dataDirFor("windows", exe, ""); got != want {
		t.Fatalf("windows data dir without home = %q, want %q", got, want)
	}
	if got := dataDirFor("darwin", "/Applications/Vela/vela", "/Users/neo"); got != filepath.Join("/Users/neo", "code", "vela-data") {
		t.Fatalf("darwin data dir = %q", got)
	}
	dir := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, "")
	}
	if err := prepareRuntimeDirs(dir); err != nil {
		t.Fatal(err)
	}
	wantTmp := filepath.Join(dir, "tmp")
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		if got := os.Getenv(key); got != wantTmp {
			t.Fatalf("%s = %q, want %q", key, got, wantTmp)
		}
	}
	if got := os.TempDir(); got != wantTmp {
		t.Fatalf("os.TempDir = %q, want %q", got, wantTmp)
	}
	if st, err := os.Stat(wantTmp); err != nil || !st.IsDir() {
		t.Fatalf("tmp dir missing: %v", err)
	}
}

func TestGfriendsIndexAutoDownloadIntoDataDir(t *testing.T) {
	s, db := newTestServer(t)
	s.dataDir = t.TempDir()
	now := model.Now()
	pid := mustInsert(t, db, `INSERT INTO person (name, normalized_name, kind, updated_at, created_at) VALUES ('小泽玛利亚','p1','jav_performer',?,?)`, now, now)
	var hits int
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write([]byte(`{"Content":{"0-Hand-Storage":{"小泽玛利亚.jpg":"AI-Fix-小泽玛利亚.jpg?t=1"}}}`))
	}))
	defer ts.Close()
	oldURL := gfriendsIndexURL
	gfriendsIndexURL = ts.URL
	defer func() { gfriendsIndexURL = oldURL }()
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/persons/"+strconv.FormatInt(pid, 10)+"/gfriends", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "AI-Fix-小泽玛利亚.jpg") {
		t.Fatalf("gfriends auto index = %d %s", rec.Code, rec.Body.String())
	}
	indexPath := filepath.Join(s.dataDir, "gfriends", "gfriends-filetree.json")
	if st, err := os.Stat(indexPath); err != nil || st.Size() == 0 {
		t.Fatalf("downloaded index missing at %s: %v", indexPath, err)
	}
	// Second request uses the local file, no second download.
	rec = doRequest(h, http.MethodGet, "/api/persons/"+strconv.FormatInt(pid, 10)+"/gfriends", "")
	if rec.Code != http.StatusOK || hits != 1 {
		t.Fatalf("cached gfriends index: code=%d hits=%d", rec.Code, hits)
	}
}
