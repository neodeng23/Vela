package c115

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func lz4LiteralFrame(data []byte) []byte {
	n := len(data)
	var block []byte
	if n < 15 {
		block = append(block, byte(n<<4))
	} else {
		block = append(block, 0xF0)
		rem := n - 15
		for rem >= 255 {
			block = append(block, 255)
			rem -= 255
		}
		block = append(block, byte(rem))
	}
	block = append(block, data...)
	frame := []byte{byte(len(block)), byte(len(block) >> 8)}
	return append(frame, block...)
}

func uploadResponseBytes(t *testing.T, v map[string]any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return uploadAESEncrypt(lz4LiteralFrame(raw))
}

func parseUploadBody(t *testing.T, r *http.Request) url.Values {
	t.Helper()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatalf("read upload body: %v", err)
	}
	plain, err := uploadAESDecrypt(body)
	if err != nil {
		t.Fatalf("decrypt upload body: %v", err)
	}
	vals, err := url.ParseQuery(string(plain))
	if err != nil {
		t.Fatalf("parse upload body: %v", err)
	}
	return vals
}

const testSHA1 = "0123456789ABCDEF0123456789ABCDEF01234567"

func uploadMetaHandlers(t *testing.T, w http.ResponseWriter, r *http.Request) bool {
	t.Helper()
	switch r.URL.Path {
	case "/app/uploadinfo":
		writeJSON(w, map[string]any{"state": true, "data": map[string]any{"userkey": "uk-1"}})
		return true
	case "/1.0/web/1.0/api/getMultiVer":
		// The app-version lookup is intentionally cookie-less (Python sends
		// headers={"Cookie": ""}); assert the account cookie is not leaked here.
		if ck := r.Header.Get("Cookie"); ck != "" {
			t.Errorf("app version request carried cookie")
		}
		writeJSON(w, map[string]any{"data": map[string]any{"Android": map[string]any{"version_code": "11.0.0.0"}}})
		return true
	}
	return false
}

func TestRapidUploadFlow(t *testing.T) {
	var initCalls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if uploadMetaHandlers(t, w, r) {
			return
		}
		switch r.URL.Path {
		case "/4.0/initupload.php":
			initCalls.Add(1)
			if r.URL.Query().Get("k_ec") == "" {
				t.Error("missing k_ec")
			}
			vals := parseUploadBody(t, r)
			if vals.Get("fileid") != testSHA1 {
				t.Errorf("fileid = %q", vals.Get("fileid"))
			}
			if vals.Get("filename") != "new.mp4" || vals.Get("filesize") != "1234" || vals.Get("target") != "U_1_100" {
				t.Errorf("upload identity fields = %v", vals)
			}
			if vals.Get("userid") != "12345" || vals.Get("userkey") != "uk-1" || vals.Get("appversion") != "11.0.0.0" {
				t.Errorf("upload auth fields = %v", vals)
			}
			if vals.Get("sig") == "" || vals.Get("token") == "" || vals.Get("t") == "" || vals.Get("topupload") != "true" {
				t.Errorf("upload signature fields = %v", vals)
			}
			if vals.Get("sign_key") != "" || vals.Get("sign_val") != "" {
				t.Errorf("unexpected sign fields: %v", vals)
			}
			_, _ = w.Write(uploadResponseBytes(t, map[string]any{"state": true, "status": 2, "statuscode": 0, "pick_code": "newpc"}))
		case "/files/get_info":
			if r.URL.Query().Get("pick_code") != "newpc" {
				t.Errorf("get_info query = %v", r.URL.Query())
			}
			writeJSON(w, map[string]any{"state": true, "data": []any{
				map[string]any{"fid": "newfid", "cid": "100", "n": "new.mp4", "s": 1234, "pc": "newpc", "te": 1},
			}})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	e, err := c.RapidUpload(context.Background(), "new.mp4", 1234, strings.ToLower(testSHA1), "100", "")
	if err != nil {
		t.Fatalf("RapidUpload: %v", err)
	}
	if e.ID != "newfid" || e.Name != "new.mp4" || e.ParentID != "100" {
		t.Fatalf("entry = %+v", e)
	}
	if initCalls.Load() != 1 {
		t.Fatalf("init calls = %d", initCalls.Load())
	}
}

func TestRapidUploadSignCheck(t *testing.T) {
	content := testContent(4096)
	sum := sha1.Sum(content)
	shaHex := strings.ToUpper(hex.EncodeToString(sum[:]))
	wantRange := strings.ToUpper(hex.EncodeToString(sha1Sum(content[10:30])))

	var initCalls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if uploadMetaHandlers(t, w, r) {
			return
		}
		switch r.URL.Path {
		case "/4.0/initupload.php":
			n := initCalls.Add(1)
			vals := parseUploadBody(t, r)
			if n == 1 {
				if vals.Get("sign_key") != "" {
					t.Errorf("first init should have no sign_key")
				}
				_, _ = w.Write(uploadResponseBytes(t, map[string]any{
					"state": true, "status": 7, "statuscode": 0, "sign_key": "sk", "sign_check": "10-29",
				}))
				return
			}
			if vals.Get("sign_key") != "sk" || vals.Get("sign_val") != wantRange {
				t.Errorf("sign fields = %q / %q (want %q)", vals.Get("sign_key"), vals.Get("sign_val"), wantRange)
			}
			_, _ = w.Write(uploadResponseBytes(t, map[string]any{"state": true, "status": 2, "statuscode": 0, "pick_code": "newpc"}))
		case "/files/get_info":
			writeJSON(w, map[string]any{"state": true, "data": []any{
				map[string]any{"fid": "newfid", "cid": "100", "n": "new.mp4", "s": len(content), "pc": "newpc", "te": 1},
			}})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	fs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "src.bin", time.Time{}, bytes.NewReader(content))
	}))
	t.Cleanup(fs.Close)
	c.direct.set(c.directCacheKey("srcpc"), DirectURL{
		URL: fs.URL + "/file", Size: int64(len(content)), Pickcode: "srcpc",
		UserAgent: c.ua, ExpiresAt: time.Now().Add(time.Hour),
	})
	if _, err := c.RapidUpload(context.Background(), "new.mp4", int64(len(content)), shaHex, "100", "srcpc"); err != nil {
		t.Fatalf("RapidUpload sign flow: %v", err)
	}
	if initCalls.Load() != 2 {
		t.Fatalf("init calls = %d", initCalls.Load())
	}
}

