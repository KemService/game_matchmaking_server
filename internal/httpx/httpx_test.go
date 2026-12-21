package httpx

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteErrorEnvelopeWithDetails(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := WriteError(rec, http.StatusBadRequest, "VALIDATION_ERROR", "client_port must be between 1 and 65535", map[string]string{"field": "client_port"}); err != nil {
		t.Fatalf("WriteError: %v", err)
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q", ct)
	}

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	errObj, ok := body["error"].(map[string]any)
	if !ok {
		t.Fatalf("body has no error object: %s", rec.Body.String())
	}
	if errObj["code"] != "VALIDATION_ERROR" {
		t.Errorf("code = %v", errObj["code"])
	}
	if errObj["message"] != "client_port must be between 1 and 65535" {
		t.Errorf("message = %v", errObj["message"])
	}
	details, ok := errObj["details"].(map[string]any)
	if !ok || details["field"] != "client_port" {
		t.Errorf("details = %v", errObj["details"])
	}
}

func TestWriteErrorOmitsNilDetails(t *testing.T) {
	rec := httptest.NewRecorder()
	if err := WriteError(rec, http.StatusNotFound, "NOT_FOUND", "not found", nil); err != nil {
		t.Fatalf("WriteError: %v", err)
	}
	var body struct {
		Error map[string]any `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if _, exists := body.Error["details"]; exists {
		t.Fatalf("details should be omitted: %s", rec.Body.String())
	}
	if body.Error["code"] != "NOT_FOUND" {
		t.Errorf("code = %v", body.Error["code"])
	}
}

func TestRequestIDMiddleware(t *testing.T) {
	var seen string
	handler := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = RequestIDFromContext(r.Context())
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	got := rec.Header().Get(RequestIDHeader)
	if got == "" {
		t.Fatal("response has no request id")
	}
	if seen != got {
		t.Fatalf("context request id %q differs from response header %q", seen, got)
	}

	req = httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set(RequestIDHeader, "client-req-1")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Header().Get(RequestIDHeader) != "client-req-1" {
		t.Fatalf("request id = %q, want client-req-1", rec.Header().Get(RequestIDHeader))
	}
}

func TestRecoverReturnsInternalError(t *testing.T) {
	handler := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		panic("boom")
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d", rec.Code)
	}
	var body ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body.Error.Code != "INTERNAL_ERROR" {
		t.Errorf("code = %q", body.Error.Code)
	}
	if strings.Contains(rec.Body.String(), "boom") {
		t.Errorf("response exposes panic value: %s", rec.Body.String())
	}
	if rec.Header().Get(RequestIDHeader) == "" {
		t.Error("panic response has no request id")
	}
}

func startHealthServer(t *testing.T, status int) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		if _, err := w.Write([]byte(`{"status":"ok"}`)); err != nil {
			t.Errorf("write: %v", err)
		}
	})
	srv := &http.Server{Handler: mux}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			t.Errorf("serve: %v", err)
		}
	}()
	t.Cleanup(func() {
		if err := srv.Shutdown(context.Background()); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	_, port, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func TestHealthcheckExitCode(t *testing.T) {
	okPort := startHealthServer(t, http.StatusOK)
	if code := HealthcheckExitCode(":" + okPort); code != 0 {
		t.Errorf("healthy server exit code = %d, want 0", code)
	}
	if code := HealthcheckExitCode("0.0.0.0:" + okPort); code != 0 {
		t.Errorf("healthy server with host exit code = %d, want 0", code)
	}

	badPort := startHealthServer(t, http.StatusServiceUnavailable)
	if code := HealthcheckExitCode(":" + badPort); code != 1 {
		t.Errorf("unhealthy server exit code = %d, want 1", code)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, closedPort, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	if code := HealthcheckExitCode(":" + closedPort); code != 1 {
		t.Errorf("unreachable server exit code = %d, want 1", code)
	}
}

func TestHealthcheckRequested(t *testing.T) {
	if !HealthcheckRequested([]string{"-healthcheck"}) {
		t.Error("-healthcheck was not detected")
	}
	if !HealthcheckRequested([]string{"--healthcheck"}) {
		t.Error("--healthcheck was not detected")
	}
	if HealthcheckRequested(nil) {
		t.Error("healthcheck detected without flag")
	}
	if HealthcheckRequested([]string{"-healthcheck=false"}) {
		t.Error("-healthcheck=false was treated as requested")
	}
}

func TestPortFromAddr(t *testing.T) {
	cases := map[string]string{
		":8080":          "8080",
		"0.0.0.0:8082":   "8082",
		"[::]:9103":      "9103",
		"127.0.0.1:9000": "9000",
	}
	for addr, want := range cases {
		got, err := PortFromAddr(addr)
		if err != nil {
			t.Errorf("PortFromAddr(%q): %v", addr, err)
			continue
		}
		if got != want {
			t.Errorf("PortFromAddr(%q) = %q, want %q", addr, got, want)
		}
	}
	if _, err := PortFromAddr(""); err == nil {
		t.Error("empty address should fail")
	}
}
