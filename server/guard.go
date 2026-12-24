package main

import (
	"net/http"
	"net/url"
	"strings"
)

// guardWrites rejects cross-site write requests before they reach a handler.
// Every mutating API call is state-changing for the single-user server, so a
// page on another site must not be able to POST a form to it on the LAN.
// Requests without Origin (curl, native clients) are allowed; browser requests
// must have Sec-Fetch-Site same-origin/same-site/none and, when Origin is
// present, an Origin host matching the Host header.
func guardWrites(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
			if !sameOriginWrite(r) {
				writeError(w, http.StatusForbidden, "cross-site write request rejected")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func sameOriginWrite(r *http.Request) bool {
	if sfs := r.Header.Get("Sec-Fetch-Site"); sfs != "" {
		switch strings.ToLower(sfs) {
		case "same-origin", "same-site", "none":
		default:
			return false
		}
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

// withPlaybackCORS adds permissive CORS headers to the playback endpoints
// (plan / stream / hls): video elements and WebXR Media Layers may load them
// cross-origin, and Range must be an allowed request header.
func withPlaybackCORS(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Expose-Headers", "Content-Range, Accept-Ranges, Content-Length, Content-Type, ETag, Last-Modified")
		if r.Method == http.MethodOptions {
			w.Header().Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Range, Accept, Content-Type")
			w.WriteHeader(http.StatusNoContent)
			return
		}
		h(w, r)
	}
}
