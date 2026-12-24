package c115

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const testCookie = "UID=12345_R1_abc; CID=cid1; SEID=seid1; KID=kid1; acw_tc=acw1"

// testClient builds a Client whose every endpoint points at one httptest
// server, with pacing effectively disabled.
func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	ts := httptest.NewServer(handler)
	t.Cleanup(ts.Close)
	c, err := New(testCookie)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	c.ep = endpoints{
		webapi:     ts.URL,
		proapi:     ts.URL,
		my115:      ts.URL,
		qrcode:     ts.URL,
		passport:   ts.URL,
		uplb:       ts.URL,
		appversion: ts.URL,
	}
	c.lim = NewLimiter(time.Nanosecond, time.Nanosecond, 0, 0, 0)
	return c
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
