package mockgs

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testSecret = "test-game-server-secret"

func newTestServer(t *testing.T, maxRooms int) (*Server, *time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 21, 4, 0, 0, 0, time.UTC)
	s := New(Options{
		ServerID:   "mock-gs-01",
		GameID:     "game_demo_1v1",
		ClientHost: "127.0.0.1",
		ClientPort: 7777,
		MaxRooms:   maxRooms,
		Secret:     testSecret,
		Now:        func() time.Time { return now },
	})
	return s, &now
}

func doRequest(h http.Handler, method, path, body string, secret string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if secret != "" {
		req.Header.Set("X-Game-Server-Secret", secret)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func allocateBody(matchID string, tokens ...string) string {
	players := make([]map[string]any, 0, len(tokens))
	for i, tok := range tokens {
		players = append(players, map[string]any{
			"user_id":    "u_" + string(rune('1'+i)),
			"team":       i + 1,
			"join_token": tok,
			"is_bot":     false,
		})
	}
	players = append(players, map[string]any{
		"user_id": "bot_1", "team": 2, "join_token": "", "is_bot": true,
	})
	b, _ := json.Marshal(map[string]any{
		"match_id":          matchID,
		"game_id":           "game_demo_1v1",
		"mode":              "duel",
		"region":            "ap-southeast",
		"players":           players,
		"token_ttl_seconds": 60,
	})
	return string(b)
}

func allocate(t *testing.T, s *Server, matchID string, tokens ...string) *httptest.ResponseRecorder {
	t.Helper()
	return doRequest(s.ControlHandler(), http.MethodPost, "/internal/rooms/allocate", allocateBody(matchID, tokens...), testSecret)
}

func join(s *Server, token, userID string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]string{"join_token": token, "user_id": userID})
	return doRequest(s.ClientHandler(), http.MethodPost, "/join", string(body), "")
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return out
}

func TestJoinValidToken(t *testing.T) {
	s, _ := newTestServer(t, 50)
	if rec := allocate(t, s, "m_valid", "token-valid-aaaaaa"); rec.Code != http.StatusOK {
		t.Fatalf("allocate status = %d, body %s", rec.Code, rec.Body.String())
	}

	rec := join(s, "token-valid-aaaaaa", "u_1")
	if rec.Code != http.StatusOK {
		t.Fatalf("join status = %d, body %s", rec.Code, rec.Body.String())
	}
	got := decode(t, rec)
	if got["ok"] != true || got["match_id"] != "m_valid" || got["user_id"] != "u_1" || got["team"] != float64(1) || got["server_id"] != "mock-gs-01" {
		t.Fatalf("unexpected join response: %v", got)
	}
}

func TestJoinTokenReuse(t *testing.T) {
	s, _ := newTestServer(t, 50)
	allocate(t, s, "m_reuse", "token-reuse-aaaaaa")
	if rec := join(s, "token-reuse-aaaaaa", ""); rec.Code != http.StatusOK {
		t.Fatalf("first join status = %d", rec.Code)
	}
	rec := join(s, "token-reuse-aaaaaa", "")
	if rec.Code != http.StatusConflict {
		t.Fatalf("reuse status = %d, want 409", rec.Code)
	}
	if got := decode(t, rec); got["ok"] != false || got["error"] != "TOKEN_ALREADY_USED" {
		t.Fatalf("unexpected reuse response: %v", got)
	}
}

func TestJoinTokenExpired(t *testing.T) {
	s, now := newTestServer(t, 50)
	allocate(t, s, "m_expired", "token-expired-aaaa")
	*now = now.Add(61 * time.Second)
	s.Cleanup()

	rec := join(s, "token-expired-aaaa", "")
	if rec.Code != http.StatusGone {
		t.Fatalf("expired status = %d, want 410; body %s", rec.Code, rec.Body.String())
	}
	if got := decode(t, rec); got["ok"] != false || got["error"] != "TOKEN_EXPIRED" {
		t.Fatalf("unexpected expired response: %v", got)
	}
}

func TestJoinTokenNotFound(t *testing.T) {
	s, _ := newTestServer(t, 50)
	rec := join(s, "missing-token", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing status = %d, want 404", rec.Code)
	}
	if got := decode(t, rec); got["ok"] != false || got["error"] != "TOKEN_NOT_FOUND" {
		t.Fatalf("unexpected missing response: %v", got)
	}
}

