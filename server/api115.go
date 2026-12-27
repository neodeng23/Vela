package main

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/neodeng23/Vela/core/c115"
)

type spaceJSON struct {
	Total int64 `json:"total"`
	Used  int64 `json:"used"`
	Free  int64 `json:"free"`
}

type status115Response struct {
	Configured bool       `json:"configured"`
	Alive      bool       `json:"alive"`
	Space      *spaceJSON `json:"space,omitempty"`
	Error      string     `json:"error,omitempty"`
	LoginApp   string     `json:"login_app,omitempty"`
}

func (s *server) handle115Status(w http.ResponseWriter, r *http.Request) {
	cli := s.current115()
	if cli == nil {
		writeJSON(w, http.StatusOK, status115Response{Configured: false, LoginApp: s.loginApp})
		return
	}
	resp := status115Response{Configured: true, LoginApp: s.loginApp}
	alive, err := cli.CheckAlive(r.Context())
	if err != nil {
		resp.Error = err.Error()
		writeJSON(w, http.StatusOK, resp)
		return
	}
	resp.Alive = alive
	if alive {
		usage, err := cli.SpaceUsage(r.Context())
		if err != nil {
			resp.Error = err.Error()
		} else if usage != nil {
			resp.Space = &spaceJSON{Total: usage.TotalBytes, Used: usage.UsedBytes, Free: usage.FreeBytes}
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

const qrSessionTTL = 10 * time.Minute

func (s *server) storeQRSession(sess *c115.QRSession, q qrProvider) {
	s.qrMu.Lock()
	defer s.qrMu.Unlock()
	for uid, item := range s.qrSessions {
		if time.Since(item.createdAt) > qrSessionTTL {
			delete(s.qrSessions, uid)
		}
	}
	s.qrSessions[sess.UID] = &qrSession{session: sess, qr: q, createdAt: time.Now()}
}

func (s *server) dropQRSession(uid string) {
	s.qrMu.Lock()
	delete(s.qrSessions, uid)
	s.qrMu.Unlock()
}

func (s *server) handle115QR(w http.ResponseWriter, r *http.Request) {
	q := s.newQR()
	sess, err := q.Start(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	png, err := q.ImagePNG(r.Context(), sess)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	s.storeQRSession(sess, q)
	writeJSON(w, http.StatusOK, map[string]string{
		"uid":   sess.UID,
		"image": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
	})
}

type qrPollRequest struct {
	UID string `json:"uid"`
}

func (s *server) handle115QRPoll(w http.ResponseWriter, r *http.Request) {
	var req qrPollRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil || req.UID == "" {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	s.qrMu.Lock()
	qs := s.qrSessions[req.UID]
	s.qrMu.Unlock()
	if qs == nil {
		writeError(w, http.StatusNotFound, "qr session not found")
		return
	}

	st, msg, err := qs.qr.Poll(r.Context(), qs.session)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	switch st {
	case c115.QRAllowed:
		cookie, err := qs.qr.Login(r.Context(), qs.session)
		if err != nil {
			writeError(w, http.StatusBadGateway, err.Error())
			return
		}
		if err := s.save115Cookie(r.Context(), cookie); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		s.dropQRSession(req.UID)
		writeJSON(w, http.StatusOK, map[string]string{"status": "allowed"})
	case c115.QRScanned:
		writeJSON(w, http.StatusOK, map[string]string{"status": "scanned", "message": msg})
	case c115.QRExpired:
		s.dropQRSession(req.UID)
		writeJSON(w, http.StatusOK, map[string]string{"status": "expired", "message": msg})
	case c115.QRCanceled:
		s.dropQRSession(req.UID)
		writeJSON(w, http.StatusOK, map[string]string{"status": "canceled", "message": msg})
	default:
		writeJSON(w, http.StatusOK, map[string]string{"status": "waiting"})
	}
}
