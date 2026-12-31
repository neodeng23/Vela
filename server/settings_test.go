package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsListHasHelpLinksAndJavdbCookie(t *testing.T) {
	s, _ := newTestServer(t)
	rec := httptest.NewRecorder()
	s.handleListSettings(rec, httptest.NewRequest(http.MethodGet, "/api/settings", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	seen := map[string]bool{}
	for _, it := range body.Items {
		key, _ := it["key"].(string)
		seen[key] = true
		if u, _ := it["help_url"].(string); !strings.HasPrefix(u, "https://") {
			t.Errorf("setting %s has no help_url: %v", key, it["help_url"])
		}
	}
	for _, key := range []string{"tmdb.api_key", "javbus.cookie", "javdb.cookie", "gfriends.index_path"} {
		if !seen[key] {
			t.Errorf("settings list missing %s", key)
		}
	}
}

func TestTestSettingProbes(t *testing.T) {
	origTMDB, origJavbus, origJavdb := probeTMDBConfigURL, probeJavbusURL, probeJavdbProfileURL
	t.Cleanup(func() {
		probeTMDBConfigURL, probeJavbusURL, probeJavdbProfileURL = origTMDB, origJavbus, origJavdb
	})

	var tmdbStatus int
	var tmdbPath string
	tmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tmdbPath = r.URL.RequestURI()
		w.WriteHeader(tmdbStatus)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer tmdb.Close()
	probeTMDBConfigURL = tmdb.URL + "/3/configuration"

	var javbusBody string
	javbus := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(javbusBody))
	}))
	defer javbus.Close()
	probeJavbusURL = javbus.URL + "/"

	var javdbStatus int
	var javdbBody string
	javdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(javdbStatus)
		_, _ = w.Write([]byte(javdbBody))
	}))
	defer javdb.Close()
	probeJavdbProfileURL = javdb.URL + "/users/profile"

	call := func(t *testing.T, key, value string) (bool, string) {
		t.Helper()
		s, _ := newTestServer(t)
		payload, _ := json.Marshal(map[string]string{"key": key, "value": value})
		rec := httptest.NewRecorder()
		s.handleTestSetting(rec, httptest.NewRequest(http.MethodPost, "/api/settings/test", bytes.NewReader(payload)))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
		}
		var out struct {
			OK     bool   `json:"ok"`
			Detail string `json:"detail"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return out.OK, out.Detail
	}

	// TMDB: 200 = valid, 401 = invalid; the candidate key is sent as api_key.
	tmdbStatus = http.StatusOK
	if ok, detail := call(t, "tmdb.api_key", "abc123"); !ok || !strings.Contains(detail, "有效") {
		t.Errorf("tmdb ok: got %v %q", ok, detail)
	}
	if !strings.Contains(tmdbPath, "api_key=abc123") {
		t.Errorf("tmdb probe did not send api_key: %q", tmdbPath)
	}
	tmdbStatus = http.StatusUnauthorized
	if ok, _ := call(t, "tmdb.api_key", "bad"); ok {
		t.Errorf("tmdb 401 should fail")
	}

	// JavBus: age gate page = invalid; normal page = valid.
	javbusBody = `<html>Age Verification /doc/driver-verify</html>`
	if ok, _ := call(t, "javbus.cookie", "age=wrong"); ok {
		t.Errorf("javbus age gate should fail")
	}
	javbusBody = `<html>javbus home</html>`
	if ok, _ := call(t, "javbus.cookie", "age=verified"); !ok {
		t.Errorf("javbus normal page should pass")
	}

	// JavDB: profile page 200 = logged in; 401 = invalid cookie.
	javdbStatus, javdbBody = http.StatusOK, `<html>profile</html>`
	if ok, detail := call(t, "javdb.cookie", "session=abc"); !ok || !strings.Contains(detail, "有效") {
		t.Errorf("javdb 200: got %v %q", ok, detail)
	}
	javdbStatus, javdbBody = http.StatusUnauthorized, `{"login_required":true}`
	if ok, _ := call(t, "javdb.cookie", "session=expired"); ok {
		t.Errorf("javdb 401 should fail")
	}

	// gfriends index path: valid Filetree.json vs garbage.
	dir := t.TempDir()
	good := filepath.Join(dir, "good.json")
	if err := os.WriteFile(good, []byte(`{"Content":{"a":{"x.jpg":"y.jpg"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, _ := call(t, "gfriends.index_path", good); !ok {
		t.Errorf("good gfriends index should pass")
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`not json`), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, _ := call(t, "gfriends.index_path", bad); ok {
		t.Errorf("bad gfriends index should fail")
	}
}
