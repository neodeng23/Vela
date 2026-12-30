package c115

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNewRejectsInvalidCookie(t *testing.T) {
	if _, err := New(""); !IsKind(err, KindAuth) {
		t.Fatalf("empty cookie: want auth error, got %v", err)
	}
	if _, err := New("UID=not-a-uid; CID=x"); !IsKind(err, KindAuth) {
		t.Fatalf("bad UID: want auth error, got %v", err)
	}
}

func TestNewKeepsOnlyEssentialCookies(t *testing.T) {
	c, err := New("UID=12345_R1_abc; CID=c1; SEID=s1; KID=k1; acw_tc=a1; OTHER=dropme")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c.UserID() != "12345" {
		t.Fatalf("UserID = %q", c.UserID())
	}
	got := c.Cookies()
	if _, ok := got["OTHER"]; ok {
		t.Fatalf("non-essential cookie kept: %v", got)
	}
	for _, k := range []string{"UID", "CID", "SEID", "KID", "acw_tc"} {
		if got[k] == "" {
			t.Fatalf("missing essential cookie %s", k)
		}
	}
	if !strings.Contains(c.CookieString(), "UID=12345_R1_abc") {
		t.Fatalf("CookieString = %q", c.CookieString())
	}
}

func TestListDirAndHeaders(t *testing.T) {
	var gotQuery map[string][]string
	var gotCookie, gotUA string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/files" {
			t.Errorf("path = %s", r.URL.Path)
		}
		gotQuery = r.URL.Query()
		gotCookie = r.Header.Get("Cookie")
		gotUA = r.Header.Get("User-Agent")
		writeJSON(w, map[string]any{
			"state": true,
			"count": 2,
			"cid":   "100",
			"data": []any{
				map[string]any{"cid": "200", "pid": "100", "n": "movies", "te": 1700000000},
				map[string]any{"fid": "300", "cid": "100", "n": "a.mp4", "s": 1234, "sha": "ABCDEF", "pc": "pc123", "te": 1700000001, "iv": 1},
			},
		})
	})
	entries, total, err := c.ListDir(context.Background(), "100", 0, 50)
	if err != nil {
		t.Fatalf("ListDir: %v", err)
	}
	if total != 2 || len(entries) != 2 {
		t.Fatalf("total=%d len=%d", total, len(entries))
	}
	if gotQuery["cid"][0] != "100" || gotQuery["offset"][0] != "0" || gotQuery["limit"][0] != "50" || gotQuery["show_dir"][0] != "1" || gotQuery["aid"][0] != "1" {
		t.Fatalf("query = %v", gotQuery)
	}
	if !strings.Contains(gotCookie, "UID=12345_R1_abc") || gotUA == "" {
		t.Fatalf("cookie=%q ua=%q", gotCookie, gotUA)
	}
	dir := entries[0]
	if !dir.IsDir || dir.ID != "200" || dir.ParentID != "100" || dir.Name != "movies" {
		t.Fatalf("dir entry = %+v", dir)
	}
	file := entries[1]
	if file.IsDir || file.ID != "300" || file.ParentID != "100" || file.Name != "a.mp4" || file.Size != 1234 || file.SHA1 != "ABCDEF" || file.Pickcode != "pc123" || file.ModifiedAt != 1700000001 || !file.IsVideo {
		t.Fatalf("file entry = %+v", file)
	}
}

func TestListDirRejectsCIDMismatch(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"state": true, "count": 0, "cid": "999", "data": []any{}})
	})
	_, _, err := c.ListDir(context.Background(), "100", 0, 50)
	if !IsKind(err, KindNotFound) {
		t.Fatalf("want not_found, got %v", err)
	}
}

func TestListDirRejectsIncompletePage(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"state": true, "count": 10, "cid": "100", "data": []any{}})
	})
	_, _, err := c.ListDir(context.Background(), "100", 0, 50)
	if err == nil || !IsKind(err, KindRequest) {
		t.Fatalf("want request error, got %v", err)
	}
}

