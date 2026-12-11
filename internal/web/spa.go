// SPDX-License-Identifier: AGPL-3.0-only

package web

import (
	"bytes"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"strings"
	"time"
)

// spa serves the static build of the web vault: files as they are, and
// index.html for any other path so the web vault's own router takes over.
type spa struct {
	root fs.FS
	dir  string
	log  *slog.Logger
}

func newSPA(dir string, log *slog.Logger) *spa {
	if _, err := os.Stat(path.Join(dir, "index.html")); err != nil {
		log.Warn("web vault not found; only the API is served", "web_dir", dir)
	}
	return &spa{root: os.DirFS(dir), dir: dir, log: log}
}

func (s *spa) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeError(w, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if strings.HasPrefix(name, "assets/") {
		// Vite puts a content hash in every asset's name: it never changes.
		if s.serveFile(w, r, name, "public, max-age=31536000, immutable") {
			return
		}
		writeError(w, http.StatusNotFound, "Not found")
		return
	}
	if name != "" && name != "index.html" && s.serveFile(w, r, name, "no-cache") {
		return
	}
	if !s.serveFile(w, r, "index.html", "no-cache") {
		writeError(w, http.StatusNotFound, "Not found")
	}
}

// serveFile serves the regular file name of the build, if there is one.
func (s *spa) serveFile(w http.ResponseWriter, r *http.Request, name, cacheControl string) bool {
	if !fs.ValidPath(name) {
		return false
	}
	st, err := fs.Stat(s.root, name)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	body, err := fs.ReadFile(s.root, name)
	if err != nil {
		s.log.Error("read web vault file", "name", name, "err", err)
		return false
	}
	w.Header().Set("Cache-Control", cacheControl)
	http.ServeContent(w, r, name, st.ModTime().Truncate(time.Second), bytes.NewReader(body))
	return true
}
