package scan

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"database/sql"

	"github.com/neodeng23/Vela/core/c115"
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
	if st.Seen != 4 || st.New != 4 || st.Matched != 1 || st.Unmatched != 1 {
		t.Fatalf("stat = %+v", st)
	}

	// Matched JAV file + probe + work + streams.
	rows, err := q.ListMediaFilesByLibrary(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	var abc, noNum, srt, cover *model.ListMediaFilesByLibraryRow
	for i := range rows {
		switch rows[i].FileName {
		case "ABC-123.mp4":
			abc = &rows[i]
		case "无番号.mp4":
			noNum = &rows[i]
		case "ABC-123.chi.srt":
			srt = &rows[i]
		case "cover.jpg":
			cover = &rows[i]
		}
	}
	if abc == nil || noNum == nil || srt == nil || cover == nil {
		t.Fatalf("rows = %+v", rows)
	}
	if cover.FileKind != "image" || cover.MatchStatus != "ignored" || cover.WorkID.Valid {
		t.Fatalf("cover image row = %+v", cover)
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

// ---- 115 move / delete continuity ------------------------------------------

type fakeDir115 struct {
	name string
	anc  []c115.PathNode
}

type fakeC115 struct {
	files    map[string]c115.Entry
	dirs     map[string]fakeDir115
	missing  map[string]bool
	dirCalls int
}

func (f *fakeC115) WalkFiles(ctx context.Context, cid string, fn func(c115.Entry) error, onPage func(offset, total int)) error {
	ids := make([]string, 0, len(f.files))
	for id := range f.files {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if err := fn(f.files[id]); err != nil {
			return err
		}
	}
	if onPage != nil {
		onPage(len(ids), len(ids))
	}
	return nil
}

func (f *fakeC115) CategoryPath(ctx context.Context, cid string) (string, []c115.PathNode, error) {
	f.dirCalls++
	d, ok := f.dirs[cid]
	if !ok {
		return "", nil, &c115.Error{Kind: c115.KindNotFound, Msg: "dir not found"}
	}
	return d.name, d.anc, nil
}

func (f *fakeC115) DirectURLs(ctx context.Context, pickcodes []string) (map[string]c115.DirectURL, error) {
	return nil, nil
}

func (f *fakeC115) NewRangeReader(ctx context.Context, pickcode string) (*c115.RangeReader, error) {
	return nil, errors.New("fakeC115: probe is not supported")
}

func (f *fakeC115) GetFileByID(ctx context.Context, fid string) (*c115.Entry, error) {
	if f.missing[fid] {
		return nil, &c115.Error{Kind: c115.KindNotFound, Msg: "file not found"}
	}
	if e, ok := f.files[fid]; ok {
		c := e
		return &c, nil
	}
	return nil, &c115.Error{Kind: c115.KindNotFound, Msg: "file not found"}
}

func make115Library(t *testing.T, q *model.Queries, name, kind, rootCid string) model.Library {
	t.Helper()
	ctx := context.Background()
	res, err := q.CreateLibrary(ctx, model.CreateLibraryParams{
		Name: name, Kind: kind, Source: "115", RootCid: ns(rootCid),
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

func countWorks(t *testing.T, q *model.Queries) int {
	t.Helper()
	var n int
	if err := q.DB().QueryRow(`SELECT COUNT(*) FROM work`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestScan115VanishedNeedsConfirmationAndFollowsMoves(t *testing.T) {
	ctx := context.Background()
	q := newQueries(t)
	libA := make115Library(t, q, "J", "jav", "rootA")
	libB := make115Library(t, q, "new", "jav", "rootB")
	fake := &fakeC115{
		files: map[string]c115.Entry{
			"f1": {ID: "f1", ParentID: "d1", Name: "ABC-123.mp4", Pickcode: "pc1", Size: 10},
		},
		dirs: map[string]fakeDir115{
			"d1": {name: "演员甲", anc: []c115.PathNode{{ID: "rootA", Name: "J"}}},
			"d2": {name: "演员乙", anc: []c115.PathNode{{ID: "rootB", Name: "new"}}},
		},
		missing: map[string]bool{},
	}
	sc := &Scanner{Q: q, C115: fake, SkipProbe: true}
	if st, err := sc.Scan(ctx, libA, nil); err != nil || st.New != 1 || st.Matched != 1 {
		t.Fatalf("first scan = %+v err=%v", st, err)
	}

	// 1) Listing misses the file but 115 still serves it in place: keep valid.
	scMiss := &Scanner{Q: q, C115: &hideWalkC115{inner: fake}, SkipProbe: true}
	st, err := scMiss.Scan(ctx, libA, nil)
	if err != nil || st.Vanished != 0 {
		t.Fatalf("in-place miss scan = %+v err=%v", st, err)
	}
	rows, _ := q.ListMediaFilesByLibrary(ctx, libA.ID)
	if len(rows) != 1 || rows[0].Valid != 1 || !rows[0].WorkID.Valid {
		t.Fatalf("row after in-place miss = %+v", rows)
	}

	// 2) File moved to another Vela library: the row follows it (same work).
	fake.files["f1"] = c115.Entry{ID: "f1", ParentID: "d2", Name: "ABC-123.mp4", Pickcode: "pc1", Size: 10}
	st, err = scMiss.Scan(ctx, libA, nil)
	if err != nil || st.Moved != 1 || st.Vanished != 0 {
		t.Fatalf("moved scan = %+v err=%v", st, err)
	}
	rowsA, _ := q.ListMediaFilesByLibrary(ctx, libA.ID)
	rowsB, _ := q.ListMediaFilesByLibrary(ctx, libB.ID)
	if len(rowsA) != 0 || len(rowsB) != 1 {
		t.Fatalf("rows after move A=%d B=%d", len(rowsA), len(rowsB))
	}
	if rowsB[0].RelativePath != "演员乙/ABC-123.mp4" || rowsB[0].LibraryID != libB.ID || rowsB[0].Valid != 1 {
		t.Fatalf("moved row = %+v", rowsB[0])
	}
	if n := countWorks(t, q); n != 1 {
		t.Fatalf("works after move = %d", n)
	}

	// 3) File gone (115 says not found): row + work are deleted.
	fake.files = map[string]c115.Entry{}
	fake.missing["f1"] = true
	st, err = scMiss.Scan(ctx, libB, nil)
	if err != nil || st.Vanished != 1 {
		t.Fatalf("gone scan = %+v err=%v", st, err)
	}
	rowsB, _ = q.ListMediaFilesByLibrary(ctx, libB.ID)
	if len(rowsB) != 0 || countWorks(t, q) != 0 {
		t.Fatalf("after gone rows=%d works=%d", len(rowsB), countWorks(t, q))
	}
}

// hideWalkC115 lists nothing while get_info still answers for the files.
type hideWalkC115 struct{ inner *fakeC115 }

func (h *hideWalkC115) WalkFiles(ctx context.Context, cid string, fn func(c115.Entry) error, onPage func(offset, total int)) error {
	return nil
}
func (h *hideWalkC115) CategoryPath(ctx context.Context, cid string) (string, []c115.PathNode, error) {
	return h.inner.CategoryPath(ctx, cid)
}
func (h *hideWalkC115) DirectURLs(ctx context.Context, pickcodes []string) (map[string]c115.DirectURL, error) {
	return h.inner.DirectURLs(ctx, pickcodes)
}
func (h *hideWalkC115) NewRangeReader(ctx context.Context, pickcode string) (*c115.RangeReader, error) {
	return h.inner.NewRangeReader(ctx, pickcode)
}
func (h *hideWalkC115) GetFileByID(ctx context.Context, fid string) (*c115.Entry, error) {
	return h.inner.GetFileByID(ctx, fid)
}

func TestScan115AdoptsFileMovedInFromAnotherLibrary(t *testing.T) {
	ctx := context.Background()
	q := newQueries(t)
	libA := make115Library(t, q, "J", "jav", "rootA")
	libB := make115Library(t, q, "new", "jav", "rootB")
	fake := &fakeC115{
		files: map[string]c115.Entry{
			"f1": {ID: "f1", ParentID: "d1", Name: "ABC-123.mp4", Pickcode: "pc1", Size: 10},
		},
		dirs: map[string]fakeDir115{
			"d1": {name: "演员甲", anc: []c115.PathNode{{ID: "rootA", Name: "J"}}},
			"d2": {name: "演员乙", anc: []c115.PathNode{{ID: "rootB", Name: "new"}}},
		},
		missing: map[string]bool{},
	}
	sc := &Scanner{Q: q, C115: fake, SkipProbe: true}
	if st, err := sc.Scan(ctx, libA, nil); err != nil || st.New != 1 {
		t.Fatalf("scan A = %+v err=%v", st, err)
	}
	// Moved in 115 to library B; B is scanned first.
	fake.files["f1"] = c115.Entry{ID: "f1", ParentID: "d2", Name: "ABC-123.mp4", Pickcode: "pc1", Size: 10}
	st, err := sc.Scan(ctx, libB, nil)
	if err != nil || st.Moved != 1 || st.New != 0 {
		t.Fatalf("scan B = %+v err=%v", st, err)
	}
	rowsB, _ := q.ListMediaFilesByLibrary(ctx, libB.ID)
	if len(rowsB) != 1 || rowsB[0].RelativePath != "演员乙/ABC-123.mp4" || !rowsB[0].WorkID.Valid {
		t.Fatalf("adopted row = %+v", rowsB)
	}
	if n := countWorks(t, q); n != 1 {
		t.Fatalf("works after adoption = %d", n)
	}
	// Library A no longer owns the row: a scan of A must not delete anything.
	st, err = sc.Scan(ctx, libA, nil)
	if err != nil || st.Vanished != 0 || countWorks(t, q) != 1 {
		t.Fatalf("scan A after move = %+v err=%v works=%d", st, err, countWorks(t, q))
	}
}

func TestScanVanishedDeletesOrphanWorkAndRenameRematches(t *testing.T) {
	ctx := context.Background()
	q := newQueries(t)
	root := t.TempDir()
	copyVideo(t, filepath.Join(root, "演员甲", "ABC-123.mp4"))
	lib := makeLocalLibrary(t, q, "测试JAV", "jav", root)
	sc := &Scanner{Q: q, SkipProbe: true}
	if st, err := sc.Scan(ctx, lib, nil); err != nil || st.New != 1 {
		t.Fatalf("scan = %+v err=%v", st, err)
	}
	rows, _ := q.ListMediaFilesByLibrary(ctx, lib.ID)
	row := rows[0]
	if !row.WorkID.Valid {
		t.Fatalf("row not matched: %+v", row)
	}
	oldWork := row.WorkID.Int64

	// Rename to a corrected number: rematch moves the file to a new work and
	// prunes the old work (no valid file left).
	newName := "XYZ-456.mp4"
	if err := os.Rename(filepath.Join(root, "演员甲", "ABC-123.mp4"), filepath.Join(root, "演员甲", newName)); err != nil {
		t.Fatal(err)
	}
	if err := q.UpdateMediaFileLocation(ctx, model.UpdateMediaFileLocationParams{
		LibraryID: lib.ID, ParentCid: row.ParentCid, RelativePath: "演员甲/" + newName, FileName: newName, ID: row.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if err := sc.RematchFile(ctx, lib, row.ID); err != nil {
		t.Fatalf("RematchFile: %v", err)
	}
	updated, err := q.GetMediaFile(ctx, row.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.ParsedNumber.String != "XYZ-456" || !updated.WorkID.Valid || updated.WorkID.Int64 == oldWork {
		t.Fatalf("rematched row = %+v", updated)
	}
	if _, err := q.GetWork(ctx, oldWork); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("old work still exists: %v", err)
	}
	newWork, err := q.GetWork(ctx, updated.WorkID.Int64)
	if err != nil || newWork.JavNumber.String != "XYZ-456" {
		t.Fatalf("new work = %+v err=%v", newWork, err)
	}

	// Delete the file on disk: the vanished row takes its work with it.
	if err := os.Remove(filepath.Join(root, "演员甲", newName)); err != nil {
		t.Fatal(err)
	}
	st, err := sc.Scan(ctx, lib, nil)
	if err != nil || st.Vanished != 1 {
		t.Fatalf("vanished scan = %+v err=%v", st, err)
	}
	left, _ := q.ListMediaFilesByLibrary(ctx, lib.ID)
	if len(left) != 0 || countWorks(t, q) != 0 {
		t.Fatalf("after vanish rows=%d works=%d", len(left), countWorks(t, q))
	}
}

type pagedFakeC115 struct {
	*fakeC115
	pageSize int
}

func (p *pagedFakeC115) WalkFiles(ctx context.Context, cid string, fn func(c115.Entry) error, onPage func(offset, total int)) error {
	ids := make([]string, 0, len(p.files))
	for id := range p.files {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	total := len(ids)
	if total == 0 {
		if onPage != nil {
			onPage(0, 0)
		}
		return nil
	}
	for i, id := range ids {
		if err := fn(p.files[id]); err != nil {
			return err
		}
		if onPage != nil && ((i+1)%p.pageSize == 0 || i+1 == total) {
			onPage(i+1, total)
		}
	}
	return nil
}

func TestScanProgressPhasesAndTimings(t *testing.T) {
	ctx := context.Background()
	q := newQueries(t)
	lib := make115Library(t, q, "J", "jav", "root")
	fake := &fakeC115{
		files: map[string]c115.Entry{
			"f1": {ID: "f1", ParentID: "d1", Name: "ABC-123.mp4", Pickcode: "pc1", Size: 10},
			"f2": {ID: "f2", ParentID: "d1", Name: "ABC-124.mp4", Pickcode: "pc2", Size: 10},
			"f3": {ID: "f3", ParentID: "d1", Name: "ABC-125.mp4", Pickcode: "pc3", Size: 10},
		},
		dirs: map[string]fakeDir115{
			"d1": {name: "演员", anc: []c115.PathNode{{ID: "root", Name: "J"}}},
		},
	}
	var events []Progress
	sc := &Scanner{Q: q, C115: &pagedFakeC115{fakeC115: fake, pageSize: 1}, SkipProbe: true}
	st, err := sc.Scan(ctx, lib, func(p Progress) { events = append(events, p) })
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	var listing, dirs []string
	for _, ev := range events {
		switch ev.Phase {
		case "listing":
			listing = append(listing, strconv.Itoa(ev.Done)+"/"+strconv.Itoa(ev.Total))
		case "dirs":
			dirs = append(dirs, strconv.Itoa(ev.Done)+"/"+strconv.Itoa(ev.Total))
		}
	}
	if len(listing) != 3 || listing[0] != "1/3" || listing[1] != "2/3" || listing[2] != "3/3" {
		t.Fatalf("listing progress = %v, want [1/3 2/3 3/3]", listing)
	}
	if len(dirs) != 2 || dirs[0] != "0/1" || dirs[1] != "1/1" {
		t.Fatalf("dirs progress = %v, want [0/1 1/1]", dirs)
	}
	if fake.dirCalls != 1 {
		t.Fatalf("CategoryPath calls = %d, want 1", fake.dirCalls)
	}
	raw, _ := json.Marshal(st)
	for _, key := range []string{"ms_listing", "ms_confirm", "ms_process"} {
		if !strings.Contains(string(raw), `"`+key+`"`) {
			t.Fatalf("stat JSON missing %s: %s", key, raw)
		}
	}

	// Second scan: both rows vanish; confirming progress must step 1/2 → 2/2.
	fake.missing = map[string]bool{"f1": true, "f2": true, "f3": true}
	events = nil
	sc2 := &Scanner{Q: q, C115: &hideWalkC115{inner: fake}}
	st, err = sc2.Scan(ctx, lib, func(p Progress) { events = append(events, p) })
	if err != nil {
		t.Fatalf("Scan vanished: %v", err)
	}
	if st.Vanished != 3 {
		t.Fatalf("vanished = %d, want 3", st.Vanished)
	}
	var confirming, dirs2 []string
	for _, ev := range events {
		switch ev.Phase {
		case "confirming":
			confirming = append(confirming, strconv.Itoa(ev.Done)+"/"+strconv.Itoa(ev.Total))
		case "dirs":
			dirs2 = append(dirs2, strconv.Itoa(ev.Done)+"/"+strconv.Itoa(ev.Total))
		}
	}
	if len(confirming) != 3 || confirming[0] != "1/3" || confirming[1] != "2/3" || confirming[2] != "3/3" {
		t.Fatalf("confirming progress = %v, want [1/3 2/3 3/3]", confirming)
	}
	if len(dirs2) != 0 {
		t.Fatalf("second scan should reuse dir cache, got dirs progress %v", dirs2)
	}
}

func TestScanImagesLocalAndRescan(t *testing.T) {
	ctx := context.Background()
	q := newQueries(t)
	root := t.TempDir()
	// A real 64x96 PNG so dimensions come from the header.
	img := image.NewRGBA(image.Rect(0, 0, 64, 96))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "相册"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "相册", "a.png"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "相册", "b.WEBP"), []byte("not-webp"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "相册", "note.txt"), []byte("skip"), 0o644); err != nil {
		t.Fatal(err)
	}
	lib := makeLocalLibrary(t, q, "图片测试", "movie", root)
	sc := &Scanner{Q: q}
	st, err := sc.Scan(ctx, lib, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.New != 2 || st.Matched != 0 || st.Unmatched != 0 {
		t.Fatalf("scan stat = %+v", st)
	}
	rows, err := q.ListMediaFilesByLibrary(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	var pngRow *model.ListMediaFilesByLibraryRow
	for i := range rows {
		r := &rows[i]
		if r.FileKind != "image" || r.MatchStatus != "ignored" || r.WorkID.Valid {
			t.Fatalf("image row = %+v", r)
		}
		if r.FileName == "a.png" {
			pngRow = r
		}
	}
	if pngRow == nil {
		t.Fatal("a.png not scanned")
	}
	var w, h sql.NullInt64
	if err := q.DB().QueryRow(`SELECT width, height FROM media_file WHERE id = ?`, pngRow.ID).Scan(&w, &h); err != nil {
		t.Fatal(err)
	}
	if w.Int64 != 64 || h.Int64 != 96 {
		t.Fatalf("dims = %v x %v, want 64 x 96", w, h)
	}
	var works int
	if err := q.DB().QueryRow(`SELECT COUNT(*) FROM work`).Scan(&works); err != nil {
		t.Fatal(err)
	}
	if works != 0 {
		t.Fatalf("image scan created works: %d", works)
	}
	st, err = sc.Scan(ctx, lib, nil)
	if err != nil || st.New != 0 || st.Changed != 0 || st.Vanished != 0 {
		t.Fatalf("rescan stat = %+v err=%v", st, err)
	}
	if fileKind("a.JPG") != "image" || fileKind("b.webp") != "image" || fileKind("c.avif") != "image" {
		t.Fatal("image extensions not classified")
	}
}
