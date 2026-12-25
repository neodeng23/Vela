package main

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// webAssets embeds the built React bundle (web/ → vite build → server/webdist).
//
//go:embed all:webdist
var webAssets embed.FS

func embeddedWebFS() fs.FS {
	sub, err := fs.Sub(webAssets, "webdist")
	if err != nil {
		panic(err)
	}
	return sub
}

// handleWeb serves the SPA bundle. Existing files are served as-is (hashed
// assets get a long immutable cache); any other GET path falls back to
// index.html so deep links (/work/12, /library/3) work on refresh.
func (s *server) handleWeb(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/image/") {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	sub := embeddedWebFS()
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if f, err := sub.Open(name); err == nil {
		st, serr := f.Stat()
		f.Close()
		if serr == nil && !st.IsDir() {
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			if strings.HasSuffix(name, ".webmanifest") {
				w.Header().Set("Content-Type", "application/manifest+json")
			}
			http.FileServerFS(sub).ServeHTTP(w, r)
			return
		}
	}
	data, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "web ui not built")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}
