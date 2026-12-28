package httpx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResponseEnvelope(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		write  func(http.ResponseWriter) error
		want   string
	}{
		{"success", 201, func(w http.ResponseWriter) error {
			return WriteJSON(w, 201, map[string]string{"id": "a"})
		}, `{"success":true,"error_code":"","error_message":"","data":{"id":"a"}}`},
		{"error", 404, func(w http.ResponseWriter) error {
			return WriteError(w, 404, "NOT_FOUND", "not found", nil)
		}, `{"success":false,"error_code":"NOT_FOUND","error_message":"not found","data":null}`},
		{"error with details", 400, func(w http.ResponseWriter) error {
			return WriteError(w, 400, "VALIDATION_ERROR", "invalid", map[string]string{"field": "email"})
		}, `{"success":false,"error_code":"VALIDATION_ERROR","error_message":"invalid","data":null,"details":{"field":"email"}}`},
		{"no content", 204, func(w http.ResponseWriter) error {
			return WriteJSON(w, 204, nil)
		}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			if err := tc.write(w); err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimSpace(w.Body.String()); w.Code != tc.status || got != tc.want {
				t.Fatalf("got %d %s, want %d %s", w.Code, got, tc.status, tc.want)
			}
		})
	}
}

func TestDecodeServiceResponse(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		code   string
		ok     bool
	}{
		{"success", 200, `{"success":true,"error_code":"","error_message":"","data":{}}`, CodeOK, true},
		{"error", 409, `{"success":false,"error_code":"SERVER_FULL","error_message":"full","data":null}`, CodeServerFull, true},
		{"old success", 200, `{"success":true,"code":"OK","message":"","data":{}}`, "", false},
		{"old error", 409, `{"success":false,"code":"SERVER_FULL","message":"","data":null}`, "", false},
		{"code on success", 200, `{"success":true,"error_code":"OK","error_message":"","data":{}}`, "", false},
		{"no code on error", 409, `{"success":false,"error_code":"","error_message":"","data":null}`, "", false},
		{"status mismatch", 200, `{"success":false,"error_code":"SERVER_FULL","error_message":"","data":null}`, "", false},
		{"data on error", 409, `{"success":false,"error_code":"SERVER_FULL","error_message":"","data":{}}`, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, ok := DecodeServiceResponse(tc.status, []byte(tc.body))
			if ok != tc.ok || (ok && r.Code != tc.code) {
				t.Fatalf("got %q, %t", r.Code, ok)
			}
		})
	}
}