func TestListAllDirPaging(t *testing.T) {
	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Query().Get("offset") {
		case "0":
			writeJSON(w, map[string]any{"state": true, "count": 3, "cid": "100", "data": []any{
				map[string]any{"fid": "1", "cid": "100", "n": "1.mp4", "s": 1},
				map[string]any{"fid": "2", "cid": "100", "n": "2.mp4", "s": 2},
			}})
		case "2":
			writeJSON(w, map[string]any{"state": true, "count": 3, "cid": "100", "data": []any{
				map[string]any{"fid": "3", "cid": "100", "n": "3.mp4", "s": 3},
			}})
		default:
			t.Errorf("unexpected offset %s", r.URL.Query().Get("offset"))
		}
	})
	all, err := c.ListAllDir(context.Background(), "100")
	if err != nil {
		t.Fatalf("ListAllDir: %v", err)
	}
	if len(all) != 3 || all[2].ID != "3" || calls.Load() != 2 {
		t.Fatalf("len=%d calls=%d", len(all), calls.Load())
	}
}

func TestWalkFiles(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("show_dir") != "0" || q.Get("cur") != "0" || q.Get("o") != "file_name" || q.Get("asc") != "1" {
			t.Errorf("recursive params = %v", q)
		}
		writeJSON(w, map[string]any{"state": true, "count": 3, "cid": "100", "data": []any{
			map[string]any{"cid": "200", "pid": "100", "n": "sub"},
			map[string]any{"fid": "1", "cid": "100", "n": "1.mp4", "s": 1},
			map[string]any{"fid": "2", "cid": "200", "n": "2.mp4", "s": 2},
		}})
	})
	var got []string
	var pages []string
	err := c.WalkFiles(context.Background(), "100", func(e Entry) error {
		if e.IsDir {
			t.Errorf("WalkFiles yielded a dir")
		}
		got = append(got, e.ID)
		return nil
	}, func(offset, total int) {
		pages = append(pages, fmt.Sprintf("%d/%d", offset, total))
	})
	if err != nil {
		t.Fatalf("WalkFiles: %v", err)
	}
	if len(got) != 2 || got[0] != "1" || got[1] != "2" {
		t.Fatalf("got = %v", got)
	}
	if len(pages) != 1 || pages[0] != "3/3" {
		t.Fatalf("walk pages = %v, want [3/3]", pages)
	}
}

func TestGetFileByIDAndPickcode(t *testing.T) {
	var byID, byPC string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/files/get_info" {
			t.Errorf("path = %s", r.URL.Path)
		}
		byID = r.URL.Query().Get("file_id")
		byPC = r.URL.Query().Get("pick_code")
		switch {
		case byID != "":
			writeJSON(w, map[string]any{"state": true, "data": []any{
				map[string]any{"file_id": "555", "cid": "100", "n": "b.mkv", "s": 9, "sha": "SS", "pc": "PP", "te": 1},
			}})
		case byPC != "":
			writeJSON(w, map[string]any{"state": true, "data": []any{
				map[string]any{"fid": "777", "cid": "100", "n": "c.mkv", "s": 8, "pc": byPC},
			}})
		}
	})
	e, err := c.GetFileByID(context.Background(), "555")
	if err != nil {
		t.Fatalf("GetFileByID: %v", err)
	}
	if e.ID != "555" || e.ParentID != "100" || e.Name != "b.mkv" || e.Size != 9 || e.SHA1 != "SS" {
		t.Fatalf("entry = %+v", e)
	}
	e2, err := c.GetFileByPickcode(context.Background(), "pc-9")
	if err != nil {
		t.Fatalf("GetFileByPickcode: %v", err)
	}
	if byPC != "pc-9" || e2.ID != "777" {
		t.Fatalf("entry2 = %+v (pc=%s)", e2, byPC)
	}
}

