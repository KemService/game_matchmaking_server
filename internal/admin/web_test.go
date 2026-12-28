package admin

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestAdminWebRouting(t *testing.T) {
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Admin-API", "true")
		w.WriteHeader(http.StatusNoContent)
	})
	handler := WithWeb(api, fstest.MapFS{
		"index.html":   {Data: []byte("<html>Admin</html>")},
		"assets/ui.js": {Data: []byte("console.log('Admin')")},
	})

	for _, tc := range []struct {
		method string
		path   string
		status int
		body   string
		api    bool
	}{
		{http.MethodGet, "/", http.StatusOK, "<html>Admin</html>", false},
		{http.MethodGet, "/games/example", http.StatusOK, "<html>Admin</html>", false},
		{http.MethodHead, "/register", http.StatusOK, "", false},
		{http.MethodGet, "/assets/ui.js", http.StatusOK, "console.log('Admin')", false},
		{http.MethodGet, "/assets/missing.js", http.StatusNotFound, "404 page not found\n", false},
		{http.MethodGet, "/healthz", http.StatusNoContent, "", true},
		{http.MethodGet, "/readyz", http.StatusNoContent, "", true},
		{http.MethodGet, "/api/unknown", http.StatusNoContent, "", true},
		{http.MethodPost, "/api/admin/auth/login", http.StatusNoContent, "", true},
		{http.MethodPost, "/api/internal/servers/register", http.StatusNoContent, "", true},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			if w.Code != tc.status || w.Body.String() != tc.body || (w.Header().Get("X-Admin-API") == "true") != tc.api {
				t.Fatalf("status = %d, body = %q, API header = %q", w.Code, w.Body.String(), w.Header().Get("X-Admin-API"))
			}
		})
	}
}
