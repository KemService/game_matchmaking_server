package auth

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAuthenticate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"valid", 200, `{"success":true,"error_code":"","error_message":"","data":{"user_id":"p","user_data":{"mmr":42}}}`, nil},
		{"missing ID", 200, `{"success":true,"error_code":"","error_message":"","data":{"user_data":{}}}`, ErrAuthUnavailable},
		{"old", 200, `{"valid":true,"user_id":"p"}`, ErrAuthUnavailable},
		{"invalid", 403, `{"success":false,"error_code":"INVALID_TOKEN","error_message":"","data":null}`, ErrInvalidToken},
		{"banned", 403, `{"success":false,"error_code":"USER_BANNED","error_message":"","data":null}`, ErrUserBanned},
		{"service", 401, `{"success":false,"error_code":"UNAUTHORIZED","error_message":"","data":null}`, ErrAuthUnavailable},
		{"mismatch", 200, `{"success":false,"error_code":"INVALID_TOKEN","error_message":"","data":null}`, ErrAuthUnavailable},
		{"old envelope", 200, `{"success":true,"code":"OK","message":"","data":{"user_id":"p","user_data":{}}}`, ErrAuthUnavailable},
		{"success with code", 200, `{"success":true,"error_code":"OK","error_message":"","data":{"user_id":"p","user_data":{}}}`, ErrAuthUnavailable},
		{"bad JSON", 500, `{`, ErrAuthUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := t.Name()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req httpAuthRequest
				if r.Method != "POST" || r.URL.Path != HTTPAuthPath || r.Header.Get("Authorization") != "Bearer "+key || json.NewDecoder(r.Body).Decode(&req) != nil || req.AccessToken != "player" || req.GameCode != "game" {
					t.Error("incorrect auth request")
				}
				w.WriteHeader(tc.status)
				if _, err := io.WriteString(w, tc.body); err != nil {
					t.Error(err)
				}
			}))
			defer srv.Close()
			c, err := NewHTTPUserAuthClient(srv.URL, time.Second, key)
			if err != nil {
				t.Fatal(err)
			}
			info, err := c.VerifyPlayer(t.Context(), "player", "game")
			if !errors.Is(err, tc.want) {
				t.Fatalf("unexpected error: %v", err)
			}
			if err == nil && (info.UserID != "p" || MMRFromUserData(info.UserData) != 42) {
				t.Error("incorrect identity")
			}
		})
	}
}
