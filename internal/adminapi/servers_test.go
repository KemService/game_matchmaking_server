package adminapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidStatusTransition(t *testing.T) {
	cases := []struct {
		from, to string
		want     bool
	}{
		{"enabled", "draining", true},
		{"draining", "disabled", true},
		{"disabled", "enabled", true},
		{"enabled", "disabled", true},
		{"draining", "enabled", true},
		{"disabled", "draining", true},
		{"offline", "enabled", true},
		{"offline", "disabled", false},
		{"offline", "draining", false},
		{"pending", "enabled", false},
		{"pending", "disabled", false},
		{"enabled", "pending", false},
		{"enabled", "offline", false},
		{"disabled", "offline", false},
		{"enabled", "enabled", true},
	}
	for _, c := range cases {
		if got := validStatusTransition(c.from, c.to); got != c.want {
			t.Errorf("validStatusTransition(%q, %q) = %v, want %v", c.from, c.to, got, c.want)
		}
	}
}

func decodeError(t *testing.T, body []byte) (string, string) {
	t.Helper()
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		t.Fatalf("error body is not JSON: %v: %s", err, body)
	}
	return env.Error.Code, env.Error.Message
}

func TestCSRFHeaderMissing(t *testing.T) {
	api := &API{}
	handler := api.Handler()
	for _, tc := range []struct {
		method, path string
	}{
		{http.MethodPost, "/api/admin/auth/login"},
		{http.MethodPost, "/api/admin/auth/logout"},
		{http.MethodPut, "/api/admin/games/game_demo_1v1"},
		{http.MethodPatch, "/api/admin/servers/mock-gs-01"},
		{http.MethodDelete, "/api/admin/registration-keys/0b7e5a52-6c1f-4a0e-9f3d-2b8c7d6e5f4a"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(`{}`))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: status = %d, want 403", tc.method, tc.path, rec.Code)
		}
		if code, _ := decodeError(t, rec.Body.Bytes()); code != "CSRF_HEADER_MISSING" {
			t.Errorf("%s %s: code = %q, want CSRF_HEADER_MISSING", tc.method, tc.path, code)
		}
	}
}

func TestErrorEnvelope(t *testing.T) {
	rec := httptest.NewRecorder()
	writeError(rec, http.StatusBadRequest, "VALIDATION_ERROR", "client_port must be between 1 and 65535", map[string]string{"field": "client_port"})
	var env map[string]map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	e, ok := env["error"]
	if !ok {
		t.Fatal("missing error object")
	}
	if e["code"] != "VALIDATION_ERROR" || e["message"] != "client_port must be between 1 and 65535" {
		t.Fatalf("unexpected error: %v", e)
	}
	details, ok := e["details"].(map[string]any)
	if !ok || details["field"] != "client_port" {
		t.Fatalf("unexpected details: %v", e["details"])
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("content type = %q", ct)
	}
}

func TestUnknownRouteUsesEnvelope(t *testing.T) {
	api := &API{}
	rec := httptest.NewRecorder()
	api.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/admin/unknown", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
	if code, _ := decodeError(t, rec.Body.Bytes()); code != "NOT_FOUND" {
		t.Fatalf("code = %q", code)
	}
}

func TestHealthz(t *testing.T) {
	api := &API{}
	rec := httptest.NewRecorder()
	api.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestRegistrationKeyMissing(t *testing.T) {
	api := &API{}
	req := httptest.NewRequest(http.MethodPost, "/api/internal/servers/register", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	// Rate limit cần Redis; gọi trực tiếp bước kiểm tra key.
	if _, ok := api.registrationKey(rec, req); ok {
		t.Fatal("request without Authorization was accepted")
	}
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if code, _ := decodeError(t, rec.Body.Bytes()); code != "REGISTRATION_KEY_MISSING" {
		t.Fatalf("code = %q", code)
	}
}

func TestParsePageLimits(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/admin/games?page=3&page_size=500", nil)
	rec := httptest.NewRecorder()
	page, pageNum, pageSize, ok := parsePage(rec, req)
	if !ok {
		t.Fatal("parsePage failed")
	}
	if page.Page != 3 || pageNum != 3 || pageSize != 100 {
		t.Fatalf("page = %+v, %d, %d", page, pageNum, pageSize)
	}

	rec = httptest.NewRecorder()
	if _, _, _, ok := parsePage(rec, httptest.NewRequest(http.MethodGet, "/api/admin/games?page=0", nil)); ok {
		t.Fatal("page=0 was accepted")
	}
	if code, _ := decodeError(t, rec.Body.Bytes()); code != "VALIDATION_ERROR" {
		t.Fatalf("code = %q", code)
	}
}
