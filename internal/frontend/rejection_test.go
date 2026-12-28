package frontend

import (
	"context"
	"encoding/json"
	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/config"
	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/coder/websocket"
)

func TestFindSoloMatchRejection(t *testing.T) {
	// Game "g" phải có thật để lệnh đi qua bước tra game_code tới bước kiểm tra field.
	redis := miniredis.RunT(t)
	store := redisstore.New(redisstore.Options{Addr: redis.Addr()})
	defer store.Close()
	if _, err := store.SetGameConfig(t.Context(), redisstore.GameConfig{GameID: "g", Status: "enabled", Modes: json.RawMessage(`[]`)}); err != nil {
		t.Fatal(err)
	}
	cache := configcache.New(store, nil, time.Second, nil)
	if err := cache.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	server := NewServer(nil, nil, cache, nil, nil, Options{}, nil)
	srv := httptest.NewServer(http.HandlerFunc(server.handleWS))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), testDialOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	authenticate(t, ctx, ws, "")
	for _, req := range []string{`{"type":"find_solo_match"}`, `{"type":"find_solo_match","game_code":"g","mode":2}`, `{"type":"find_solo_match","game_code":"g","mode":"m"}`} {
		if err := writeTestCommand(ctx, ws, []byte(req)); err != nil {
			t.Fatal(err)
		}
		var msg ErrorMessage
		if err := readTestMessage(ctx, ws, &msg); err != nil {
			t.Fatal(err)
		}
		if msg.Type != "error" || msg.Code != CodeInvalidRequest || msg.Message == "" || msg.TicketID != nil {
			t.Fatal("invalid rejection")
		}
	}
}
func TestQueuedRejection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer ws.CloseNow()
		c := conn{ws: ws, server: NewServer(nil, nil, nil, nil, nil, Options{}, nil)}
		c.sendMatchError("active", []byte(`{"type":"error","code":"QUEUE_TIMEOUT"}`))
		c.sendMatchError("active", []byte(`{"type":"error","message":"private","ticket_id":"other"}`))
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), testDialOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer ws.CloseNow()
	for _, code := range []string{"QUEUE_TIMEOUT", CodeInternalError} {
		var msg ErrorMessage
		if err := readTestMessage(ctx, ws, &msg); err != nil {
			t.Fatal(err)
		}
		if msg.Type != "error" || msg.Code != code || msg.Message == "" || msg.Message == "private" || msg.TicketID == nil || *msg.TicketID != "active" {
			t.Fatal("invalid queued rejection")
		}
	}
}

func TestAuthErrorToPlayer(t *testing.T) {
	for _, tc := range []struct {
		code                           string
		status                         int
		message, wantCode, wantMessage string
	}{
		{"USER_BANNED", 403, "Tài khoản bị khóa đến ngày 30/12/2026", "USER_BANNED", "Tài khoản bị khóa đến ngày 30/12/2026"},
		{"INVALID_TOKEN", 403, "Phiên đăng nhập đã hết hạn.", "INVALID_TOKEN", "Phiên đăng nhập đã hết hạn."},
		{"USER_BANNED", 403, "  ", "USER_BANNED", "user is banned"},
		{"INVALID_TOKEN", 403, "Invalid player-credential", "INVALID_TOKEN", "invalid access token"},
		{"UNAUTHORIZED", 401, "private details", "INTERNAL_ERROR", "internal server error"},
		{"INTERNAL_ERROR", 500, "private details", "INTERNAL_ERROR", "internal server error"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				if err := json.NewEncoder(w).Encode(map[string]any{"error_code": tc.code, "error_message": tc.message, "data": nil, "success": false}); err != nil {
					t.Error(err)
				}
			}))
			defer api.Close()
			client, err := auth.NewHTTPUserAuthClient(config.UserServiceURLs{
				Authenticate: api.URL, Status: api.URL, BatchStatus: api.URL, Data: api.URL, BatchData: api.URL, Healthz: api.URL,
			}, time.Second, t.Name(), 0)
			if err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ws, err := websocket.Accept(w, r, nil)
				if err != nil {
					t.Error(err)
					return
				}
				defer ws.CloseNow()
				ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
				defer cancel()
				c := conn{ws: ws, ctx: ctx, cancel: cancel, server: NewServer(nil, nil, nil, nil, client, Options{}, nil)}
				_, err = client.Authenticate(ctx, "player-credential")
				if err == nil {
					t.Error("expected rejection")
					return
				}
				c.sendAuthError(err)
			}))
			defer srv.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http"), testDialOptions())
			if err != nil {
				t.Fatal(err)
			}
			defer ws.CloseNow()
			// Read the raw frame to check the field names game clients rely on.
			_, frame, err := ws.Read(ctx)
			if err != nil || len(frame) < headerSize || frame[0] != opResponse {
				t.Fatalf("expected a response frame: %q %v", frame, err)
			}
			var msg map[string]any
			if err := json.Unmarshal(frame[headerSize:], &msg); err != nil {
				t.Fatal(err)
			}
			if len(msg) != 6 || msg["success"] != false || msg["error_code"] != tc.wantCode || msg["error_message"] != tc.wantMessage || msg["data"] != nil {
				t.Fatal("wrong auth rejection")
			}
			if tc.status == 403 {
				if _, _, err := ws.Read(ctx); websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
					t.Fatal("expected close 1008 after rejection")
				}
			}
		})
	}
}
