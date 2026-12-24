package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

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

	// HEVC 10-bit decodable + incompatible audio (DTS) -> level 2 remux; in the
	// test server there is no data dir, so it falls back to HLS.
	rec := doRequest(h, http.MethodGet, base+"/plan?decode=hevc,hevc10", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"level":2`) || !strings.Contains(rec.Body.String(), `"protocol":"hls"`) {
		t.Fatalf("level2 fallback plan = %d %s", rec.Code, rec.Body.String())
	}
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
