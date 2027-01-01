package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/neodeng23/Vela/core/model"
)

// ---------------------------------------------------------------------------
// Synthetic MP4 builder (just enough boxes for mp4check).
// ---------------------------------------------------------------------------

func catB(parts ...[]byte) []byte {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	out := make([]byte, 0, n)
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func b32(v uint32) []byte {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, v)
	return b
}

func box(typ string, parts ...[]byte) []byte {
	body := catB(parts...)
	return catB(b32(uint32(8+len(body))), []byte(typ), body)
}

type synthTrack struct {
	handler   string
	timescale uint32
	deltas    []uint32 // one per sample
	sizes     []uint32 // one per sample
	chunks    []uint32 // chunk offsets, one chunk per sample
}

func (t synthTrack) trak() []byte {
	var dur uint32
	for _, d := range t.deltas {
		dur += d
	}
	mdhd := box("mdhd", b32(0), b32(0), b32(0), b32(t.timescale), b32(dur), []byte{0x55, 0xc4, 0, 0})
	hdlr := box("hdlr", b32(0), b32(0), []byte(t.handler), make([]byte, 12), []byte{0})
	var sttsParts [][]byte
	sttsParts = append(sttsParts, b32(0), b32(uint32(len(t.deltas))))
	for _, d := range t.deltas {
		sttsParts = append(sttsParts, b32(1), b32(d))
	}
	stts := box("stts", sttsParts...)
	stsc := box("stsc", b32(0), b32(1), b32(1), b32(1), b32(1))
	var stszParts [][]byte
	stszParts = append(stszParts, b32(0), b32(0), b32(uint32(len(t.sizes))))
	for _, s := range t.sizes {
		stszParts = append(stszParts, b32(s))
	}
	stsz := box("stsz", stszParts...)
	var stcoParts [][]byte
	stcoParts = append(stcoParts, b32(0), b32(uint32(len(t.chunks))))
	for _, c := range t.chunks {
		stcoParts = append(stcoParts, b32(c))
	}
	stco := box("stco", stcoParts...)
	stbl := box("stbl", stts, stsc, stsz, stco)
	minf := box("minf", stbl)
	mdia := box("mdia", mdhd, hdlr, minf)
	return box("trak", mdia)
}

// synthMP4 builds an MP4 with one video + one audio track (4 samples each,
// 1s per sample, 1 sample per chunk). good → audio sits right after each
// video chunk (small drift); bad → audio chunks sit 6 MiB past the video ones.
func synthMP4(bad bool) []byte {
	const dataLen = 8 << 20
	ftyp := box("ftyp", []byte("isom"), b32(0x200), []byte("isomiso2mp41"))
	mdatStart := uint32(len(ftyp))
	dataStart := mdatStart + 8
	video := synthTrack{
		handler: "vide", timescale: 1000,
		deltas: []uint32{1000, 1000, 1000, 1000},
		sizes:  []uint32{1000, 1000, 1000, 1000},
	}
	audio := synthTrack{
		handler: "soun", timescale: 1000,
		deltas: []uint32{1000, 1000, 1000, 1000},
		sizes:  []uint32{100, 100, 100, 100},
	}
	for i := uint32(0); i < 4; i++ {
		video.chunks = append(video.chunks, dataStart+i*4096)
		if bad {
			audio.chunks = append(audio.chunks, dataStart+6<<20+i*1024)
		} else {
			audio.chunks = append(audio.chunks, dataStart+i*4096+1024)
		}
	}
	moov := box("moov", video.trak(), audio.trak())
	mdat := box("mdat", make([]byte, dataLen))
	return catB(ftyp, mdat, moov)
}

// ---------------------------------------------------------------------------