func TestGetFileInfoNotFound(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"state": true, "data": []any{}})
	})
	if _, err := c.GetFileByID(context.Background(), "404"); !IsKind(err, KindNotFound) {
		t.Fatalf("want not_found, got %v", err)
	}
}

func TestMutations(t *testing.T) {
	var calls []string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("%s method = %s", r.URL.Path, r.Method)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		calls = append(calls, r.URL.Path)
		switch r.URL.Path {
		case "/files/add":
			if r.PostForm.Get("pid") != "100" || r.PostForm.Get("cname") != "New Dir" {
				t.Errorf("add form = %v", r.PostForm)
			}
			writeJSON(w, map[string]any{"state": true, "category_id": "900"})
		case "/files/move":
			if r.PostForm.Get("pid") != "100" || r.PostForm.Get("fid[0]") != "11" || r.PostForm.Get("fid[1]") != "22" {
				t.Errorf("move form = %v", r.PostForm)
			}
			writeJSON(w, map[string]any{"state": true})
		case "/rb/delete":
			if r.PostForm.Get("pid") != "100" || r.PostForm.Get("fid[0]") != "55" {
				t.Errorf("delete form = %v", r.PostForm)
			}
			writeJSON(w, map[string]any{"state": true})
		case "/files/batch_rename":
			if r.PostForm.Get("files_new_name[55]") != "x.mp4" {
				t.Errorf("rename form = %v", r.PostForm)
			}
			writeJSON(w, map[string]any{"state": true})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	ctx := context.Background()
	cid, err := c.Mkdir(ctx, "100", "New Dir")
	if err != nil || cid != "900" {
		t.Fatalf("Mkdir = %q, %v", cid, err)
	}
	if err := c.Move(ctx, []string{"11", "22"}, "100"); err != nil {
		t.Fatalf("Move: %v", err)
	}
	if err := c.Delete(ctx, []string{"55"}, "100"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := c.Rename(ctx, "55", "x.mp4"); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if len(calls) != 4 {
		t.Fatalf("calls = %v", calls)
	}
}

func TestMkdirMissingCID(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"state": true})
	})
	if _, err := c.Mkdir(context.Background(), "100", "dir"); !IsKind(err, KindRequest) {
		t.Fatalf("want request error, got %v", err)
	}
}

func TestPayloadErrorMapping(t *testing.T) {
	cases := []struct {
		name string
		body map[string]any
		kind ErrorKind
	}{
		{"auth", map[string]any{"state": false, "errno": 99, "message": "please login"}, KindAuth},
		{"not_found", map[string]any{"state": false, "errno": 20121, "message": "not found"}, KindNotFound},
		{"duplicate", map[string]any{"state": false, "errno": 20004, "message": "dup"}, KindDuplicate},
		{"pending", map[string]any{"state": false, "errno": 911, "error": "删除[1]操作尚未执行完成"}, KindRequest},
		{"generic", map[string]any{"state": false, "errcode": 500, "msg": "oops"}, KindRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) { writeJSON(w, tc.body) })
			err := c.Move(context.Background(), []string{"1"}, "2")
			if !IsKind(err, tc.kind) {
				t.Fatalf("got %v, want kind %s", err, tc.kind)
			}
		})
	}
}

func TestHTTP401IsAuthError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	err := c.Move(context.Background(), []string{"1"}, "2")
	if !IsKind(err, KindAuth) {
		t.Fatalf("want auth, got %v", err)
	}
}

func TestHTTP405TriggersRiskBackoff(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusMethodNotAllowed)
	})
	err := c.Move(context.Background(), []string{"1"}, "2")
	if !IsKind(err, KindRisk) {
		t.Fatalf("want risk, got %v", err)
	}
	if c.lim.BlockedFor() <= 0 {
		t.Fatalf("limiter not blocked after 405")
	}
	// While blocked, Wait fails fast with KindRisk and no HTTP call is made.
	err = c.Move(context.Background(), []string{"1"}, "2")
	if !IsKind(err, KindRisk) {
		t.Fatalf("want fast-fail risk, got %v", err)
	}
}

