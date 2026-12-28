package frontend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/director"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/alicebob/miniredis/v2"
	"github.com/coder/websocket"
)

// testRoomAuth coi access token là user_id; "#bad" và "#banned" bị từ chối khi xác thực.
type testRoomAuth struct {
	authCalls, statusCalls atomic.Int32
	failStatus             atomic.Bool
	// refuse giữ lỗi trả cho API trạng thái, theo user_id.
	refuse sync.Map
	// checked giữ session_id đã dùng để kiểm tra trạng thái, theo user_id.
	checked sync.Map
}

func testSession(userID string) string { return "session-" + userID }

func (a *testRoomAuth) Authenticate(_ context.Context, token string) (auth.Identity, error) {
	a.authCalls.Add(1)
	userID, flag, _ := strings.Cut(token, "#")
	switch flag {
	case "bad":
		return auth.Identity{}, auth.ErrInvalidToken
	case "banned":
		return auth.Identity{}, auth.ErrUserBanned
	case "down":
		return auth.Identity{}, auth.ErrAuthUnavailable
	}
	return auth.Identity{UserID: userID, SessionID: testSession(userID)}, nil
}

func (a *testRoomAuth) CheckStatus(_ context.Context, player auth.Identity, _ string) (auth.PlayerInfo, error) {
	a.statusCalls.Add(1)
	if a.failStatus.Load() {
		return auth.PlayerInfo{}, auth.ErrAuthUnavailable
	}
	if err, ok := a.refuse.Load(player.UserID); ok {
		return auth.PlayerInfo{}, err.(error)
	}
	a.checked.Store(player.UserID, player.SessionID)
	version := int64(7)
	return auth.PlayerInfo{UserID: player.UserID, UserData: json.RawMessage(`{"name":"` + player.UserID + `"}`), DataVersion: &version}, nil
}

func (a *testRoomAuth) CheckStatuses(ctx context.Context, players []auth.Identity, gameCode string) []auth.PlayerResult {
	out := make([]auth.PlayerResult, len(players))
	for i, player := range players {
		out[i].PlayerInfo, out[i].Err = a.CheckStatus(ctx, player, gameCode)
	}
	return out
}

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
	config := redisstore.GameConfig{GameID: "game", Status: "enabled", Modes: json.RawMessage("[]"),
		CustomMatchModes: json.RawMessage(`[{"mode_id":"duel","display_name":"Duel","enabled":true,"algorithm":"each_team_occupied","algorithm_config":{"players_per_team":2,"allow_bots":true},"ready_check_enabled":true,"ready_check_timeout_sec":30}]`)}
	if _, err := store.SetGameConfig(ctx, config); err != nil {
		t.Fatal(err)
	}
	cache := configcache.New(store, nil, time.Second, nil)
	if err := cache.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	allocator := testCustomMatchAllocator{make(chan director.AllocateRequest, 1)}
	verifier := &testRoomAuth{}
	connect := func() *websocket.Conn {
		t.Helper()
		server := NewServer(store, nil, cache, nil, verifier, Options{AuthEnabled: true, CustomMatchAllocator: allocator, WSIdleTimeout: time.Second, RateLimitIPPerMin: 100, RateLimitUserPerMin: 100}, nil)
		disconnected := make(chan struct{})
		httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			server.handleWS(w, r)
			close(disconnected)
		}))
		t.Cleanup(httpServer.Close)
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(httpServer.URL, "http"), testDialOptions())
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
	authenticate(t, ctx, host, "host")
	authenticate(t, ctx, guest, "guest")
	send := func(ws *websocket.Conn, body map[string]any) {
		t.Helper()
		body["game_code"] = "game"
		if err := writeTestCommand(ctx, ws, body); err != nil {
			t.Fatal(err)
		}
	}
	receive := func(ws *websocket.Conn, kind string) map[string]any {
		t.Helper()
		for {
			var body map[string]any
			if err := readTestMessage(ctx, ws, &body); err != nil {
				t.Fatal(err)
			}
			if body["type"] == "error" {
				t.Fatalf("unexpected error: %v", body["code"])
			}
			if members, ok := body["members"].([]any); ok {
				for _, member := range members {
					for _, field := range []string{"auth_session", "session", "user_data"} {
						if _, leaked := member.(map[string]any)[field]; leaked {
							t.Fatalf("%s sent to client", field)
						}
					}
				}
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
	if verifier.authCalls.Load() != 2 || verifier.statusCalls.Load() != 0 {
		t.Fatal("room commands must not call the account service")
	}

	send(host, map[string]any{"type": "kick_custom_match_member", "custom_match_id": room, "member_id": guestID})
	receive(guest, "custom_match_left")
	if got := len(receive(host, "custom_match_updated")["members"].([]any)); got != 1 {
		t.Fatalf("host roster size after kick: %d", got)
	}
	expectError := func(ws *websocket.Conn, code string) {
		t.Helper()
		var response ErrorMessage
		if err := readTestMessage(ctx, ws, &response); err != nil {
			t.Fatal(err)
		}
		if response.Type != "error" || response.Code != code {
			t.Fatalf("expected %s, got %s", code, response.Code)
		}
	}
	send(guest, map[string]any{"type": "join_custom_match", "custom_match_id": room})
	expectError(guest, "CUSTOM_MATCH_UNAVAILABLE")
	send(guest, map[string]any{"type": "join_custom_match", "invite_code": "C" + strings.Repeat("A", 42)})
	expectError(guest, CodeInvalidRequest)
	send(guest, map[string]any{"type": "join_custom_match", "invite_code": "T001AAAA"})
	expectError(guest, CodeInvalidRequest)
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
	verifier.failStatus.Store(true)
	send(guest, map[string]any{"type": "start_custom_match", "custom_match_id": room})
	ready = receive(guest, "custom_match_updated")
	send(guest, map[string]any{"type": "custom_match_ready", "custom_match_id": room, "ready_id": ready["ready_id"], "ready": true})
	if got := receive(guest, "custom_match_start_failed")["error_code"]; got != "CUSTOM_MATCH_ALLOCATION_FAILED" {
		t.Fatalf("start failure: %v", got)
	}
	if len(allocator.requests) != 0 {
		t.Fatal("allocated with an unverified player")
	}
	verifier.failStatus.Store(false)
	send(guest, map[string]any{"type": "start_custom_match", "custom_match_id": room})
	for ready = receive(guest, "custom_match_updated"); ready["state"] != customMatchReady; {
		ready = receive(guest, "custom_match_updated")
	}
	send(guest, map[string]any{"type": "custom_match_ready", "custom_match_id": room, "ready_id": ready["ready_id"], "ready": true})
	result := receive(guest, "match_found")
	select {
	case request := <-allocator.requests:
		if len(request.Players) != 2 {
			t.Fatal("invalid allocation roster")
		}
		for _, player := range request.Players {
			want := ""
			if !player.IsBot {
				want = `{"name":"` + player.PlayerID + `"}`
			}
			if string(player.UserData) != want || (player.DataVersion != nil) == player.IsBot {
				t.Fatal("unexpected user data")
			}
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