func TestJoinUserMismatch(t *testing.T) {
	s, _ := newTestServer(t, 50)
	allocate(t, s, "m_mismatch", "token-mismatch-aaa")
	rec := join(s, "token-mismatch-aaa", "u_other")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("mismatch status = %d, want 403", rec.Code)
	}
	if got := decode(t, rec); got["ok"] != false || got["error"] != "USER_MISMATCH" {
		t.Fatalf("unexpected mismatch response: %v", got)
	}
	if rec := join(s, "token-mismatch-aaa", "u_1"); rec.Code != http.StatusOK {
		t.Fatalf("mismatch must not consume token, status = %d", rec.Code)
	}
}

func TestAllocateIdempotent(t *testing.T) {
	s, _ := newTestServer(t, 1)
	first := allocate(t, s, "m_same", "token-first-aaaaaa")
	if first.Code != http.StatusOK {
		t.Fatalf("first allocate status = %d", first.Code)
	}
	got := decode(t, first)
	if got["accepted"] != true || got["client_host"] != "127.0.0.1" || got["client_port"] != float64(7777) {
		t.Fatalf("unexpected allocate response: %v", got)
	}

	again := allocate(t, s, "m_same", "token-second-aaaaa")
	if again.Code != http.StatusOK || !bytes.Equal(again.Body.Bytes(), first.Body.Bytes()) {
		t.Fatalf("repeat allocate = %d %s, want %d %s", again.Code, again.Body.String(), first.Code, first.Body.String())
	}
	if rec := join(s, "token-second-aaaaa", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("repeat allocate must not replace tokens, status = %d", rec.Code)
	}

	full := allocate(t, s, "m_other", "token-other-aaaaaa")
	if full.Code != http.StatusConflict {
		t.Fatalf("full status = %d, want 409", full.Code)
	}
	if got := decode(t, full); got["accepted"] != false || got["reason"] != "server_full" {
		t.Fatalf("unexpected full response: %v", got)
	}

	health := doRequest(s.ControlHandler(), http.MethodGet, "/internal/health", "", testSecret)
	if got := decode(t, health); got["current_rooms"] != float64(1) {
		t.Fatalf("current_rooms = %v, want 1", got["current_rooms"])
	}
}

func TestControlRequiresSecret(t *testing.T) {
	s, _ := newTestServer(t, 50)
	for _, secret := range []string{"", "wrong"} {
		health := doRequest(s.ControlHandler(), http.MethodGet, "/internal/health", "", secret)
		if health.Code != http.StatusUnauthorized {
			t.Fatalf("health with secret %q status = %d, want 401", secret, health.Code)
		}
		alloc := doRequest(s.ControlHandler(), http.MethodPost, "/internal/rooms/allocate", allocateBody("m_secret", "token-secret-aaaaa"), secret)
		if alloc.Code != http.StatusUnauthorized {
			t.Fatalf("allocate with secret %q status = %d, want 401", secret, alloc.Code)
		}
	}
	health := doRequest(s.ControlHandler(), http.MethodGet, "/internal/health", "", testSecret)
	if health.Code != http.StatusOK {
		t.Fatalf("health status = %d", health.Code)
	}
	got := decode(t, health)
	if got["server_id"] != "mock-gs-01" || got["game_id"] != "game_demo_1v1" || got["status"] != "ready" || got["max_rooms"] != float64(50) {
		t.Fatalf("unexpected health response: %v", got)
	}
}

func TestRoomsListHidesFullTokenAndCloseReleasesRoom(t *testing.T) {
	s, _ := newTestServer(t, 1)
	allocate(t, s, "m_list", "abcdefTOKEN-SECRET-PART")

	list := doRequest(s.ClientHandler(), http.MethodGet, "/rooms", "", "")
	if list.Code != http.StatusOK {
		t.Fatalf("rooms status = %d", list.Code)
	}
	if strings.Contains(list.Body.String(), "TOKEN-SECRET-PART") {
		t.Fatalf("rooms response contains full token: %s", list.Body.String())
	}
	if !strings.Contains(list.Body.String(), `"abcdef"`) {
		t.Fatalf("rooms response missing token prefix: %s", list.Body.String())
	}

	closed := doRequest(s.ClientHandler(), http.MethodPost, "/debug/rooms/m_list/close", "", "")
	if closed.Code != http.StatusOK {
		t.Fatalf("close status = %d", closed.Code)
	}
	health := doRequest(s.ControlHandler(), http.MethodGet, "/internal/health", "", testSecret)
	if got := decode(t, health); got["current_rooms"] != float64(0) {
		t.Fatalf("current_rooms after close = %v, want 0", got["current_rooms"])
	}
	next := allocate(t, s, "m_next", "token-next-aaaaaaa")
	if next.Code != http.StatusOK {
		t.Fatalf("allocate after close status = %d", next.Code)
	}
}