func TestGETRetriesOn500(t *testing.T) {
	old := retryBackoff
	retryBackoff = time.Millisecond
	t.Cleanup(func() { retryBackoff = old })

	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{"state": true, "data": []any{map[string]any{"fid": "1", "n": "x"}}})
	})
	_, err := c.GetFileByID(context.Background(), "1")
	if err != nil {
		t.Fatalf("GetFileByID after retries: %v", err)
	}
	if calls.Load() != 3 {
		t.Fatalf("calls = %d", calls.Load())
	}
}

func TestCheckAlive(t *testing.T) {
	var path, rawQuery string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		rawQuery = r.URL.RawQuery
		writeJSON(w, map[string]any{"state": true})
	})
	ok, err := c.CheckAlive(context.Background())
	if err != nil || !ok {
		t.Fatalf("CheckAlive = %v, %v", ok, err)
	}
	if path != "/" || !strings.Contains(rawQuery, "ct=guide") || !strings.Contains(rawQuery, "ac=status") {
		t.Fatalf("probe request = %s?%s", path, rawQuery)
	}

	c2 := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/login", http.StatusFound)
	})
	if ok, err := c2.CheckAlive(context.Background()); err != nil || ok {
		t.Fatalf("redirect CheckAlive = %v, %v", ok, err)
	}

	c3 := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	if ok, err := c3.CheckAlive(context.Background()); err != nil || ok {
		t.Fatalf("401 CheckAlive = %v, %v", ok, err)
	}
}

func TestSpaceUsage(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/space" {
			t.Errorf("path = %s", r.URL.Path)
		}
		writeJSON(w, map[string]any{"state": true, "data": map[string]any{
			"all_total":  map[string]any{"size": 100},
			"all_use":    map[string]any{"size": 40},
			"all_remain": map[string]any{"size": 60},
		}})
	})
	u, err := c.SpaceUsage(context.Background())
	if err != nil {
		t.Fatalf("SpaceUsage: %v", err)
	}
	if u.TotalBytes != 100 || u.UsedBytes != 40 || u.FreeBytes != 60 {
		t.Fatalf("usage = %+v", u)
	}
}

func TestSetCookieMerge(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "KID", Value: "newkid"})
		http.SetCookie(w, &http.Cookie{Name: "IGNORED", Value: "x"})
		writeJSON(w, map[string]any{"state": true, "data": []any{map[string]any{"fid": "1", "n": "x"}}})
	})
	if _, err := c.GetFileByID(context.Background(), "1"); err != nil {
		t.Fatalf("GetFileByID: %v", err)
	}
	got := c.Cookies()
	if got["KID"] != "newkid" {
		t.Fatalf("KID = %q", got["KID"])
	}
	if _, ok := got["IGNORED"]; ok {
		t.Fatalf("non-essential set-cookie merged")
	}
}

func TestWithoutLimiterBypassesPacer(t *testing.T) {
	l := NewLimiter(time.Second, time.Second, 0, 0, 0)
	l.Block(time.Hour)
	cookie := "UID=12345_R1_abc; CID=c1; SEID=s1; KID=k1"
	paced, err := New(cookie, WithLimiter(l))
	if err != nil {
		t.Fatal(err)
	}
	if err := paced.wait(context.Background()); !IsKind(err, KindRisk) {
		t.Fatalf("paced client should be blocked, got %v", err)
	}
	play, err := New(cookie, WithLimiter(l), WithoutLimiter())
	if err != nil {
		t.Fatal(err)
	}
	if err := play.wait(context.Background()); err != nil {
		t.Fatalf("playback client must bypass limiter: %v", err)
	}
}
