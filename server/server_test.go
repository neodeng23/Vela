package main

import (
	"context"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeng23/Vela/core/c115"
	"github.com/neodeng23/Vela/core/model"
)

func newTestServer(t *testing.T) (*server, *sql.DB) {
	t.Helper()
	db, q, err := model.Open(":memory:")
	if err != nil {
		t.Fatalf("model.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return newServer(q, db), db
}

type fake115 struct {
	alive    bool
	aliveErr error
	usage    *c115.SpaceUsage
	usageErr error
}

func (f *fake115) CheckAlive(context.Context) (bool, error) { return f.alive, f.aliveErr }
func (f *fake115) SpaceUsage(context.Context) (*c115.SpaceUsage, error) {
	return f.usage, f.usageErr
}

type fakeQR struct {
	sess       *c115.QRSession
	startErr   error
	image      []byte
	imageErr   error
	status     c115.QRStatus
	msg        string
	pollErr    error
	cookie     string
	loginErr   error
	pollCalls  int
	loginCalls int
}

func (f *fakeQR) Start(context.Context) (*c115.QRSession, error) {
	if f.startErr != nil {
		return nil, f.startErr
	}
	return f.sess, nil
}
func (f *fakeQR) Poll(context.Context, *c115.QRSession) (c115.QRStatus, string, error) {
	f.pollCalls++
	return f.status, f.msg, f.pollErr
}
func (f *fakeQR) Login(context.Context, *c115.QRSession) (string, error) {
	f.loginCalls++
	return f.cookie, f.loginErr
}
func (f *fakeQR) ImagePNG(context.Context, *c115.QRSession) ([]byte, error) {
	if f.imageErr != nil {
		return nil, f.imageErr
	}
	return f.image, nil
}

func doRequest(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func decodeMap(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatalf("invalid json response %q: %v", rec.Body.String(), err)
	}
	return m
}

func Test115StatusUnconfigured(t *testing.T) {
	s, _ := newTestServer(t)
	rec := doRequest(s.routes(), http.MethodGet, "/api/115/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status code = %d", rec.Code)
	}
	m := decodeMap(t, rec)
	if m["configured"] != false {
		t.Fatalf("response = %v", m)
	}
}

func Test115StatusConfigured(t *testing.T) {
	s, _ := newTestServer(t)
	s.cli = &fake115{alive: true, usage: &c115.SpaceUsage{TotalBytes: 100, UsedBytes: 40, FreeBytes: 60}}
	rec := doRequest(s.routes(), http.MethodGet, "/api/115/status", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status code = %d", rec.Code)
	}
	var resp status115Response
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.Configured || !resp.Alive || resp.Space == nil || resp.Space.Total != 100 || resp.Space.Used != 40 || resp.Space.Free != 60 {
		t.Fatalf("resp = %+v", resp)
	}
}

func Test115StatusNotAliveAndErrors(t *testing.T) {
	cases := []struct {
		name    string
		fake    *fake115
		alive   bool
		wantErr bool
	}{
		{"dead", &fake115{alive: false}, false, false},
		{"check error", &fake115{aliveErr: errors.New("boom")}, false, true},
		{"space error", &fake115{alive: true, usageErr: errors.New("space boom")}, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := newTestServer(t)
			s.cli = tc.fake
			rec := doRequest(s.routes(), http.MethodGet, "/api/115/status", "")
			if rec.Code != http.StatusOK {
				t.Fatalf("status code = %d", rec.Code)
			}
			var resp status115Response
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatal(err)
			}
			if !resp.Configured || resp.Alive != tc.alive || (resp.Error != "") != tc.wantErr {
				t.Fatalf("resp = %+v", resp)
			}
		})
	}
}

