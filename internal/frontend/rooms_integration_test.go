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

type testRoomAllocator struct{ requests chan director.AllocateRequest }

func (a testRoomAllocator) AllocateRoom(_ context.Context, request director.AllocateRequest) (*director.Allocation, error) {
	a.requests <- request
	return &director.Allocation{Host: "localhost", Port: 1234}, nil
}

func TestCustomRoomReadyAndBotAcrossFrontends(t *testing.T) {
	redis := miniredis.RunT(t)
	store := redisstore.New(redisstore.Options{Addr: redis.Addr()})
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	config := redisstore.GameConfig{GameID: "game", Status: "enabled", RoomsEnabled: true, AutoMatchDisabled: true,
		RoomModes: json.RawMessage(`[{"mode_id":"duel","display_name":"Duel","enabled":true,"algorithm":"each_team_occupied","algorithm_config":{"players_per_team":2,"allow_bots":true},"ready_check_enabled":true,"ready_check_timeout_sec":30}]`)}
	if _, err := store.SetGameConfig(ctx, config); err != nil {
		t.Fatal(err)
	}
	cache := configcache.New(store, nil, time.Second, nil)
	if err := cache.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	allocator := testRoomAllocator{make(chan director.AllocateRequest, 1)}
	connect := func() *websocket.Conn {
		t.Helper()
		server := NewServer(store, nil, cache, nil, nil, Options{RoomAllocator: allocator, RateLimitIPPerMin: 100, RateLimitUserPerMin: 100}, nil)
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
	send(host, map[string]any{"type": "create_room", "mode": "duel", "public": true})
	snapshot := receive(host, "room_updated")
	room := snapshot["room_id"]
	invite := receive(host, "room_invite")
	send(guest, map[string]any{"type": "list_rooms", "page": 1, "page_size": 1})
	listing := receive(guest, "room_list")
	if listing["total"] != float64(1) {
		t.Fatalf("public room count: %v", listing["total"])
	}
	send(guest, map[string]any{"type": "join_room", "invite_code": invite["invite_code"]})
	joined := receive(guest, "room_updated")
	guestID := joined["members"].([]any)[1].(map[string]any)["member_id"]
	if got := len(receive(host, "room_updated")["members"].([]any)); got != 2 {
		t.Fatalf("host roster size: %d", got)
	}
	send(host, map[string]any{"type": "start_room", "room_id": room})
	ready := receive(host, "room_updated")
	if ready["state"] != roomReady {
		t.Fatalf("state: %v", ready["state"])
	}
	send(guest, map[string]any{"type": "room_ready", "room_id": room, "ready_id": ready["ready_id"], "ready": false})
	if got := receive(host, "room_updated")["state"]; got != roomWaiting {
		t.Fatalf("state after decline: %v", got)
	}

	send(host, map[string]any{"type": "kick_room_member", "room_id": room, "member_id": guestID})
	receive(guest, "room_left")
	if got := len(receive(host, "room_updated")["members"].([]any)); got != 1 {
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
	send(guest, map[string]any{"type": "join_room", "room_id": room})
	expectError(guest, "ROOM_UNAVAILABLE")
	send(host, map[string]any{"type": "rotate_room_code", "room_id": room})
	receive(host, "room_updated")
	replacement := receive(host, "room_invite")
	send(guest, map[string]any{"type": "join_room", "invite_code": invite["invite_code"]})
	expectError(guest, "ROOM_UNAVAILABLE")
	send(guest, map[string]any{"type": "join_room", "invite_code": replacement["invite_code"]})
	receive(guest, "room_updated")
	receive(host, "room_updated")
	send(guest, map[string]any{"type": "leave_room", "room_id": room})
	receive(guest, "room_left")
	receive(host, "room_updated")
	send(host, map[string]any{"type": "add_room_bot", "room_id": room})
	receive(host, "room_updated")
	send(host, map[string]any{"type": "start_room", "room_id": room})
	ready = receive(host, "room_updated")
	send(host, map[string]any{"type": "room_ready", "room_id": room, "ready_id": ready["ready_id"], "ready": true})
	result := receive(host, "match_found")
	select {
	case request := <-allocator.requests:
		if len(request.Players) != 2 || !request.Players[1].IsBot || !request.Players[0].IsRoomMaster {
			t.Fatal("invalid allocation roster")
		}
		if result["join_token"] != request.Players[0].JoinToken {
			t.Fatal("host did not receive its own token")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	send(guest, map[string]any{"type": "list_rooms"})
	if got := receive(guest, "room_list")["total"]; got != float64(0) {
		t.Fatalf("room remained listed: %v", got)
	}
}
