package c115

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultQRLoginApp is the client type bound when a QR code is confirmed.
// alipaymini is used instead of "web" because a web login would be signed out
// whenever the user logs into 115.com in a browser, and web is most prone to
// the "IP login anomaly" lockout.
const DefaultQRLoginApp = "alipaymini"

// QRSession is a pending 115 QR-code login.
type QRSession struct {
	UID    string
	Time   int64
	Sign   string
	QRCode string // content to render as a QR code
}

// QRStatus values returned by Poll.
type QRStatus int

const (
	QRWaiting  QRStatus = 0
	QRScanned  QRStatus = 1
	QRAllowed  QRStatus = 2
	QRExpired  QRStatus = -1
	QRCanceled QRStatus = -2
)

// QRLogin drives the 115 QR-code login flow. It does not hold any cookie.
type QRLogin struct {
	hc   *http.Client
	ua   string
	app  string
	base string
}

// NewQRLogin returns a QR login helper bound to DefaultQRLoginApp.
func NewQRLogin() *QRLogin {
	return NewQRLoginApp(DefaultQRLoginApp)
}

// NewQRLoginApp returns a QR login helper that binds the session to one 115
// client channel (app), e.g. "alipaymini", "wechatmini", "tv". 115 keeps at
// most one active session per channel: signing in on channel X signs out the
// previous X session (other channels are unaffected), so two Vela instances
// sharing one 115 account must use different apps.
func NewQRLoginApp(app string) *QRLogin {
	if app = strings.TrimSpace(app); app == "" {
		app = DefaultQRLoginApp
	}
	return &QRLogin{
		hc:   &http.Client{Timeout: 45 * time.Second},
		ua:   defaultUserAgent,
		app:  app,
		base: "https://qrcodeapi.115.com",
	}
}

func (q *QRLogin) do(ctx context.Context, method, u string, params, form url.Values) (map[string]any, error) {
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, newError(KindRequest, err.Error())
	}
	req.Header.Set("User-Agent", q.ua)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := q.hc.Do(req)
	if err != nil {
		return nil, newError(KindRequest, "115 QR login request failed: "+err.Error())
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, newError(KindRequest, "115 QR login response read failed")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusMethodNotAllowed {
			return nil, &Error{Kind: KindRisk, Msg: "115 QR login risk control (HTTP 405)", RetryAfter: riskBackoff}
		}
		return nil, newError(KindRequest, "115 QR login request failed (HTTP "+strconv.Itoa(resp.StatusCode)+")")
	}
	payload, err := decodeJSONObject(raw)
	if err != nil {
		return nil, err
	}
	if st, ok := payload["state"]; ok && !truthy(st) {
		return nil, errorFromPayload(payload, u)
	}
	return payload, nil
}

// Start requests a fresh QR-code login session.
func (q *QRLogin) Start(ctx context.Context) (*QRSession, error) {
	payload, err := q.do(ctx, http.MethodGet, q.base+"/api/1.0/web/1.0/token/", nil, nil)
	if err != nil {
		return nil, err
	}
	data, ok := payload["data"].(map[string]any)
	if !ok {
		return nil, newError(KindRequest, "115 QR token response missing data")
	}
	s := &QRSession{
		UID:    asString(data["uid"]),
		Time:   asInt64(data["time"]),
		Sign:   asString(data["sign"]),
		QRCode: asString(data["qrcode"]),
	}
	if s.UID == "" || s.Sign == "" {
		return nil, newError(KindRequest, "115 QR token response incomplete")
	}
	if s.QRCode == "" {
		s.QRCode = "https://115.com/scan/dg-" + s.UID
	}
	return s, nil
}

// Poll checks the QR session status. One call may block for ~30s (long poll).
func (q *QRLogin) Poll(ctx context.Context, s *QRSession) (QRStatus, string, error) {
	params := url.Values{
		"uid":  {s.UID},
		"time": {strconv.FormatInt(s.Time, 10)},
		"sign": {s.Sign},
		"_":    {strconv.FormatInt(time.Now().UnixMilli(), 10)},
	}
	payload, err := q.do(ctx, http.MethodGet, q.base+"/get/status/", params, nil)
	if err != nil {
		return QRWaiting, "", err
	}
	data, ok := payload["data"].(map[string]any)
	if !ok {
		// Long-poll timeout can return without data; treat as still waiting.
		return QRWaiting, "", nil
	}
	msg := asString(data["msg"])
	if raw, exists := data["status"]; exists {
		return QRStatus(asInt(raw)), msg, nil
	}
	// Missing status on a long-poll timeout means still waiting.
	return QRWaiting, msg, nil
}

// Login exchanges an allowed QR session for a cookie string.
func (q *QRLogin) Login(ctx context.Context, s *QRSession) (string, error) {
	form := url.Values{"account": {s.UID}}
	payload, err := q.do(ctx, http.MethodPost, q.base+"/app/1.0/"+q.app+"/1.0/login/qrcode/", nil, form)
	if err != nil {
		return "", err
	}
	data, ok := payload["data"].(map[string]any)
	if !ok {
		return "", newError(KindRequest, "115 QR login response missing data")
	}
	rawCookie, ok := data["cookie"].(map[string]any)
	if !ok {
		return "", newError(KindRequest, "115 QR login response missing cookie")
	}
	parts := make([]string, 0, 4)
	for _, key := range []string{"UID", "CID", "SEID", "KID"} {
		if v := asString(rawCookie[key]); v != "" {
			parts = append(parts, key+"="+v)
		}
	}
	if len(parts) == 0 {
		return "", newError(KindRequest, "115 QR login returned an empty cookie")
	}
	return strings.Join(parts, "; "), nil
}

// ImagePNG downloads the official QR code PNG for a session.
func (q *QRLogin) ImagePNG(ctx context.Context, s *QRSession) ([]byte, error) {
	u := q.base + "/api/1.0/web/1.0/qrcode?" + url.Values{"uid": {s.UID}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, newError(KindRequest, err.Error())
	}
	req.Header.Set("User-Agent", q.ua)
	resp, err := q.hc.Do(req)
	if err != nil {
		return nil, newError(KindRequest, "115 QR image request failed: "+err.Error())
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, newError(KindRequest, "115 QR image request failed (HTTP "+strconv.Itoa(resp.StatusCode)+")")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, newError(KindRequest, "115 QR image read failed")
	}
	var probe json.RawMessage
	if json.Unmarshal(raw, &probe) == nil {
		return nil, newError(KindRequest, "115 QR image endpoint returned JSON instead of an image")
	}
	if len(raw) < 8 || !bytes.HasPrefix(raw, []byte("\x89PNG")) {
		return nil, newError(KindRequest, "115 QR image is not a PNG")
	}
	return raw, nil
}
