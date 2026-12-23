package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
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
