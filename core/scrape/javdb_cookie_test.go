package scrape

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJavDBCookieOnlyOnManualSession(t *testing.T) {
	var cookies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookies = append(cookies, r.Header.Get("Cookie"))
		if strings.HasPrefix(r.URL.Path, "/search") {
			_, _ = io.WriteString(w, javdbSearchHTML)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	cookie := func(ctx context.Context) string {
		if !manualSession(ctx) {
			return ""
		}
		return "session=abc"
	}
	j := NewJavDB(t.TempDir(), cookie)
	j.HTTP = srv.Client()
	j.Base = srv.URL
	j.slot = NewSlot("", "javdb-cookie-test", 0)
	j.searchSlot = NewSlot("", "javdb-cookie-test-search", 0)

	q := Query{Kind: KindJAVCensored, Number: "SSIS-589"}
	if _, err := j.Search(context.Background(), q); err != nil {
		t.Fatalf("batch search: %v", err)
	}
	if _, err := j.Search(WithManualSession(context.Background()), q); err != nil {
		t.Fatalf("manual search: %v", err)
	}
	if len(cookies) < 2 {
		t.Fatalf("requests = %d, want >= 2", len(cookies))
	}
	if cookies[0] != "" {
		t.Errorf("batch scrape sent javdb cookie %q, want none", cookies[0])
	}
	if last := cookies[len(cookies)-1]; last != "session=abc" {
		t.Errorf("manual scrape cookie = %q, want session=abc", last)
	}
}
