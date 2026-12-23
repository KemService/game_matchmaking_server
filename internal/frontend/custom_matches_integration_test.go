package frontend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/director"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/alicebob/miniredis/v2"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type testCustomMatchAllocator struct{ requests chan director.AllocateRequest }

func (a testCustomMatchAllocator) AllocateCustomMatch(_ context.Context, request director.AllocateRequest) (*director.Allocation, error) {
	a.requests <- request
	return &director.Allocation{Host: "localhost", Port: 1234}, nil
}

func TestCustomMatchReadyAndBotAcrossFrontends(t *testing.T) {
	redis := miniredis.RunT(t)
	store := redisstore.New(redisstore.Options{Addr: redis.Addr()})
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	config := redisstore.GameConfig{GameID: "game", Status: "enabled", CustomMatchEnabled: true, SoloMatchDisabled: true,
		CustomMatchModes: json.RawMessage(`[{"mode_id":"duel","display_name":"Duel","enabled":true,"algorithm":"each_team_occupied","algorithm_config":{"players_per_team":2,"allow_bots":true},"ready_check_enabled":true,"ready_check_timeout_sec":30}]`)}
	if _, err := store.SetGameConfig(ctx, config); err != nil {
		t.Fatal(err)
	}
	cache := configcache.New(store, nil, time.Second, nil)
	if err := cache.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	allocator := testCustomMatchAllocator{make(chan director.AllocateRequest, 1)}
	connect := func() *websocket.Conn {
		t.Helper()
		server := NewServer(store, nil, cache, nil, nil, Options{CustomMatchAllocator: allocator, WSIdleTimeout: time.Second, RateLimitIPPerMin: 100, RateLimitUserPerMin: 100}, nil)
		disconnected := make(chan struct{})
		httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			server.handleWS(w, r)
			close(disconnected)
		}))
		t.Cleanup(httpServer.Close)
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(httpServer.URL, "http"), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := ws.CloseNow(); err != nil {
				t.Log(err)
			}
			select {
			case <-disconnected:
			case <-time.After(5 * time.Second):
				t.Error("room websocket cleanup timed out")
			}
		})
		return ws
	}
	host, guest := connect(), connect()
	send := func(ws *websocket.Conn, body map[string]any) {
		t.Helper()
		body["game_id"] = "game"
		if err := wsjson.Write(ctx, ws, body); err != nil {
			t.Fatal(err)
		}
	}
	receive := func(ws *websocket.Conn, kind string) map[string]any {
		t.Helper()
		for {
			var body map[string]any
			if err := wsjson.Read(ctx, ws, &body); err != nil {
				t.Fatal(err)
			}
			if body["type"] == "error" {
				t.Fatalf("unexpected error: %v", body["code"])
			}
			if body["type"] == kind {
				return body
			}
		}
	}
	send(host, map[string]any{"type": "create_custom_match", "mode": "duel", "public": true})
	snapshot := receive(host, "custom_match_updated")
	room := snapshot["custom_match_id"]
	invite := receive(host, "custom_match_invite")
	send(guest, map[string]any{"type": "list_custom_matches", "page": 1, "page_size": 1})
	listing := receive(guest, "custom_match_list")
	if listing["total"] != float64(1) {
		t.Fatalf("public room count: %v", listing["total"])
	}
	send(guest, map[string]any{"type": "join_custom_match", "invite_code": strings.ToLower(invite["invite_code"].(string))})
	joined := receive(guest, "custom_match_updated")
	guestID := joined["members"].([]any)[1].(map[string]any)["member_id"]
	if got := len(receive(host, "custom_match_updated")["members"].([]any)); got != 2 {
		t.Fatalf("host roster size: %d", got)
	}
	send(host, map[string]any{"type": "start_custom_match", "custom_match_id": room})
	ready := receive(host, "custom_match_updated")
	if ready["state"] != customMatchReady {
		t.Fatalf("state: %v", ready["state"])
	}
	send(guest, map[string]any{"type": "custom_match_ready", "custom_match_id": room, "ready_id": ready["ready_id"], "ready": false})
	if got := receive(host, "custom_match_updated")["state"]; got != customMatchWaiting {
		t.Fatalf("state after decline: %v", got)
	}

	send(host, map[string]any{"type": "kick_custom_match_member", "custom_match_id": room, "member_id": guestID})
	receive(guest, "custom_match_left")
	if got := len(receive(host, "custom_match_updated")["members"].([]any)); got != 1 {
		t.Fatalf("host roster size after kick: %d", got)
	}
	expectError := func(ws *websocket.Conn, code string) {
		t.Helper()
		var response ErrorMessage
		if err := wsjson.Read(ctx, ws, &response); err != nil {
			t.Fatal(err)
		}
		if response.Type != "error" || response.Code != code {
			t.Fatalf("expected %s, got %s", code, response.Code)
		}
	}
	send(guest, map[string]any{"type": "join_custom_match", "custom_match_id": room})
	expectError(guest, "CUSTOM_MATCH_UNAVAILABLE")
	send(guest, map[string]any{"type": "join_custom_match", "invite_code": "C" + strings.Repeat("A", 42)})
	expectError(guest, CodeInvalidPayload)
	send(guest, map[string]any{"type": "join_custom_match", "invite_code": "T001AAAA"})
	expectError(guest, CodeInvalidPayload)
	send(host, map[string]any{"type": "rotate_custom_match_code", "custom_match_id": room})
	receive(host, "custom_match_updated")
	replacement := receive(host, "custom_match_invite")
	send(guest, map[string]any{"type": "join_custom_match", "invite_code": invite["invite_code"]})
	expectError(guest, "CUSTOM_MATCH_UNAVAILABLE")
	send(guest, map[string]any{"type": "join_custom_match", "invite_code": replacement["invite_code"]})
	receive(guest, "custom_match_updated")
	receive(host, "custom_match_updated")
	send(host, map[string]any{"type": "add_custom_match_bot", "custom_match_id": room, "team": 1})
	receive(host, "custom_match_updated")
	receive(guest, "custom_match_updated")
	send(host, map[string]any{"type": "leave_custom_match", "custom_match_id": room})
	receive(host, "custom_match_left")
	if got := receive(guest, "custom_match_updated")["host_id"]; got != guestID {
		t.Fatalf("transferred host: got %v, want %v", got, guestID)
	}
	send(guest, map[string]any{"type": "start_custom_match", "custom_match_id": room})
	ready = receive(guest, "custom_match_updated")
	send(guest, map[string]any{"type": "custom_match_ready", "custom_match_id": room, "ready_id": ready["ready_id"], "ready": true})
	result := receive(guest, "match_found")
	select {
	case request := <-allocator.requests:
		if len(request.Players) != 2 {
			t.Fatal("invalid allocation roster")
		}
		for _, player := range request.Players {
			isHost := player.PlayerID == guestID && !player.IsBot
			if player.IsRoomMaster != isHost {
				t.Fatal("only the transferred host should be room master")
			}
			if isHost && result["join_token"] != player.JoinToken {
				t.Fatal("host did not receive its own token")
			}
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	send(guest, map[string]any{"type": "list_custom_matches"})
	if got := receive(guest, "custom_match_list")["total"]; got != float64(0) {
		t.Fatalf("room remained listed: %v", got)
	}
	// The client can keep the WebSocket after the match is assigned.
	select {
	case <-time.After(1500 * time.Millisecond):
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	send(guest, map[string]any{"type": "ping"})
	receive(guest, "pong")
}
