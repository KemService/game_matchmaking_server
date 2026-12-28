package admin

import (
	"io/fs"
	"net/http"
	"strings"
)

// WithWeb phục vụ giao diện Admin và chuyển các route API tới api.
func WithWeb(api http.Handler, files fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/api" || strings.HasPrefix(p, "/api/") || p == "/healthz" || p == "/readyz" {
			api.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}

		name := strings.TrimSuffix(strings.TrimPrefix(p, "/"), "/")
		if name != "" {
			if !fs.ValidPath(name) || strings.Contains(name, "\\") {
				http.NotFound(w, r)
				return
			}
			info, err := fs.Stat(files, name)
			if err == nil && info.Mode().IsRegular() {
				http.ServeFileFS(w, r, files, name)
				return
			}
			if name == "assets" || strings.HasPrefix(name, "assets/") {
				http.NotFound(w, r)
				return
			}
		}

		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, files, "index.html")
	})
}