func registrationServer(url string, retryMax int) *Server {
	return New(Options{
		ServerID:        "mock-gs-01",
		GameID:          "game_demo_1v1",
		Region:          "ap-southeast",
		ClientHost:      "127.0.0.1",
		ClientPort:      7777,
		ControlURL:      "http://mock-game-server:9000",
		MaxRooms:        50,
		Secret:          testSecret,
		RegisterURL:     url,
		RegistrationKey: "mm_reg_test",
		RetryMax:        retryMax,
		RetryInterval:   time.Millisecond,
	})
}

func TestRegisterRetriesHealthcheckFailure(t *testing.T) {
	var calls atomic.Int32
	var deregistered atomic.Bool
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer mm_reg_test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/internal/servers/register":
			if calls.Add(1) < 3 {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"error":{"code":"SERVER_HEALTHCHECK_FAILED","message":"failed"}}`))
				return
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if body["server_id"] != "mock-gs-01" || body["control_url"] != "http://mock-game-server:9000" || body["max_rooms"] != float64(50) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"server_id":"mock-gs-01","status":"enabled"}`))
		case "/api/internal/servers/deregister":
			deregistered.Store(true)
			_, _ = w.Write([]byte(`{"server_id":"mock-gs-01","status":"offline"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer api.Close()

	s := registrationServer(api.URL, 5)
	if !s.Register(context.Background()) {
		t.Fatal("registration should succeed after healthcheck retries")
	}
	if calls.Load() != 3 {
		t.Fatalf("register calls = %d, want 3", calls.Load())
	}
	if err := s.Deregister(context.Background()); err != nil {
		t.Fatalf("deregister: %v", err)
	}
	if !deregistered.Load() {
		t.Fatal("deregister was not called")
	}
}

func TestRegisterDoesNotRetryUnauthorized(t *testing.T) {
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"code":"REGISTRATION_KEY_INVALID","message":"invalid"}}`))
	}))
	defer api.Close()

	s := registrationServer(api.URL, 5)
	if s.Register(context.Background()) {
		t.Fatal("registration with invalid key must fail")
	}
	if calls.Load() != 1 {
		t.Fatalf("register calls = %d, want 1", calls.Load())
	}
	if s.Registered() {
		t.Fatal("failed registration must not count as registered")
	}
}

func TestRegisterStopsAfterRetryLimit(t *testing.T) {
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"error":{"code":"SERVER_HEALTHCHECK_FAILED","message":"failed"}}`))
	}))
	defer api.Close()

	s := registrationServer(api.URL, 2)
	if s.Register(context.Background()) {
		t.Fatal("registration should fail")
	}
	if calls.Load() != 3 {
		t.Fatalf("register calls = %d, want initial attempt plus 2 retries", calls.Load())
	}
}

func TestRegisterSkippedWithoutKey(t *testing.T) {
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
	}))
	defer api.Close()
	s := New(Options{RegisterURL: api.URL, Secret: testSecret})
	if s.Register(context.Background()) || calls.Load() != 0 {
		t.Fatalf("registration without key should be skipped, calls = %d", calls.Load())
	}
}

func TestCleanupClosesRoomNobodyJoined(t *testing.T) {
	s, now := newTestServer(t, 50)
	allocate(t, s, "m_empty", "token-empty-aaaaaa")
	allocate(t, s, "m_joined", "token-joined-aaaaa")
	if rec := join(s, "token-joined-aaaaa", ""); rec.Code != http.StatusOK {
		t.Fatalf("join status = %d", rec.Code)
	}
	*now = now.Add(91 * time.Second)
	s.Cleanup()

	health := doRequest(s.ControlHandler(), http.MethodGet, "/internal/health", "", testSecret)
	if got := decode(t, health); got["current_rooms"] != float64(1) {
		t.Fatalf("current_rooms after cleanup = %v, want 1", got["current_rooms"])
	}
}