func TestAggregatePlayCheck(t *testing.T) {
	now := time.Now().UTC()
	fresh := now.Format(time.RFC3339)
	stale := now.Add(-5 * time.Minute).Format(time.RFC3339)
	mk := func(name, st, at string) model.MediaFile {
		return model.MediaFile{
			FileName: name, FileKind: "video", Valid: 1,
			PlayCheck: st, PlayCheckedAt: at, PlayCheckDetail: `[{"code":"av-drift","text":"x"}]`,
		}
	}
	cases := []struct {
		name  string
		files []model.MediaFile
		want  string
	}{
		{"none", []model.MediaFile{mk("a.mp4", "", "")}, ""},
		{"ok", []model.MediaFile{mk("a.mp4", "ok", fresh)}, "ok"},
		{"checking", []model.MediaFile{mk("a.mp4", "checking", fresh)}, "checking"},
		{"stale checking is unchecked", []model.MediaFile{mk("a.mp4", "checking", stale)}, ""},
		{"bad wins", []model.MediaFile{mk("a.mp4", "ok", fresh), mk("b.mp4", "bad", fresh)}, "bad"},
		{"error", []model.MediaFile{mk("a.mp4", "error", fresh)}, "error"},
		{"ok + error → error", []model.MediaFile{mk("a.mp4", "ok", fresh), mk("b.mp4", "error", fresh)}, "error"},
		{"ok + unchecked → unchecked", []model.MediaFile{mk("a.mp4", "ok", fresh), mk("b.mp4", "", "")}, ""},
		{"non-mp4 ignored", []model.MediaFile{mk("a.mkv", "", ""), mk("b.mp4", "ok", fresh)}, "ok"},
		{"no mp4 files", []model.MediaFile{mk("a.mkv", "bad", fresh)}, ""},
	}
	for _, tc := range cases {
		got := aggregatePlayCheck(tc.files, now)
		if got.PlayCheck != tc.want {
			t.Errorf("%s: status = %q, want %q", tc.name, got.PlayCheck, tc.want)
		}
	}
	bad := aggregatePlayCheck([]model.MediaFile{mk("a.mp4", "bad", fresh)}, now)
	if len(bad.PlayCheckDetail) != 1 || bad.PlayCheckDetail[0].Code != "av-drift" {
		t.Errorf("bad detail = %+v", bad.PlayCheckDetail)
	}
}

