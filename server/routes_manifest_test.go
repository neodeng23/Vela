package main

import (
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"
)

var (
	routePatternRE = regexp.MustCompile(`mux\.HandleFunc\("([A-Z]+) ([^"]+)"`)
	pathParamRE    = regexp.MustCompile(`\{[^}]+\}`)
)

// TestAgentManifestRoutesExist is the API contract test: every operation the
// agent manifest advertises must be backed by a registered route (same method
// and path shape).
func TestAgentManifestRoutesExist(t *testing.T) {
	s, _ := newTestServer(t)
	h := s.routes()
	src, err := os.ReadFile("server.go")
	if err != nil {
		t.Fatal(err)
	}
	routes := map[string]bool{}
	for _, m := range routePatternRE.FindAllStringSubmatch(string(src), -1) {
		routes[m[1]+" "+pathParamRE.ReplaceAllString(m[2], "{}")] = true
	}
	if len(routes) < 50 {
		t.Fatalf("parsed only %d routes from server.go", len(routes))
	}
	rec := doRequest(h, http.MethodGet, "/api/agent/v1/manifest", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("manifest = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Operations []struct {
			ID     string `json:"id"`
			Method string `json:"method"`
			Path   string `json:"path"`
		} `json:"operations"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Operations) < 10 {
		t.Fatalf("manifest operations = %d", len(out.Operations))
	}
	for _, op := range out.Operations {
		p := op.Path
		if i := strings.IndexByte(p, '?'); i >= 0 {
			p = p[:i]
		}
		p = pathParamRE.ReplaceAllString(p, "{}")
		if !routes[strings.ToUpper(op.Method)+" "+p] {
			t.Errorf("manifest op %s: %s %s has no matching route", op.ID, op.Method, op.Path)
		}
	}
}

func TestHealthz(t *testing.T) {
	s, _ := newTestServer(t)
	rec := doRequest(s.routes(), http.MethodGet, "/api/healthz", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz = %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{`"status":"ok"`, `"db":true`, `"running_jobs":0`, `"version"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("healthz missing %s: %s", want, body)
		}
	}
}
