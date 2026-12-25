package scan

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"database/sql"

	"github.com/neodeng23/Vela/core/model"
)

func newQueries(t *testing.T) *model.Queries {
	t.Helper()
	db, q, err := model.Open(filepath.Join(t.TempDir(), "vela.db"))
	if err != nil {
		t.Fatalf("model.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return q
}

func copyVideo(t *testing.T, dst string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "probe", "testdata", "tiny_h264.mp4"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func writeText(t *testing.T, dst, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func makeLocalLibrary(t *testing.T, q *model.Queries, name, kind, root string) model.Library {
	t.Helper()
	ctx := context.Background()
	res, err := q.CreateLibrary(ctx, model.CreateLibraryParams{
		Name: name, Kind: kind, Source: "local", RootPath: ns(root),
		ScanSettings: "{}", Visibility: "all", CreatedAt: "2026-12-24T00:00:00Z",
	})
	if err != nil {
		t.Fatalf("CreateLibrary: %v", err)
	}
	id, _ := res.LastInsertId()
	lib, err := q.GetLibrary(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	return lib
}

func TestScanJAVLocal(t *testing.T) {
	ctx := context.Background()
	q := newQueries(t)
	root := t.TempDir()
	copyVideo(t, filepath.Join(root, "演员甲", "ABC-123.mp4"))
	writeText(t, filepath.Join(root, "演员甲", "ABC-123.chi.srt"), "1\n00:00:00,000 --> 00:00:01,000\nhi\n")
	copyVideo(t, filepath.Join(root, "演员乙", "无番号.mp4"))
	writeText(t, filepath.Join(root, "cover.jpg"), "jpg")
	writeText(t, filepath.Join(root, ".DS_Store"), "junk")
	writeText(t, filepath.Join(root, "note.txt"), "junk")

	lib := makeLocalLibrary(t, q, "测试JAV", "jav", root)
	sc := &Scanner{Q: q}
	st, err := sc.Scan(ctx, lib, nil)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if st.Seen != 3 || st.New != 3 || st.Matched != 1 || st.Unmatched != 1 {
		t.Fatalf("stat = %+v", st)
	}

	// Matched JAV file + probe + work + streams.
	rows, err := q.ListMediaFilesByLibrary(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	var abc, noNum, srt *model.ListMediaFilesByLibraryRow
	for i := range rows {
		switch rows[i].FileName {
		case "ABC-123.mp4":
			abc = &rows[i]
		case "无番号.mp4":
			noNum = &rows[i]
		case "ABC-123.chi.srt":
			srt = &rows[i]
		}
	}
	if abc == nil || noNum == nil || srt == nil {
		t.Fatalf("rows = %+v", rows)
	}
	if abc.MatchStatus != "matched" || abc.ParsedNumber.String != "ABC-123" || abc.Edition.String != "regular" {
		t.Fatalf("abc = %+v", abc)
	}
	var container, vcodec, acodec sql.NullString
	var width, height, dur sql.NullInt64
	if err := q.DB().QueryRow(`SELECT container, video_codec, audio_codec, width, height, duration_sec FROM media_file WHERE id = ?`, abc.ID).
		Scan(&container, &vcodec, &acodec, &width, &height, &dur); err != nil {
		t.Fatal(err)
	}
	if container.String != "mp4" || vcodec.String != "h264" || acodec.String != "aac" ||
		width.Int64 != 320 || height.Int64 != 240 || dur.Int64 != 2 || !abc.WorkID.Valid {
		t.Fatalf("abc probe = %+v %+v %v %v %v %v", abc, container, vcodec, acodec, width, height)
	}
	if noNum.MatchStatus != "unmatched" || noNum.ParseError.String != "no_number" || noNum.WorkID.Valid {
		t.Fatalf("noNum = %+v", noNum)
	}
	if srt.FileKind != "subtitle" || srt.MatchStatus != "matched" || srt.WorkID.Int64 != abc.WorkID.Int64 {
		t.Fatalf("srt = %+v", srt)
	}
	w, err := q.GetWorkByJAVNumber(ctx, ns("ABC-123"))
	if err != nil || w.Kind != "jav" || w.JavNumber.String != "ABC-123" {
		t.Fatalf("work = %+v, %v", w, err)
	}
	if n := countRows(t, q, "media_stream", "media_file_id = "+itoa(abc.ID)); n != 2 {
		t.Fatalf("media_stream rows = %d", n)
	}

	// Re-scan is idempotent.
	st, err = sc.Scan(ctx, lib, nil)
	if err != nil || st.New != 0 || st.Changed != 0 || st.Vanished != 0 {
		t.Fatalf("rescan stat = %+v, %v", st, err)
	}

	// New file appears, another disappears.
	copyVideo(t, filepath.Join(root, "演员甲", "DEF-456.mp4"))
	if err := os.Remove(filepath.Join(root, "演员乙", "无番号.mp4")); err != nil {
		t.Fatal(err)
	}
	st, err = sc.Scan(ctx, lib, nil)
	if err != nil || st.New != 1 || st.Vanished != 1 {
		t.Fatalf("third scan stat = %+v, %v", st, err)
	}
	rows, _ = q.ListMediaFilesByLibrary(ctx, lib.ID)
	for _, r := range rows {
		if r.FileName == "无番号.mp4" && r.Valid != 0 {
			t.Fatalf("removed file not invalidated: %+v", r)
		}
		if r.FileName == "DEF-456.mp4" && r.MatchStatus != "matched" {
			t.Fatalf("new file = %+v", r)
		}
	}
}

func TestScanMixedEpisodesAndMovie(t *testing.T) {
	ctx := context.Background()
	q := newQueries(t)
	root := t.TempDir()
	copyVideo(t, filepath.Join(root, "欧美剧集", "某剧", "Season 1", "某剧.S01E01.mp4"))
	copyVideo(t, filepath.Join(root, "欧美剧集", "某剧", "Season 1", "某剧.S01E02.mp4"))
	copyVideo(t, filepath.Join(root, "动漫", "赛博", "Cyberpunk.S01E01-E03.2022.1080p.mp4"))
	copyVideo(t, filepath.Join(root, "国内电影", "某电影.2020.mp4"))

	lib := makeLocalLibrary(t, q, "测试影视", "mixed", root)
	sc := &Scanner{Q: q}
	st, err := sc.Scan(ctx, lib, nil)
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if st.Seen != 4 || st.Matched != 4 {
		t.Fatalf("stat = %+v", st)
	}

	// Series + season + 3 episodes for 某剧; 3 episode works for Cyberpunk.
	works := countRows(t, q, "work", "kind = 'episode'")
	if works != 5 {
		t.Fatalf("episode works = %d", works)
	}
	if n := countRows(t, q, "season", "1 = 1"); n != 2 {
		t.Fatalf("season rows = %d", n)
	}
	rows, _ := q.ListMediaFilesByLibrary(ctx, lib.ID)
	byName := map[string]model.ListMediaFilesByLibraryRow{}
	for _, r := range rows {
		byName[r.FileName] = r
	}
	rangeFile := byName["Cyberpunk.S01E01-E03.2022.1080p.mp4"]
	if rangeFile.EpisodeRange.String != "[1,2,3]" {
		t.Fatalf("episode_range = %q", rangeFile.EpisodeRange.String)
	}
	if n := countRows(t, q, "file_episode", "media_file_id = "+itoa(rangeFile.ID)); n != 3 {
		t.Fatalf("file_episode rows = %d", n)
	}
	movie := byName["某电影.2020.mp4"]
	if movie.MatchStatus != "matched" || !movie.WorkID.Valid {
		t.Fatalf("movie row = %+v", movie)
	}
	var title string
	var year int64
	if err := q.DB().QueryRowContext(ctx, "SELECT title, COALESCE(year,0) FROM work WHERE id = ?", movie.WorkID.Int64).Scan(&title, &year); err != nil {
		t.Fatal(err)
	}
	if title != "某电影" || year != 2020 {
		t.Fatalf("movie work = %q %d", title, year)
	}

	// Re-scan does not duplicate works.
	st, err = sc.Scan(ctx, lib, nil)
	if err != nil || st.New != 0 {
		t.Fatalf("rescan = %+v, %v", st, err)
	}
	if n := countRows(t, q, "work", "kind = 'episode'"); n != 5 {
		t.Fatalf("episode works after rescan = %d", n)
	}
}

func TestScanAbortsWhenRootMissing(t *testing.T) {
	ctx := context.Background()
	q := newQueries(t)
	lib := makeLocalLibrary(t, q, "离线测试", "jav", filepath.Join(t.TempDir(), "does-not-exist"))
	sc := &Scanner{Q: q}
	if _, err := sc.Scan(ctx, lib, nil); err == nil {
		t.Fatal("scan of missing root should fail")
	}
	// No rows were written.
	if n := countRows(t, q, "media_file", "library_id = "+itoa(lib.ID)); n != 0 {
		t.Fatalf("media_file rows = %d", n)
	}
}

func countRows(t *testing.T, q *model.Queries, table, where string) int {
	t.Helper()
	var n int
	qry := "SELECT COUNT(*) FROM " + table
	if where != "" {
		qry += " WHERE " + where
	}
	if err := q.DB().QueryRow(qry).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

func TestScanSkipProbeRegistersWithoutProbing(t *testing.T) {
	ctx := context.Background()
	q := newQueries(t)
	root := t.TempDir()
	copyVideo(t, filepath.Join(root, "演员甲", "SKIP-001.mp4"))
	lib := makeLocalLibrary(t, q, "测试仅存在", "jav", root)

	sc := &Scanner{Q: q, SkipProbe: true}
	st, err := sc.Scan(ctx, lib, nil)
	if err != nil {
		t.Fatalf("SkipProbe scan: %v", err)
	}
	if st.New != 1 || st.Matched != 1 || st.Probed != 0 || st.ProbeFailed != 0 {
		t.Fatalf("skip probe stat = %+v", st)
	}
	rows, err := q.ListMediaFilesByLibrary(ctx, lib.ID)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %d err=%v", len(rows), err)
	}
	row := rows[0]
	if row.ProbedAt.Valid || row.FileName != "SKIP-001.mp4" || !row.WorkID.Valid {
		t.Fatalf("presence row = %+v", row)
	}
	if n := countRows(t, q, "media_stream", "media_file_id = "+itoa(row.ID)); n != 0 {
		t.Fatalf("media_stream rows after presence scan = %d", n)
	}
	// A second presence pass is a no-op for existing valid rows.
	st, err = sc.Scan(ctx, lib, nil)
	if err != nil || st.New != 0 || st.Changed != 0 || st.Vanished != 0 || st.Probed != 0 {
		t.Fatalf("second skip probe stat = %+v err=%v", st, err)
	}
	// A normal scan later fills the missing probe (no re-enumeration needed).
	sc.SkipProbe = false
	st, err = sc.Scan(ctx, lib, nil)
	if err != nil {
		t.Fatalf("normal scan after presence: %v", err)
	}
	if st.Probed != 1 {
		t.Fatalf("normal scan stat = %+v", st)
	}
	rows, _ = q.ListMediaFilesByLibrary(ctx, lib.ID)
	if len(rows) != 1 || !rows[0].ProbedAt.Valid {
		t.Fatalf("probed row = %+v", rows)
	}
	var pw, ph sql.NullInt64
	if err := q.DB().QueryRow(`SELECT width, height FROM media_file WHERE id = ?`, row.ID).Scan(&pw, &ph); err != nil {
		t.Fatal(err)
	}
	if pw.Int64 != 320 || ph.Int64 != 240 {
		t.Fatalf("probed dims = %v x %v", pw, ph)
	}
}