func Test115QRFlow(t *testing.T) {
	s, db := newTestServer(t)
	fr := &fakeQR{
		sess:  &c115.QRSession{UID: "u1", Time: 1700000000, Sign: "sg", QRCode: "https://115.com/scan/dg-u1"},
		image: []byte("PNGDATA"),
	}
	s.newQR = func() qrProvider { return fr }
	h := s.routes()

	rec := doRequest(h, http.MethodGet, "/api/115/qr", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("qr code = %d body=%s", rec.Code, rec.Body.String())
	}
	m := decodeMap(t, rec)
	if m["uid"] != "u1" || m["image"] != "data:image/png;base64,UE5HREFUQQ==" {
		t.Fatalf("qr response = %v", m)
	}

	fr.status, fr.msg = c115.QRScanned, "已扫码"
	rec = doRequest(h, http.MethodPost, "/api/115/qr/poll", `{"uid":"u1"}`)
	if rec.Code != http.StatusOK || decodeMap(t, rec)["status"] != "scanned" {
		t.Fatalf("poll scanned = %d %s", rec.Code, rec.Body.String())
	}

	const cookie = "UID=12345_R1_abc; CID=C; SEID=S; KID=K"
	fr.status, fr.cookie = c115.QRAllowed, cookie
	rec = doRequest(h, http.MethodPost, "/api/115/qr/poll", `{"uid":"u1"}`)
	if rec.Code != http.StatusOK || decodeMap(t, rec)["status"] != "allowed" {
		t.Fatalf("poll allowed = %d %s", rec.Code, rec.Body.String())
	}
	if s.cli == nil {
		t.Fatal("115 client not set after QR login")
	}
	q := model.New(db)
	got, err := q.GetSetting(context.Background(), setting115Cookie)
	if err != nil || got != cookie {
		t.Fatalf("saved cookie = %q, %v", got, err)
	}
	if fr.loginCalls != 1 {
		t.Fatalf("login calls = %d", fr.loginCalls)
	}

	// The session is dropped after a successful login.
	rec = doRequest(h, http.MethodPost, "/api/115/qr/poll", `{"uid":"u1"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("poll after login = %d", rec.Code)
	}
}

func Test115QRExpiredDropsSession(t *testing.T) {
	s, _ := newTestServer(t)
	fr := &fakeQR{sess: &c115.QRSession{UID: "u2"}, image: []byte("x"), status: c115.QRExpired, msg: "已过期"}
	s.newQR = func() qrProvider { return fr }
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/115/qr", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("qr = %d", rec.Code)
	}
	rec = doRequest(h, http.MethodPost, "/api/115/qr/poll", `{"uid":"u2"}`)
	if rec.Code != http.StatusOK || decodeMap(t, rec)["status"] != "expired" {
		t.Fatalf("poll expired = %d %s", rec.Code, rec.Body.String())
	}
	if len(s.qrSessions) != 0 {
		t.Fatalf("expired session kept: %v", s.qrSessions)
	}
}

func Test115QRPollValidation(t *testing.T) {
	s, _ := newTestServer(t)
	h := s.routes()
	if rec := doRequest(h, http.MethodPost, "/api/115/qr/poll", "not-json"); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad body = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodPost, "/api/115/qr/poll", `{"uid":"nope"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown uid = %d", rec.Code)
	}
}

func Test115QRStartFailure(t *testing.T) {
	s, _ := newTestServer(t)
	s.newQR = func() qrProvider { return &fakeQR{startErr: errors.New("115 down")} }
	rec := doRequest(s.routes(), http.MethodGet, "/api/115/qr", "")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("start failure = %d", rec.Code)
	}
}

