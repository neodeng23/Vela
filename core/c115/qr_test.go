package c115

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func newTestQR(t *testing.T, h http.HandlerFunc) *QRLogin {
	t.Helper()
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	q := NewQRLogin()
	q.base = ts.URL
	q.hc.Timeout = 2 * time.Second
	return q
}

func TestQRStartPollLoginAndImage(t *testing.T) {
	var loginAccount string
	q := newTestQR(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/1.0/web/1.0/token/":
			writeJSON(w, map[string]any{"state": true, "data": map[string]any{
				"uid": "u1", "time": 1700000000, "sign": "sg", "qrcode": "https://115.com/scan/dg-u1",
			}})
		case "/get/status/":
			qv := r.URL.Query()
			if qv.Get("uid") != "u1" || qv.Get("time") != "1700000000" || qv.Get("sign") != "sg" {
				t.Errorf("status query = %v", qv)
			}
			writeJSON(w, map[string]any{"state": true, "data": map[string]any{"status": 1, "msg": "已扫码"}})
		case "/app/1.0/alipaymini/1.0/login/qrcode/":
			if r.Method != http.MethodPost {
				t.Errorf("login method = %s", r.Method)
			}
			_ = r.ParseForm()
			loginAccount = r.PostForm.Get("account")
			writeJSON(w, map[string]any{"state": true, "data": map[string]any{"cookie": map[string]any{
				"UID": "123_R1_x", "CID": "C", "SEID": "S", "KID": "K", "acw_tc": "A",
			}}})
		case "/api/1.0/web/1.0/qrcode":
			if r.URL.Query().Get("uid") != "u1" {
				t.Errorf("qrcode uid = %s", r.URL.Query().Get("uid"))
			}
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\nfake"))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	ctx := context.Background()
	s, err := q.Start(ctx)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if s.UID != "u1" || s.Time != 1700000000 || s.Sign != "sg" || s.QRCode != "https://115.com/scan/dg-u1" {
		t.Fatalf("session = %+v", s)
	}
	st, msg, err := q.Poll(ctx, s)
	if err != nil || st != QRScanned || msg != "已扫码" {
		t.Fatalf("Poll = %v %q %v", st, msg, err)
	}
	ck, err := q.Login(ctx, s)
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if ck != "UID=123_R1_x; CID=C; SEID=S; KID=K" {
		t.Fatalf("cookie = %q", ck)
	}
	if loginAccount != "u1" {
		t.Fatalf("login account = %q", loginAccount)
	}
	png, err := q.ImagePNG(ctx, s)
	if err != nil || len(png) < 8 || string(png[:4]) != "\x89PNG" {
		t.Fatalf("ImagePNG = %d bytes, %v", len(png), err)
	}
}

func TestQRPollWaitingAndExpired(t *testing.T) {
	q := newTestQR(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"state": true}) // long-poll timeout shape
	})
	st, _, err := q.Poll(context.Background(), &QRSession{UID: "u", Time: 1, Sign: "s"})
	if err != nil || st != QRWaiting {
		t.Fatalf("timeout poll = %v, %v", st, err)
	}

	q2 := newTestQR(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"state": true, "data": map[string]any{"status": -1, "msg": "已过期"}})
	})
	st2, msg, err := q2.Poll(context.Background(), &QRSession{UID: "u", Time: 1, Sign: "s"})
	if err != nil || st2 != QRExpired || msg != "已过期" {
		t.Fatalf("expired poll = %v %q %v", st2, msg, err)
	}
}

func TestQRImageRejectsNonPNG(t *testing.T) {
	q := newTestQR(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"state": false, "message": "bad"})
	})
	if _, err := q.ImagePNG(context.Background(), &QRSession{UID: "u"}); err == nil {
		t.Fatal("JSON response should not be accepted as an image")
	}
}

func TestQRRiskControlMapping(t *testing.T) {
	q := newTestQR(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusMethodNotAllowed)
	})
	if _, err := q.Start(context.Background()); !IsKind(err, KindRisk) {
		t.Fatalf("HTTP 405 should map to risk_control, got %v", err)
	}
}
