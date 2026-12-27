package main

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/neodeng23/Vela/core/c115"
)

func Test115FileOpsUnconfigured(t *testing.T) {
	s, _ := newTestServer(t)
	h := s.routes()
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/115/files?cid=1", ""},
		{http.MethodPost, "/api/115/files/rename", `{"fid":"f1","name":"a.mp4"}`},
		{http.MethodPost, "/api/115/files/delete", `{"fids":["f1"],"parent_cid":"1"}`},
		{http.MethodPost, "/api/115/files/move", `{"fids":["f1"],"target_cid":"2"}`},
	} {
		rec := doRequest(h, c.method, c.path, c.body)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s %s unconfigured = %d", c.method, c.path, rec.Code)
		}
	}
}

func Test115FilesListIncludesFilesAndDirs(t *testing.T) {
	s, _ := newTestServer(t)
	s.fs = &fakeFiles115{dirs: []c115.Entry{
		{ID: "cid-1", Name: "子目录", IsDir: true},
		{ID: "fid-1", Name: "ABP-123.mp4", Size: 12345, Pickcode: "p1"},
	}}
	rec := doRequest(s.routes(), http.MethodGet, "/api/115/files?cid=root1", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		CID   string     `json:"cid"`
		Items []v115Item `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("json: %v", err)
	}
	if out.CID != "root1" || len(out.Items) != 2 {
		t.Fatalf("out = %+v", out)
	}
	if out.Items[0].ID != "cid-1" || !out.Items[0].IsDir {
		t.Fatalf("dir item = %+v", out.Items[0])
	}
	if out.Items[1].ID != "fid-1" || out.Items[1].IsDir || out.Items[1].Size != 12345 || out.Items[1].Pickcode != "p1" || out.Items[1].Name != "ABP-123.mp4" {
		t.Fatalf("file item = %+v", out.Items[1])
	}
}

func Test115FilesRenameDeleteMove(t *testing.T) {
	s, _ := newTestServer(t)
	ff := &fakeFiles115{}
	s.fs = ff
	h := s.routes()

	rec := doRequest(h, http.MethodPost, "/api/115/files/rename", `{"fid":"f1","name":"new-name.mp4"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("rename = %d %s", rec.Code, rec.Body.String())
	}
	if ff.renamedFID != "f1" || ff.renamedTo != "new-name.mp4" {
		t.Fatalf("rename called with %q %q", ff.renamedFID, ff.renamedTo)
	}

	rec = doRequest(h, http.MethodPost, "/api/115/files/delete", `{"fids":["f1","f2"],"parent_cid":"pc1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if len(ff.deletedFIDs) != 2 || ff.deletedFIDs[0] != "f1" || ff.deleteP != "pc1" {
		t.Fatalf("delete called with %v parent %q", ff.deletedFIDs, ff.deleteP)
	}

	rec = doRequest(h, http.MethodPost, "/api/115/files/move", `{"fids":["f1","f2","f3"],"target_cid":"tc1"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("move = %d %s", rec.Code, rec.Body.String())
	}
	if len(ff.movedFIDs) != 3 || ff.movedTo != "tc1" {
		t.Fatalf("move called with %v -> %q", ff.movedFIDs, ff.movedTo)
	}
}

func Test115FilesValidation(t *testing.T) {
	s, _ := newTestServer(t)
	s.fs = &fakeFiles115{}
	h := s.routes()
	cases := []struct{ path, body string }{
		{"/api/115/files/rename", `{"fid":"f1","name":""}`},
		{"/api/115/files/rename", `{"fid":"f1","name":"a/b.mp4"}`},
		{"/api/115/files/rename", `{"fid":"","name":"a.mp4"}`},
		{"/api/115/files/delete", `{"fids":[],"parent_cid":"1"}`},
		{"/api/115/files/delete", `{"fids":["f1"]}`},
		{"/api/115/files/move", `{"fids":[],"target_cid":"2"}`},
		{"/api/115/files/move", `{"fids":["f1"],"target_cid":""}`},
		{"/api/115/files/rename", `not-json`},
	}
	for _, c := range cases {
		rec := doRequest(h, http.MethodPost, c.path, c.body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s %s = %d, want 400", c.path, c.body, rec.Code)
		}
	}
}

func Test115FilesPassesThroughClientErrors(t *testing.T) {
	s, _ := newTestServer(t)
	s.fs = &fakeFiles115{opErr: &c115.Error{Kind: c115.KindRisk, Msg: "rate limited"}}
	h := s.routes()
	if rec := doRequest(h, http.MethodGet, "/api/115/files?cid=1", ""); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("list risk = %d", rec.Code)
	}
	if rec := doRequest(h, http.MethodPost, "/api/115/files/delete", `{"fids":["f1"],"parent_cid":"1"}`); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("delete risk = %d", rec.Code)
	}
	s.fs = &fakeFiles115{opErr: &c115.Error{Kind: c115.KindAuth, Msg: "auth expired"}}
	if rec := doRequest(h, http.MethodPost, "/api/115/files/move", `{"fids":["f1"],"target_cid":"2"}`); rec.Code != http.StatusBadGateway {
		t.Fatalf("move auth = %d", rec.Code)
	}
}
