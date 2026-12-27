package admin

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/config"
)

func TestCheckUserService(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		body    string
		healthy bool
		code    string
	}{
		{"ok", 200, `{"success":true,"error_code":"","error_message":"","data":{"status":"ok"}}`, true, ""},
		{"not ready", 503, `{"success":false,"error_code":"SERVICE_UNAVAILABLE","error_message":"database is not ready","data":null}`, false, "SERVICE_UNAVAILABLE"},
		{"not success", 200, `{"success":false}`, false, ""},
		{"not JSON", 200, `<html>`, false, ""},
		{"redirect", 302, ``, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/healthz" || r.Header.Get("Authorization") != "" {
					t.Error("incorrect health request")
				}
				w.WriteHeader(tc.status)
				if _, err := io.WriteString(w, tc.body); err != nil {
					t.Log(err)
				}
			}))
			defer srv.Close()
			got := checkUserService(t.Context(), srv.URL+"/healthz", 5*time.Second)
			if got.Healthy != tc.healthy || got.StatusCode != tc.status || got.ErrorCode != tc.code || got.Healthy == (got.Error != "") {
				t.Fatalf("result = %+v", got)
			}
		})
	}

	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	for _, target := range []string{"", srv.URL} {
		got := checkUserService(t.Context(), target, time.Second)
		if got.Healthy || got.StatusCode != 0 || got.Error == "" {
			t.Fatalf("%q: %+v", target, got)
		}
	}
}

func TestUserServiceConfigHidesSecret(t *testing.T) {
	a := &API{cfg: &config.Config{
		AuthMode:          "enabled",
		UserServiceSecret: "very-secret",
		UserServiceURLs:   config.UserServiceURLs{Status: "http://host/status"},
	}}
	w := httptest.NewRecorder()
	a.handleUserService(w, httptest.NewRequest(http.MethodGet, "/api/admin/user-service", nil))
	var got struct {
		SecretConfigured bool                  `json:"secret_configured"`
		Endpoints        []userServiceEndpoint `json:"endpoints"`
	}
	if err := decodeData(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(w.Body.String(), "very-secret") || !got.SecretConfigured || len(got.Endpoints) != 6 ||
		got.Endpoints[1].URL != "http://host/status" {
		t.Fatalf("response = %s", w.Body.String())
	}
}