func sha1Sum(b []byte) []byte {
	s := sha1.Sum(b)
	return s[:]
}

func TestRapidUploadNotHit(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if uploadMetaHandlers(t, w, r) {
			return
		}
		if r.URL.Path == "/4.0/initupload.php" {
			_, _ = w.Write(uploadResponseBytes(t, map[string]any{"state": true, "status": 1, "statuscode": 0}))
			return
		}
		t.Errorf("unexpected path %s", r.URL.Path)
	})
	_, err := c.RapidUpload(context.Background(), "new.mp4", 1234, testSHA1, "100", "")
	if err == nil || !strings.Contains(err.Error(), "not hit") {
		t.Fatalf("want not-hit error, got %v", err)
	}
}

func TestRapidUploadUnsupportedCookie(t *testing.T) {
	c, err := New("UID=12345_X9_abc; CID=c; SEID=s; KID=k")
	if err != nil {
		t.Fatal(err)
	}
	c.lim = NewLimiter(time.Nanosecond, time.Nanosecond, 0, 0, 0)
	_, err = c.RapidUpload(context.Background(), "new.mp4", 1234, testSHA1, "100", "")
	if !IsKind(err, KindAuth) {
		t.Fatalf("want auth error, got %v", err)
	}
}

func TestRenameByRapid(t *testing.T) {
	var deleteFID, deletePID string
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if uploadMetaHandlers(t, w, r) {
			return
		}
		switch r.URL.Path {
		case "/4.0/initupload.php":
			vals := parseUploadBody(t, r)
			if vals.Get("filename") != "renamed.mp4" || vals.Get("target") != "U_1_100" {
				t.Errorf("rename upload vals = %v", vals)
			}
			_, _ = w.Write(uploadResponseBytes(t, map[string]any{"state": true, "status": 2, "statuscode": 0, "pick_code": "newpc"}))
		case "/files/get_info":
			writeJSON(w, map[string]any{"state": true, "data": []any{
				map[string]any{"fid": "newfid", "cid": "100", "n": "renamed.mp4", "s": 1234, "pc": "newpc", "te": 1},
			}})
		case "/rb/delete":
			_ = r.ParseForm()
			deleteFID = r.PostForm.Get("fid[0]")
			deletePID = r.PostForm.Get("pid")
			writeJSON(w, map[string]any{"state": true})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	old := &Entry{ID: "oldfid", ParentID: "100", Name: "old.mp4", Size: 1234, SHA1: testSHA1, Pickcode: "oldpc"}
	created, err := c.RenameByRapid(context.Background(), old, "renamed.mp4")
	if err != nil {
		t.Fatalf("RenameByRapid: %v", err)
	}
	if created.ID != "newfid" {
		t.Fatalf("created = %+v", created)
	}
	if deleteFID != "oldfid" || deletePID != "100" {
		t.Fatalf("delete form = %q / %q", deleteFID, deletePID)
	}
}