func waitPlayCheckDone(t *testing.T, h http.Handler, workID int64) playCheckFields {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	path := "/api/works/" + strconv.FormatInt(workID, 10) + "/play-check"
	for {
		rec := doRequest(h, http.MethodGet, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body.String())
		}
		var out playCheckFields
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		if out.PlayCheck != playCheckChecking {
			return out
		}
		if time.Now().After(deadline) {
			t.Fatalf("play check still checking after timeout: %s", rec.Body.String())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestPlayCheckLocalMP4Flow(t *testing.T) {
	s, db := newTestServer(t)
	now := model.Now()
	root := t.TempDir()
	goodBytes := synthMP4(false)
	badBytes := synthMP4(true)
	if err := os.WriteFile(filepath.Join(root, "good.mp4"), goodBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "bad.mp4"), badBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('L','movie','local',?,?)`, root, now)
	goodWork := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','G',?,?)`, now, now)
	badWork := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','B',?,?)`, now, now)
	mkvWork := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('movie','M',?,?)`, now, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','good.mp4','good.mp4',?,1,?)`, lib, goodWork, len(goodBytes), now)
	badFileID := mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','bad.mp4','bad.mp4',?,1,?)`, lib, badWork, len(badBytes), now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, created_at) VALUES (?,?,'video','m.mkv','m.mkv',0,1,?)`, lib, mkvWork, now)

	h := s.routes()
	// Non-MP4 → 400 without touching the state.
	rec := doRequest(h, http.MethodPost, fmt.Sprintf("/api/works/%d/play-check", mkvWork), "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("mkv POST = %d %s, want 400", rec.Code, rec.Body.String())
	}

	// Good file → ok.
	rec = doRequest(h, http.MethodPost, fmt.Sprintf("/api/works/%d/play-check", goodWork), "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("good POST = %d %s, want 202", rec.Code, rec.Body.String())
	}
	var start struct {
		PlayCheck string `json:"play_check"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &start); err != nil {
		t.Fatal(err)
	}
	if start.PlayCheck != playCheckChecking {
		t.Fatalf("POST response play_check = %q, want checking", start.PlayCheck)
	}
	got := waitPlayCheckDone(t, h, goodWork)
	if got.PlayCheck != playCheckOK || len(got.PlayCheckDetail) != 0 {
		t.Fatalf("good work result = %+v, want ok", got)
	}
	// Work detail carries the same fields.
	rec = doRequest(h, http.MethodGet, fmt.Sprintf("/api/works/%d", goodWork), "")
	var detail struct {
		PlayCheck     string `json:"play_check"`
		PlayCheckedAt string `json:"play_checked_at"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.PlayCheck != playCheckOK || detail.PlayCheckedAt == "" {
		t.Fatalf("work detail play check = %+v", detail)
	}
	// Filter: nothing flagged yet.
	rec = doRequest(h, http.MethodGet, "/api/works?play_check=1", "")
	var list struct {
		Total int64 `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if list.Total != 0 {
		t.Fatalf("play_check=1 total = %d, want 0", list.Total)
	}

	// Bad file → bad + av-drift detail.
	rec = doRequest(h, http.MethodPost, fmt.Sprintf("/api/works/%d/play-check", badWork), "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("bad POST = %d %s, want 202", rec.Code, rec.Body.String())
	}
	got = waitPlayCheckDone(t, h, badWork)
	if got.PlayCheck != playCheckBad {
		t.Fatalf("bad work result = %+v, want bad", got)
	}
	if len(got.PlayCheckDetail) == 0 || got.PlayCheckDetail[0].Code != "av-drift" {
		t.Fatalf("bad detail = %+v, want av-drift", got.PlayCheckDetail)
	}
	// /plan 把体检结论带给客户端（桌面端看到 bad 自动走分轨兼容播放）。
	rec = doRequest(h, http.MethodGet, fmt.Sprintf("/api/files/%d/plan?native=1", badFileID), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("plan = %d %s", rec.Code, rec.Body.String())
	}
	var planResp struct {
		PlayCheck string `json:"playCheck"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &planResp); err != nil {
		t.Fatal(err)
	}
	if planResp.PlayCheck != playCheckBad {
		t.Fatalf("plan playCheck = %q, want bad (%s)", planResp.PlayCheck, rec.Body.String())
	}
	// Filter: only the bad work.
	rec = doRequest(h, http.MethodGet, "/api/works?play_check=1", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if list.Total != 1 {
		t.Fatalf("play_check=1 total = %d, want 1", list.Total)
	}
	// Re-check the same work: accepted again, state returns to ok/bad afterwards.
	rec = doRequest(h, http.MethodPost, fmt.Sprintf("/api/works/%d/play-check", badWork), "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("bad recheck POST = %d %s", rec.Code, rec.Body.String())
	}
	got = waitPlayCheckDone(t, h, badWork)
	if got.PlayCheck != playCheckBad {
		t.Fatalf("bad recheck result = %+v", got)
	}
}

func TestPlayCheck115Unconfigured(t *testing.T) {
	s, db := newTestServer(t)
	now := model.Now()
	lib := mustInsert(t, db, `INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('J','jav','115','root',?)`, now)
	work := mustInsert(t, db, `INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav','W',?,?)`, now, now)
	mustInsert(t, db, `INSERT INTO media_file (library_id, work_id, file_kind, file_name, relative_path, size_bytes, valid, pickcode, created_at) VALUES (?,?,'video','a.mp4','a/a.mp4',1000,1,'pc',?)`, lib, work, now)
	h := s.routes()
	rec := doRequest(h, http.MethodPost, fmt.Sprintf("/api/works/%d/play-check", work), "")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("POST = %d %s, want 202", rec.Code, rec.Body.String())
	}
	got := waitPlayCheckDone(t, h, work)
	if got.PlayCheck != playCheckError {
		t.Fatalf("115 unconfigured result = %+v, want error", got)
	}
	if len(got.PlayCheckDetail) == 0 || got.PlayCheckDetail[0].Text != "115 未配置" {
		t.Fatalf("detail = %+v, want 115 未配置", got.PlayCheckDetail)
	}
}

// playCheckTimeout must bound a check even when the read itself is wedged:
// local file reads (os.Open / ReadAt on a stalled network mount) ignore ctx.
func TestCheckWithTimeoutAbandonsWedgedRead(t *testing.T) {
	saved := playCheckTimeout
	playCheckTimeout = 80 * time.Millisecond
	t.Cleanup(func() { playCheckTimeout = saved })

	block := make(chan struct{})
	defer close(block) // let the abandoned goroutine finish after the test
	start := time.Now()
	status, detail := checkWithTimeout(func(ctx context.Context) (string, string) {
		<-block
		return playCheckOK, ""
	})
	if status != playCheckError {
		t.Fatalf("status = %q, want error (%s)", status, detail)
	}
	var issues []playCheckIssue
	if err := json.Unmarshal([]byte(detail), &issues); err != nil || len(issues) != 1 || issues[0].Code != "error" {
		t.Fatalf("detail = %q", detail)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("timeout took %v, want ~80ms", elapsed)
	}
}

// A finished check comes back as-is, never as a timeout.
func TestCheckWithTimeoutReturnsResult(t *testing.T) {
	const wantDetail = `[{"code":"av-drift","text":"x"}]`
	status, detail := checkWithTimeout(func(ctx context.Context) (string, string) {
		return playCheckBad, wantDetail
	})
	if status != playCheckBad || detail != wantDetail {
		t.Fatalf("got %q %q, want %q %q", status, detail, playCheckBad, wantDetail)
	}
}
