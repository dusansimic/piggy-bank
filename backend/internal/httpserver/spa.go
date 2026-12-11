package httpserver

import (
	"bytes"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// SPAHandler serves the built frontend from fsys. Existing files are served as they are.
// Paths without a file extension (client-side routes such as /accounts/1) get index.html, so
// deep links and reloads work. A missing path with an extension (a stale asset) is a 404.
// When fsys has no index.html (dev checkout, frontend not built) every path gets a short 404.
func SPAHandler(fsys fs.FS) http.Handler {
	index, indexErr := fs.ReadFile(fsys, "index.html")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if indexErr != nil {
			http.Error(w, "frontend not built: run `mise run build`, or use the Vite dev server", http.StatusNotFound)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if strings.HasPrefix(name, "piggybank.v1.") {
			// An unknown Connect procedure is not a client-side route.
			http.NotFound(w, r)
			return
		}
		if name != "" && name != "index.html" {
			if st, err := fs.Stat(fsys, name); err == nil && !st.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					// Vite names these files by content hash.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				// name is cleaned above and fs.FS rejects ".." elements.
				http.ServeFileFS(w, r, fsys, name) //nolint:gosec // see comment above
				return
			}
			if path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(index))
	})
}