func TestScrapeRoutingAndSourcesAPI(t *testing.T) {
	s, db := newTestServer(t)
	h := s.routes()

	rec := doRequest(h, http.MethodGet, "/api/scrape/routing", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get routing = %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{`"kind":"jav_censored"`, `"1pondo"`, `"default_route"`, `"sources"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("routing body missing %s: %.300s", want, body)
		}
	}

	if rec := doRequest(h, http.MethodPut, "/api/scrape/routing", `{"routes":{"nope":["tmdb"]}}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown kind = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodPut, "/api/scrape/routing", `{"routes":{"jav_censored":["nosuch"]}}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown source = %d", rec.Code)
	}
	rec = doRequest(h, http.MethodPut, "/api/scrape/routing", `{"routes":{"jav_censored":["dmm","r18dev"]}}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"kind":"jav_censored","route":["dmm","r18dev"]`) {
		t.Fatalf("put routing = %d %s", rec.Code, rec.Body.String())
	}
	raw, err := s.q.GetSetting(context.Background(), "scrape.routing")
	if err != nil || !strings.Contains(raw, `"jav_censored":["dmm","r18dev"]`) {
		t.Fatalf("saved setting = %q %v", raw, err)
	}
	// reset to defaults
	if rec := doRequest(h, http.MethodPut, "/api/scrape/routing", `{}`); rec.Code != http.StatusOK {
		t.Fatalf("reset routing = %d", rec.Code)
	}
	rec = doRequest(h, http.MethodGet, "/api/scrape/routing", "")
	if !strings.Contains(rec.Body.String(), `"kind":"jav_censored","route":["r18dev","dmm","javdb"]`) {
		t.Fatalf("default route not restored: %.300s", rec.Body.String())
	}

	rec = doRequest(h, http.MethodGet, "/api/scrape/sources", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"tmdb"`) || !strings.Contains(rec.Body.String(), `"name":"javdb"`) {
		t.Fatalf("sources = %d %s", rec.Code, rec.Body.String())
	}
	// active cooldown shows up in the source list
	if _, err := db.Exec(`INSERT INTO source_cooldown (source, reason, until, strikes, updated_at) VALUES ('javdb','403','2999-01-01T00:00:00Z',3,'2026-12-24T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	rec = doRequest(h, http.MethodGet, "/api/scrape/sources", "")
	if !strings.Contains(rec.Body.String(), `"source":"javdb","active":true`) || !strings.Contains(rec.Body.String(), `"strikes":3`) {
		t.Fatalf("cooldown not visible: %.400s", rec.Body.String())
	}
	if rec := doRequest(h, http.MethodDelete, "/api/scrape/sources/nosuch/cooldown", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("clear unknown source = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodDelete, "/api/scrape/sources/javdb/cooldown", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("clear cooldown = %d", rec.Code)
	}
	rec = doRequest(h, http.MethodGet, "/api/scrape/sources", "")
	if strings.Contains(rec.Body.String(), `"active":true`) {
		t.Fatalf("cooldown still active: %.400s", rec.Body.String())
	}
}

func TestScrapeWorkURLValidation(t *testing.T) {
	s, db := newTestServer(t)
	res, err := db.Exec(`INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav', 'SSIS-589', 'SSIS-589', '2026-12-24T00:00:00Z', '2026-12-24T00:00:00Z')`)
	if err != nil {
		t.Fatal(err)
	}
	wid, _ := res.LastInsertId()
	h := s.routes()
	rec := doRequest(h, http.MethodPost, "/api/works/"+strconv.FormatInt(wid, 10)+"/scrape", `{"url":"https://example.com/v/x"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unsupported url = %d %s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(h, http.MethodPost, "/api/works/999999/scrape", `{"url":"https://www.javbus.com/SSIS-589"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown work = %d", rec.Code)
	}
}

func TestMediaPlanAndStream(t *testing.T) {
	s, db := newTestServer(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "movie.mp4"), []byte("0123456789abcdef"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := "2026-12-24T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('local mv', 'movie', 'local', ?, ?)`, dir, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	fRes, err := db.Exec(`INSERT INTO media_file (library_id, file_kind, size_bytes, relative_path, file_name, match_status, container, video_codec, audio_codec, pixel_format, width, height, bitrate, valid, created_at)
	                      VALUES (?, 'video', 16, 'movie.mp4', 'movie.mp4', 'matched', 'mp4', 'h264', 'aac', 'yuv420p', 1920, 1080, 4000000, 1, ?)`, libID, now)
	if err != nil {
		t.Fatal(err)
	}
	fid, _ := fRes.LastInsertId()
	h := s.routes()
	base := "/api/files/" + strconv.FormatInt(fid, 10)

	rec := doRequest(h, http.MethodGet, base+"/plan?decode=hevc,hevc10&maxBitrate=8000000&maxWidth=1920", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("plan = %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"level":1`) || !strings.Contains(body, `"protocol":"range"`) || !strings.Contains(body, `"src":"`+base+`/stream"`) {
		t.Fatalf("plan body = %s", body)
	}
	rec = doRequest(h, http.MethodGet, base+"/plan?maxWidth=1280", "")
	if !strings.Contains(rec.Body.String(), `"level":5`) || !strings.Contains(rec.Body.String(), `"protocol":"hls"`) ||
		!strings.Contains(rec.Body.String(), `/hls/index.m3u8?w=1280`) {
		t.Fatalf("exceeded plan = %s", rec.Body.String())
	}
	if rec := doRequest(h, http.MethodGet, base+"/plan?maxBitrate=nope", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad maxBitrate = %d", rec.Code)
	}
	// Headset rule (device=headset): a 4K H.264 8-bit file direct-plays even
	// at 27 Mbps (no flat 8M/1920 cap), and a non-direct-playable file gets
	// the fixed 1920/8M HLS target in its src.
	if _, err := db.Exec(`UPDATE media_file SET width=4096, height=2048, bitrate=27000000 WHERE id=?`, fid); err != nil {
		t.Fatal(err)
	}
	rec = doRequest(h, http.MethodGet, base+"/plan?device=headset", "")
	if body := rec.Body.String(); !strings.Contains(body, `"level":1`) || !strings.Contains(body, `"protocol":"range"`) {
		t.Fatalf("headset 4K h264 plan = %s", body)
	}
	// Same file with the old flat cap still transcodes (other clients unchanged).
	rec = doRequest(h, http.MethodGet, base+"/plan?maxBitrate=8000000&maxWidth=1920", "")
	if body := rec.Body.String(); !strings.Contains(body, `"level":5`) || !strings.Contains(body, `w=1920`) || !strings.Contains(body, `b=8000000`) {
		t.Fatalf("flat cap plan = %s", body)
	}
	// Headset + HEVC: direct-plays when the client reports decode support
	// (hevc/hevc10), transcodes to the fixed headset HLS profile (1920/8M)
	// when it doesn't.
	if _, err := db.Exec(`UPDATE media_file SET video_codec='hevc' WHERE id=?`, fid); err != nil {
		t.Fatal(err)
	}
	rec = doRequest(h, http.MethodGet, base+"/plan?device=headset&decode=hevc,hevc10", "")
	if body := rec.Body.String(); !strings.Contains(body, `"level":1`) || !strings.Contains(body, `"protocol":"range"`) {
		t.Fatalf("headset hevc with decode plan = %s", body)
	}
	rec = doRequest(h, http.MethodGet, base+"/plan?device=headset", "")
	if body := rec.Body.String(); !strings.Contains(body, `"level":5`) || !strings.Contains(body, `w=1920`) || !strings.Contains(body, `b=8000000`) {
		t.Fatalf("headset hevc without decode plan = %s", body)
	}
	if _, err := db.Exec(`UPDATE media_file SET video_codec='h264' WHERE id=?`, fid); err != nil {
		t.Fatal(err)
	}

	rec = doRequest(h, http.MethodGet, base+"/stream", "")
	if rec.Code != http.StatusOK || rec.Body.String() != "0123456789abcdef" || rec.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("stream = %d %q headers=%v", rec.Code, rec.Body.String(), rec.Header())
	}
	req := httptest.NewRequest(http.MethodGet, base+"/stream", nil)
	req.Header.Set("Range", "bytes=4-7")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusPartialContent || rr.Body.String() != "4567" || rr.Header().Get("Content-Range") != "bytes 4-7/16" {
		t.Fatalf("range stream = %d %q %v", rr.Code, rr.Body.String(), rr.Header())
	}
	if rec := doRequest(h, http.MethodGet, "/api/files/999999/plan", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing file plan = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodGet, "/api/files/999999/stream", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing file stream = %d", rec.Code)
	}
}

func TestMediaPlanRemuxAndHLSPlaylist(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-24T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('local mv', 'movie', 'local', '/tmp', ?)`, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	res, err := db.Exec(`INSERT INTO media_file (library_id, file_kind, size_bytes, relative_path, file_name, match_status, container, video_codec, audio_codec, pixel_format, width, height, bitrate, duration_sec, valid, created_at)
	                     VALUES (?, 'video', 4000000000, 'dts.mkv', 'dts.mkv', 'matched', 'mkv', 'hevc', 'dts', 'yuv420p10le', 1920, 1080, 8000000, 13, 1, ?)`, libID, now)
	if err != nil {
		t.Fatal(err)
	}
	fid, _ := res.LastInsertId()
	h := s.routes()
	base := "/api/files/" + strconv.FormatInt(fid, 10)

	// HEVC 10-bit decodable + incompatible audio (DTS) -> level 2; without a
	// cached remux this must be on-demand HLS immediately (never block on a
	// whole-file remux of a 115 movie).
	rec := doRequest(h, http.MethodGet, base+"/plan?decode=hevc,hevc10", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"level":2`) || !strings.Contains(rec.Body.String(), `"protocol":"hls"`) || !strings.Contains(rec.Body.String(), `"processing":false`) {
		t.Fatalf("level2 fallback plan = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `/hls/index.m3u8`) {
		t.Fatalf("level2 hls src missing: %s", rec.Body.String())
	}
	// Cached remux is still served via Range when it exists.
	s.dataDir = t.TempDir()
	if err := os.MkdirAll(filepath.Join(s.dataDir, "cache", "remux"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.dataDir, "cache", "remux", fmt.Sprintf("f%d_4000000000.mp4", fid)), []byte("cached"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec = doRequest(h, http.MethodGet, base+"/plan?decode=hevc,hevc10", "")
	if !strings.Contains(rec.Body.String(), `"protocol":"range"`) || !strings.Contains(rec.Body.String(), `"processing":false`) || !strings.Contains(rec.Body.String(), `remux=1`) {
		t.Fatalf("level2 cached remux plan = %s", rec.Body.String())
	}
	_ = os.Remove(filepath.Join(s.dataDir, "cache", "remux", fmt.Sprintf("f%d_4000000000.mp4", fid)))
	// without HEVC decoding -> level 5 HLS transcode
	rec = doRequest(h, http.MethodGet, base+"/plan?decode=", "")
	if !strings.Contains(rec.Body.String(), `"level":5`) || !strings.Contains(rec.Body.String(), `"protocol":"hls"`) {
		t.Fatalf("level5 plan = %s", rec.Body.String())
	}

	// playlist: 13s at 6s/segment => 3 segments, last 1.000s, query passed on
	rec = doRequest(h, http.MethodGet, base+"/hls/index.m3u8?w=1280&b=4000000", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "#EXT-X-ENDLIST") {
		t.Fatalf("playlist = %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{"#EXT-X-TARGETDURATION:6", "#EXTINF:6.000,\nseg_00000.ts?b=4000000&w=1280", "seg_00001.ts", "#EXTINF:1.000,\nseg_00002.ts"} {
		if !strings.Contains(body, want) {
			t.Fatalf("playlist missing %q:\n%s", want, body)
		}
	}
	if rec := doRequest(h, http.MethodGet, base+"/hls/seg_00003.ts", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("out of range segment = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodGet, base+"/hls/nope", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown hls resource = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodGet, base+"/stream?remux=1", ""); rec.Code != http.StatusConflict {
		t.Fatalf("remux not ready = %d", rec.Code)
	}
}

func TestBrowseProgressAndLocalFileOps(t *testing.T) {
	s, db := newTestServer(t)
	root := t.TempDir()
	s.dataDir = t.TempDir()
	imgDir := filepath.Join(s.dataDir, "images")
	if err := os.MkdirAll(imgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(imgDir, "x.jpg"), []byte("JPEGDATA"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := "2026-12-24T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_path, created_at) VALUES ('mv', 'movie', 'local', ?, ?)`, root, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	wRes, err := db.Exec(`INSERT INTO work (kind, title, year, created_at, updated_at) VALUES ('movie', 'Fight Club', 1999, ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	workID, _ := wRes.LastInsertId()
	if err := os.WriteFile(filepath.Join(root, "a.mp4"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	fRes, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, container, video_codec, audio_codec, width, bitrate, valid, created_at)
	                      VALUES (?, ?, 'video', 5, 'a.mp4', 'a.mp4', 'matched', 'mp4', 'h264', 'aac', 1920, 4000000, 1, ?)`, libID, workID, now)
	if err != nil {
		t.Fatal(err)
	}
	fid, _ := fRes.LastInsertId()
	imgRes, err := db.Exec(`INSERT INTO image (kind, work_id, path, created_at) VALUES ('poster', ?, 'images/x.jpg', ?)`, workID, now)
	if err != nil {
		t.Fatal(err)
	}
	imgID, _ := imgRes.LastInsertId()
	h := s.routes()

	rec := doRequest(h, http.MethodGet, "/api/works?library="+strconv.FormatInt(libID, 10)+"&q=Fight&sort=title", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"total":1`) || !strings.Contains(rec.Body.String(), `"title":"Fight Club"`) || !strings.Contains(rec.Body.String(), `"poster":"/image/`+strconv.FormatInt(imgID, 10)+`"`) {
		t.Fatalf("works list = %d %.400s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/works?q=nothing", "")
	if !strings.Contains(rec.Body.String(), `"total":0`) {
		t.Fatalf("empty list = %.200s", rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/image/"+strconv.FormatInt(imgID, 10), "")
	if rec.Code != http.StatusOK || rec.Body.String() != "JPEGDATA" || !strings.Contains(rec.Header().Get("Cache-Control"), "max-age") {
		t.Fatalf("image = %d %q", rec.Code, rec.Body.String())
	}
	if rec := doRequest(h, http.MethodGet, "/image/99999", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing image = %d", rec.Code)
	}

	rec = doRequest(h, http.MethodPut, "/api/progress/"+strconv.FormatInt(workID, 10), `{"media_file_id":`+strconv.FormatInt(fid, 10)+`,"position_sec":42,"duration_sec":100}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("put progress = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/continue", "")
	if !strings.Contains(rec.Body.String(), `"position_sec":42`) || !strings.Contains(rec.Body.String(), `"Fight Club"`) {
		t.Fatalf("continue = %.300s", rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/api/works/"+strconv.FormatInt(workID, 10), "")
	if !strings.Contains(rec.Body.String(), `"progress":{"position_sec":42`) {
		t.Fatalf("work detail progress missing: %.400s", rec.Body.String())
	}
	if rec := doRequest(h, http.MethodPost, "/api/files/"+strconv.FormatInt(fid, 10)+"/rename", `{"name":"b.mp4"}`); rec.Code != http.StatusOK {
		t.Fatalf("rename = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "b.mp4")); err != nil {
		t.Fatalf("renamed file missing: %v", err)
	}
	if rec := doRequest(h, http.MethodPost, "/api/files/"+strconv.FormatInt(fid, 10)+"/rename", `{"name":"b.mkv"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("extension change = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodPost, "/api/folders", `{"library_id":`+strconv.FormatInt(libID, 10)+`,"name":"sub"}`); rec.Code != http.StatusOK {
		t.Fatalf("mkdir = %d %s", rec.Code, rec.Body.String())
	}
	if st, err := os.Stat(filepath.Join(root, "sub")); err != nil || !st.IsDir() {
		t.Fatalf("sub dir missing")
	}
	rec = doRequest(h, http.MethodGet, "/api/fs/browse?library_id="+strconv.FormatInt(libID, 10), "")
	if !strings.Contains(rec.Body.String(), `"sub"`) {
		t.Fatalf("fs browse = %.200s", rec.Body.String())
	}
	rec = doRequest(h, http.MethodPost, "/api/files/"+strconv.FormatInt(fid, 10)+"/move", `{"target_library_id":`+strconv.FormatInt(libID, 10)+`,"target_path":"sub"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("move = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "sub", "b.mp4")); err != nil {
		t.Fatalf("moved file missing: %v", err)
	}
	if rec := doRequest(h, http.MethodDelete, "/api/files/"+strconv.FormatInt(fid, 10), ""); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(root, "sub", "b.mp4")); !os.IsNotExist(err) {
		t.Fatalf("deleted file still exists")
	}
	if rec := doRequest(h, http.MethodGet, "/api/files/"+strconv.FormatInt(fid, 10)+"/plan", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("invalid file plan = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodPut, "/api/progress/99999", `{"position_sec":1}`); rec.Code != http.StatusNotFound {
		t.Fatalf("progress unknown work = %d", rec.Code)
	}
}

func TestEnsureTLSAndCAEndpoint(t *testing.T) {
	dir := t.TempDir()
	certFile, keyFile, caFile, err := ensureTLS(dir)
	if err != nil {
		t.Fatalf("ensureTLS: %v", err)
	}
	for _, f := range []string{certFile, keyFile, caFile} {
		if st, err := os.Stat(f); err != nil || st.Size() == 0 {
			t.Fatalf("missing %s", f)
		}
	}
	caPEM, _ := os.ReadFile(caFile)
	blk, _ := pem.Decode(caPEM)
	if blk == nil {
		t.Fatal("bad ca pem")
	}
	caCert, err := x509.ParseCertificate(blk.Bytes)
	if err != nil || !caCert.IsCA {
		t.Fatalf("ca cert: %v", err)
	}
	srvPEM, _ := os.ReadFile(certFile)
	sblk, _ := pem.Decode(srvPEM)
	srvCert, err := x509.ParseCertificate(sblk.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	if err := srvCert.CheckSignatureFrom(caCert); err != nil {
		t.Fatalf("server cert not signed by ca: %v", err)
	}
	foundLocalhost := false
	for _, n := range srvCert.DNSNames {
		if n == "localhost" {
			foundLocalhost = true
		}
	}
	if !foundLocalhost {
		t.Fatalf("SAN missing localhost: %v", srvCert.DNSNames)
	}
	// second call reuses the existing files
	if _, _, _, err := ensureTLS(dir); err != nil {
		t.Fatalf("second ensureTLS: %v", err)
	}

	s, _ := newTestServer(t)
	s.dataDir = dir
	rec := doRequest(s.routes(), http.MethodGet, "/api/tls/ca.crt", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "BEGIN CERTIFICATE") || !strings.Contains(rec.Header().Get("Content-Type"), "x-x509-ca-cert") {
		t.Fatalf("ca endpoint = %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
}

func TestVRPagesAndWebServing(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-24T00:00:00Z"
	libRes, _ := db.Exec(`INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('vr', 'mixed', '115', 'cid-vr', ?)`, now)
	libID, _ := libRes.LastInsertId()
	wRes, err := db.Exec(`INSERT INTO work (kind, title, created_at, updated_at) VALUES ('jav', 'VR Film', ?, ?)`, now, now)
	if err != nil {
		t.Fatal(err)
	}
	workID, _ := wRes.LastInsertId()
	if _, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, size_bytes, relative_path, file_name, match_status, projection, valid, created_at)
	                      VALUES (?, ?, 'video', 1000, 'vr.mp4', 'vr.mp4', 'matched', 'equirect180', 1, ?)`, libID, workID, now); err != nil {
		t.Fatal(err)
	}
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/vr", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "VR Film") || !strings.Contains(rec.Body.String(), "/vr/"+strconv.FormatInt(workID, 10)) {
		t.Fatalf("vr list = %d %.300s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, "/vr/"+strconv.FormatInt(workID, 10), "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `id="player"`) || !strings.Contains(rec.Body.String(), "进入 VR") || !strings.Contains(rec.Body.String(), "equirect180") {
		t.Fatalf("vr detail = %d %.400s", rec.Code, rec.Body.String())
	}
	// No jav_number / year on this work: meta must stay empty (not "0").
	if strings.Contains(rec.Body.String(), `margin-top:8px">0</div>`) {
		t.Fatalf("vr detail meta leaked zero: %.400s", rec.Body.String())
	}
	if rec := doRequest(h, http.MethodGet, "/vr/99999", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("vr missing = %d", rec.Code)
	}
	rec = doRequest(h, http.MethodGet, "/work/42", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `id="root"`) {
		t.Fatalf("spa fallback = %d %.200s", rec.Code, rec.Body.String())
	}
	if rec := doRequest(h, http.MethodGet, "/api/nope", ""); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"error"`) {
		t.Fatalf("api 404 = %d %.200s", rec.Code, rec.Body.String())
	}
}

type fakeFiles115 struct {
	chains map[string]struct {
		name      string
		ancestors []c115.PathNode
	}
	movedFID    string
	movedTo     string
	movedFIDs   []string
	deletedFIDs []string
	deleteP     string
	renamedFID  string
	renamedTo   string
	opErr       error
	// dirs, when set, is served page by page like 115's paginated listing.
	dirs []c115.Entry
}

func (f *fakeFiles115) ListDir(ctx context.Context, cid string, offset, limit int) ([]c115.Entry, int, error) {
	total := len(f.dirs)
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return f.dirs[offset:end], total, nil
}
func (f *fakeFiles115) ListAllDir(ctx context.Context, cid string) ([]c115.Entry, error) {
	if f.opErr != nil {
		return nil, f.opErr
	}
	all, _, err := f.ListDir(ctx, cid, 0, 1<<30)
	return all, err
}
func (f *fakeFiles115) Move(ctx context.Context, fids []string, parentCID string) error {
	if f.opErr != nil {
		return f.opErr
	}
	if len(fids) > 0 {
		f.movedFID = fids[0]
	}
	f.movedFIDs = append([]string(nil), fids...)
	f.movedTo = parentCID
	return nil
}
func (f *fakeFiles115) Delete(ctx context.Context, fids []string, parentCID string) error {
	if f.opErr != nil {
		return f.opErr
	}
	f.deletedFIDs = append([]string(nil), fids...)
	f.deleteP = parentCID
	return nil
}
func (f *fakeFiles115) Rename(ctx context.Context, fid, newName string) error {
	if f.opErr != nil {
		return f.opErr
	}
	f.renamedFID = fid
	f.renamedTo = newName
	return nil
}
func (f *fakeFiles115) Mkdir(ctx context.Context, parentCID, name string) (string, error) {
	return "newcid", nil
}
func (f *fakeFiles115) CategoryPath(ctx context.Context, cid string) (string, []c115.PathNode, error) {
	c, ok := f.chains[cid]
	if !ok || c.name == "" {
		return "", nil, errors.New("not found")
	}
	return c.name, c.ancestors, nil
}

func TestWriteOriginGuardAndPlaybackCORS(t *testing.T) {
	s, _ := newTestServer(t)
	h := s.routes()
	send := func(method, path, origin, sfs string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader("{}"))
		req.Host = "vela.local:7788"
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if sfs != "" {
			req.Header.Set("Sec-Fetch-Site", sfs)
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}
	if rr := send(http.MethodPost, "/api/libraries/1/scan", "http://evil.example", "cross-site"); rr.Code != http.StatusForbidden {
		t.Fatalf("cross-site origin = %d %s", rr.Code, rr.Body.String())
	}
	if rr := send(http.MethodDelete, "/api/files/1", "", "cross-site"); rr.Code != http.StatusForbidden {
		t.Fatalf("cross-site sec-fetch-site = %d", rr.Code)
	}
	if rr := send(http.MethodPut, "/api/progress/1", "http://evil.example", ""); rr.Code != http.StatusForbidden {
		t.Fatalf("evil origin without sfs = %d", rr.Code)
	}
	// curl / native clients (no Origin, no Sec-Fetch-Site) reach the handler (library missing -> 404).
	if rr := send(http.MethodPost, "/api/libraries/1/scan", "", ""); rr.Code == http.StatusForbidden {
		t.Fatalf("headerless write blocked: %d", rr.Code)
	}
	// same-origin browser write passes the guard.
	if rr := send(http.MethodPost, "/api/libraries/1/scan", "http://vela.local:7788", "same-origin"); rr.Code == http.StatusForbidden {
		t.Fatalf("same-origin write blocked: %d", rr.Code)
	}
	// reads are not guarded
	if rr := send(http.MethodGet, "/api/libraries", "http://evil.example", "cross-site"); rr.Code != http.StatusOK {
		t.Fatalf("cross-site read = %d", rr.Code)
	}

	opt := httptest.NewRequest(http.MethodOptions, "/api/files/1/plan", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, opt)
	if rr.Code != http.StatusNoContent || rr.Header().Get("Access-Control-Allow-Origin") != "*" || !strings.Contains(rr.Header().Get("Access-Control-Allow-Headers"), "Range") {
		t.Fatalf("options preflight = %d %v", rr.Code, rr.Header())
	}
	rec := doRequest(h, http.MethodGet, "/api/files/1/plan", "")
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" || !strings.Contains(rec.Header().Get("Access-Control-Expose-Headers"), "Content-Range") {
		t.Fatalf("plan cors headers = %v", rec.Header())
	}
}

func Test115BrowseReadsEveryPage(t *testing.T) {
	s, _ := newTestServer(t)
	dirs := make([]c115.Entry, 0, 300)
	for i := 0; i < 299; i++ {
		dirs = append(dirs, c115.Entry{ID: "cid-" + strconv.Itoa(i), Name: "folder-" + strconv.Itoa(i), IsDir: true})
	}
	dirs = append(dirs, c115.Entry{ID: "fid-1", Name: "video.mp4"})
	s.fs = &fakeFiles115{dirs: dirs}
	h := s.routes()
	rec := doRequest(h, http.MethodGet, "/api/115/browse?cid=root", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("browse = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Dirs []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"dirs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("browse json: %v", err)
	}
	if len(out.Dirs) != 299 {
		t.Fatalf("browse returned %d dirs, want 299 (paging cuts big folders)", len(out.Dirs))
	}
	seen := map[string]bool{}
	for _, d := range out.Dirs {
		seen[d.Name] = true
	}
	if !seen["folder-298"] || seen["video.mp4"] {
		t.Fatalf("browse content wrong: last=%v file=%v", seen["folder-298"], seen["video.mp4"])
	}
}

func TestMove115RelativePath(t *testing.T) {
	s, db := newTestServer(t)
	s.fs = &fakeFiles115{chains: map[string]struct {
		name      string
		ancestors []c115.PathNode
	}{
		"libcid": {name: "J", ancestors: []c115.PathNode{{ID: "0", Name: "115Root"}}},
		"subcid": {name: "动作", ancestors: []c115.PathNode{{ID: "0", Name: "115Root"}, {ID: "libcid", Name: "J"}}},
		"deep":   {name: "2025", ancestors: []c115.PathNode{{ID: "0", Name: "115Root"}, {ID: "libcid", Name: "J"}, {ID: "subcid", Name: "动作"}}},
	}}
	now := "2026-12-24T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('J', 'jav', '115', 'libcid', ?)`, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	wRes, _ := db.Exec(`INSERT INTO work (kind, title, jav_number, created_at, updated_at) VALUES ('jav', 'X', 'SSIS-589', ?, ?)`, now, now)
	workID, _ := wRes.LastInsertId()
	fRes, err := db.Exec(`INSERT INTO media_file (library_id, work_id, file_kind, cid, pickcode, parent_cid, size_bytes, relative_path, file_name, match_status, valid, created_at)
	                      VALUES (?, ?, 'video', 'fid1', 'pc1', 'oldcid', 100, 'old/x.mp4', 'x.mp4', 'matched', 1, ?)`, libID, workID, now)
	if err != nil {
		t.Fatal(err)
	}
	fid, _ := fRes.LastInsertId()
	h := s.routes()

	rec := doRequest(h, http.MethodPost, "/api/files/"+strconv.FormatInt(fid, 10)+"/move", `{"target_cid":"subcid"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"relative_path":"动作/x.mp4"`) {
		t.Fatalf("move to subcid = %d %s", rec.Code, rec.Body.String())
	}
	fake := s.fs.(*fakeFiles115)
	if fake.movedFID != "fid1" || fake.movedTo != "subcid" {
		t.Fatalf("move call = %q -> %q", fake.movedFID, fake.movedTo)
	}
	var rel, parent string
	if err := db.QueryRow(`SELECT relative_path, parent_cid FROM media_file WHERE id = ?`, fid).Scan(&rel, &parent); err != nil {
		t.Fatal(err)
	}
	if rel != "动作/x.mp4" || parent != "subcid" {
		t.Fatalf("db after move = %q %q", rel, parent)
	}
	rec = doRequest(h, http.MethodPost, "/api/files/"+strconv.FormatInt(fid, 10)+"/move", `{"target_cid":"deep"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"relative_path":"动作/2025/x.mp4"`) {
		t.Fatalf("move to deep = %d %s", rec.Code, rec.Body.String())
	}
	// moving to the library root (empty target cid uses root_cid) -> bare file name
	rec = doRequest(h, http.MethodPost, "/api/files/"+strconv.FormatInt(fid, 10)+"/move", `{}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"relative_path":"x.mp4"`) || fake.movedTo != "libcid" {
		t.Fatalf("move to root = %d %s (%q)", rec.Code, rec.Body.String(), fake.movedTo)
	}
	// unknown chain falls back to the bare file name
	rec = doRequest(h, http.MethodPost, "/api/files/"+strconv.FormatInt(fid, 10)+"/move", `{"target_cid":"weird"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"relative_path":"x.mp4"`) {
		t.Fatalf("unknown chain = %d %s", rec.Code, rec.Body.String())
	}
}

func TestPlaybackCachePruneAndClamps(t *testing.T) {
	if clampMaxWidth(-1) != 0 || clampMaxWidth(99999) != maxHLSSegmentWidth {
		t.Fatalf("width clamp")
	}
	if clampMaxBitrate(-5) != 0 || clampMaxBitrate(1<<40) != maxHLSSegmentBitrate {
		t.Fatalf("bitrate clamp")
	}
	dir := t.TempDir()
	remux := filepath.Join(dir, "cache", "remux")
	if err := os.MkdirAll(remux, 0o755); err != nil {
		t.Fatal(err)
	}
	mk := func(name string, size int, age time.Duration) {
		p := filepath.Join(remux, name)
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
		tm := time.Now().Add(-age)
		_ = os.Chtimes(p, tm, tm)
	}
	mk("old.bin", 100, 3*time.Hour)
	mk("mid.bin", 100, 2*time.Hour)
	mk("new.bin", 100, time.Hour)
	cachePruneMu.Lock()
	cachePruneSeen = time.Time{}
	cachePruneMu.Unlock()
	prunePlaybackCache(dir, 150)
	if _, err := os.Stat(filepath.Join(remux, "old.bin")); !os.IsNotExist(err) {
		t.Fatalf("oldest cache file not evicted")
	}
	if _, err := os.Stat(filepath.Join(remux, "mid.bin")); !os.IsNotExist(err) {
		t.Fatalf("second oldest cache file not evicted")
	}
	if _, err := os.Stat(filepath.Join(remux, "new.bin")); err != nil {
		t.Fatalf("newest cache file was removed: %v", err)
	}
}
