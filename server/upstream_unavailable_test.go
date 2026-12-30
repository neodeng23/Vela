package main

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/neodeng23/Vela/core/c115"
)

// fakeDirect115 is a stand-in for the playback 115 client (directURLer): the
// server only needs DirectURL / InvalidateDirect from it.
type fakeDirect115 struct {
	err   error
	url   string
	calls int
}

func (f *fakeDirect115) DirectURL(ctx context.Context, pickcode string) (*c115.DirectURL, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return &c115.DirectURL{Pickcode: pickcode, URL: f.url, UserAgent: "test"}, nil
}

func (f *fakeDirect115) InvalidateDirect(pickcode string) {}

// TestPlanAndStreamUpstreamUnavailable covers the "115 服务异常" (errno 590031)
// playback failure contract: /plan and /stream answer 503 + code
// 115_unavailable for transient 115 errors (so clients pop the retry dialog
// and auto-retry), 502 for non-transient ones, and recover once 115 answers.
func TestPlanAndStreamUpstreamUnavailable(t *testing.T) {
	s, db := newTestServer(t)
	now := "2026-12-31T00:00:00Z"
	libRes, err := db.Exec(`INSERT INTO library (name, kind, source, root_cid, created_at) VALUES ('剧集', 'series', '115', 'rootcid', ?)`, now)
	if err != nil {
		t.Fatal(err)
	}
	libID, _ := libRes.LastInsertId()
	fRes, err := db.Exec(`INSERT INTO media_file (library_id, file_kind, cid, pickcode, parent_cid, size_bytes, relative_path, file_name, match_status, valid, created_at)
	                      VALUES (?, 'video', 'fid1', 'pc1', 'pcid', 100, 'x/e1.mkv', 'e1.mkv', 'matched', 1, ?)`, libID, now)
	if err != nil {
		t.Fatal(err)
	}
	fid, _ := fRes.LastInsertId()
	fake := &fakeDirect115{err: &c115.Error{Kind: c115.KindRequest, Errno: 590031, Msg: "服务异常"}}
	s.play = fake
	h := s.routes()
	base := "/api/files/" + strconv.FormatInt(fid, 10)

	rec := doRequest(h, http.MethodGet, base+"/plan?native=1", "")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"code":"115_unavailable"`) {
		t.Fatalf("transient plan = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, base+"/stream", "")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"code":"115_unavailable"`) {
		t.Fatalf("transient stream = %d %s", rec.Code, rec.Body.String())
	}
	if !s.upstreamFailureRecent(fid) {
		t.Fatal("transient failure was not recorded for HLS classification")
	}

	// 115 answers again: the same plan now succeeds (cache/recovery path).
	fake.err = nil
	fake.url = "http://127.0.0.1:1/unused"
	rec = doRequest(h, http.MethodGet, base+"/plan?native=1", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"level":1`) {
		t.Fatalf("recovered plan = %d %s", rec.Code, rec.Body.String())
	}

	// Auth failures are not "retry later" -> keep 502.
	fake.err = &c115.Error{Kind: c115.KindAuth, Errno: 99, Msg: "please login"}
	rec = doRequest(h, http.MethodGet, base+"/plan?native=1", "")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("auth plan = %d %s", rec.Code, rec.Body.String())
	}
	rec = doRequest(h, http.MethodGet, base+"/stream", "")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("auth stream = %d %s", rec.Code, rec.Body.String())
	}
}

// TestUpstreamFailureTTL checks the HLS classification window expires.
func TestUpstreamFailureTTL(t *testing.T) {
	s := newServer(nil, nil)
	if s.upstreamFailureRecent(1) {
		t.Fatal("no failure recorded yet")
	}
	s.noteUpstreamFailure(1)
	if !s.upstreamFailureRecent(1) {
		t.Fatal("recent failure not reported")
	}
	if s.upstreamFailureRecent(2) {
		t.Fatal("failure leaked to another file")
	}
	s.upstreamMu.Lock()
	s.upstreamErrAt[1] = time.Now().Add(-upstreamFailureTTL - time.Second)
	s.upstreamMu.Unlock()
	if s.upstreamFailureRecent(1) {
		t.Fatal("expired failure still reported")
	}
}
