package auth

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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
			c, err := NewHTTPUserAuthClient(srv.URL, time.Second, key, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			info, err := c.VerifyPlayer(t.Context(), "player", "game", true)
			if !errors.Is(err, tc.want) {
				t.Fatalf("unexpected error: %v", err)
			}
			if err == nil && (info.UserID != "p" || MMRFromUserData(info.UserData) != 42) {
				t.Error("incorrect identity")
			}
		})
	}
}

func TestVerifyPlayerFields(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body = nil
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		data := `{"user_id":"p"}`
		if body["read_user_data"] == true {
			data = `{"user_id":"p","user_data":{},"data_token":"dt","data_token_expires_at":"later"}`
		}
		if _, err := io.WriteString(w, `{"success":true,"error_code":"","error_message":"","data":`+data+`}`); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	c, err := NewHTTPUserAuthClient(srv.URL, time.Second, "key", 0, 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	info, err := c.VerifyPlayer(t.Context(), "player", "game", true)
	if err != nil || body["create_data_token"] != true || body["data_token_expires_in"] != float64(600) ||
		info.DataToken != (DataToken{Token: "dt", ExpiresAt: "later"}) {
		t.Fatalf("with data: %v, %d fields", err, len(body))
	}
	info, err = c.VerifyPlayer(t.Context(), "player", "game", false)
	if err != nil || len(body) != 2 || info.UserID != "p" || info.UserData != nil || info.DataToken != (DataToken{}) {
		t.Fatalf("identity only: %v, %d fields", err, len(body))
	}
}

func TestResponseLimit(t *testing.T) {
	large := `{"success":true,"error_code":"","error_message":"","data":{"user_id":"p","user_data":{"v":"` +
		strings.Repeat("a", 1<<20) + `"},"user_data_version":3}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, err := io.WriteString(w, large); err != nil {
			t.Log(err)
		}
	}))
	defer srv.Close()
	for _, tc := range []struct {
		name  string
		limit int
		want  error
	}{
		{"default", 0, nil},
		{"exact", len(large), nil},
		{"too small", len(large) - 1, ErrAuthUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := NewHTTPUserAuthClient(srv.URL, 5*time.Second, "key", tc.limit, 0)
			if err != nil {
				t.Fatal(err)
			}
			info, err := c.VerifyPlayer(t.Context(), "player", "game", true)
			if !errors.Is(err, tc.want) {
				t.Fatalf("unexpected error: %v", err)
			}
			if err == nil && (info.UserID != "p" || len(info.UserData) < 1<<20) {
				t.Error("incorrect identity")
			}
		})
	}
}
