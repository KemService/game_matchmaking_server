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
	"github.com/KemNetServices/game_matchmaking_server/internal/matchfunction"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/KemNetServices/game_matchmaking_server/internal/tickets"
	"github.com/alicebob/miniredis/v2"
	"github.com/coder/websocket"
)

type tokenClient struct {
	t   *testing.T
	ctx context.Context
	ws  *websocket.Conn
}

func (c tokenClient) send(body map[string]any) {
	c.t.Helper()
	body["game_id"] = "game"
	if err := writeTestCommand(c.ctx, c.ws, body); err != nil {
		c.t.Fatal(err)
	}
}

// receive bỏ qua sự kiện khác loại nhưng không bỏ qua lỗi.
func (c tokenClient) receive(kind string) map[string]any {
	c.t.Helper()
	for {
		var body map[string]any
		if err := readTestMessage(c.ctx, c.ws, &body); err != nil {
			c.t.Fatal(err)
		}
		if body["type"] == kind {
			return body
		}
		if body["type"] == "error" {
			c.t.Fatalf("unexpected error: %v", body["code"])
		}
	}
}

func (c tokenClient) expectError(code string) {
	c.t.Helper()
	for {
		var body map[string]any
		if err := readTestMessage(c.ctx, c.ws, &body); err != nil {
			c.t.Fatal(err)
		}
		if body["type"] == "error" {
			if body["code"] != code {
				c.t.Fatalf("error = %v, want %s", body["code"], code)
			}
			return
		}
	}
}

// expectClosed đọc đến khi server đóng kết nối.
func (c tokenClient) expectClosed() {
	c.t.Helper()
	for {
		if _, err := readTestRaw(c.ctx, c.ws); err != nil {
			if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
				c.t.Fatalf("close: %v", err)
			}
			return
		}
	}
}

func tokenTestServer(t *testing.T, verifier *testRoomAuth, allocator testCustomMatchAllocator, configure ...func(*Options)) func() tokenClient {
	t.Helper()
	redis := miniredis.RunT(t)
	store := redisstore.New(redisstore.Options{Addr: redis.Addr()})
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	_, err := store.SetGameConfig(ctx, redisstore.GameConfig{GameID: "game", Status: "enabled",
		Modes:            json.RawMessage(`[{"mode_id":"five","display_name":"Five","enabled":true,"algorithm":"mmr","algorithm_config":{"players_per_team":2},"ready_check_enabled":false,"ready_check_timeout_sec":15}]`),
		TeamMatchModes:   json.RawMessage(`[{"mode_id":"party","display_name":"Party","enabled":true,"solo_mode_id":"five","algorithm":"team_mmr","algorithm_config":{}}]`),
		CustomMatchModes: json.RawMessage(`[{"mode_id":"duel","display_name":"Duel","enabled":true,"algorithm":"each_team_occupied","algorithm_config":{"players_per_team":2,"allow_bots":true},"ready_check_enabled":true,"ready_check_timeout_sec":30}]`)})
	if err != nil {
		t.Fatal(err)
	}
	cache := configcache.New(store, nil, time.Second, nil)
	if err := cache.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	om := &teamMatchTestOpenMatch{service: matchfunction.NewService(cache, nil)}
	options := Options{AuthEnabled: true, CustomMatchAllocator: allocator, TicketStateTTL: time.Minute, RateLimitIPPerMin: 100, RateLimitUserPerMin: 100}
	for _, apply := range configure {
		apply(&options)
	}
	server := NewServer(store, tickets.NewStore(store, time.Minute), cache, om, verifier, options, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(server.handleWS))
	t.Cleanup(httpServer.Close)
	return func() tokenClient {
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(httpServer.URL, "http"), testDialOptions())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := ws.CloseNow(); err != nil {
				t.Log(err)
			}
		})
		return tokenClient{t: t, ctx: ctx, ws: ws}
	}
}

func TestCustomMatchUsesRefreshedTokens(t *testing.T) {
	verifier := &testRoomAuth{}
	allocator := testCustomMatchAllocator{make(chan director.AllocateRequest, 1)}
	dial := tokenTestServer(t, verifier, allocator)
	host, guest := dial(), dial()

	host.send(map[string]any{"type": "create_custom_match", "mode": "duel", "token": "host#1"})
	room := host.receive("custom_match_updated")["custom_match_id"]
	invite := host.receive("custom_match_invite")["invite_code"]
	guest.send(map[string]any{"type": "join_custom_match", "invite_code": invite, "token": "guest#1"})
	guest.receive("custom_match_updated")

	// Token sai hoặc của người khác bị từ chối, kết nối và chỗ trong phòng được giữ.
	for _, token := range []string{"guest#bad", "intruder#1"} {
		guest.send(map[string]any{"type": "leave_custom_match", "custom_match_id": room, "token": token})
		guest.expectError(CodeInvalidToken)
	}

	host.send(map[string]any{"type": "start_custom_match", "custom_match_id": room, "token": "host#2"})
	ready := host.receive("custom_match_updated")
	for ready["state"] != customMatchReady {
		ready = host.receive("custom_match_updated")
	}
	for client, token := range map[tokenClient]string{host: "host#3", guest: "guest#2"} {
		client.send(map[string]any{"type": "custom_match_ready", "custom_match_id": room, "ready_id": ready["ready_id"], "ready": true, "token": token})
	}
	host.receive("match_found")
	guest.receive("match_found")

	for user, want := range map[string]string{"host": "host#3", "guest": "guest#2"} {
		if got, _ := verifier.dataReads.Load(user); got != want {
			t.Errorf("%s user data came from %v, want %s", user, got, want)
		}
	}
}

func TestCustomMatchForwardsClientUserData(t *testing.T) {
	allocator := testCustomMatchAllocator{make(chan director.AllocateRequest, 1)}
	dial := tokenTestServer(t, &testRoomAuth{}, allocator, func(o *Options) { o.AuthEnabled = false })
	host, guest := dial(), dial()

	host.send(map[string]any{"type": "create_custom_match", "mode": "duel", "user_data": []int{1}})
	host.expectError(CodeInvalidRequest)
	host.send(map[string]any{"type": "create_custom_match", "mode": "duel", "user_data": map[string]any{"rank": "gold"}})
	room := host.receive("custom_match_updated")["custom_match_id"]
	invite := host.receive("custom_match_invite")["invite_code"]
	guest.send(map[string]any{"type": "join_custom_match", "invite_code": invite})
	for _, member := range guest.receive("custom_match_updated")["members"].([]any) {
		if _, leaked := member.(map[string]any)["user_data"]; leaked {
			t.Fatal("user_data sent to client")
		}
	}
	host.send(map[string]any{"type": "start_custom_match", "custom_match_id": room})
	ready := host.receive("custom_match_updated")
	for ready["state"] != customMatchReady {
		ready = host.receive("custom_match_updated")
	}
	for _, client := range []tokenClient{host, guest} {
		client.send(map[string]any{"type": "custom_match_ready", "custom_match_id": room, "ready_id": ready["ready_id"], "ready": true})
	}
	host.receive("match_found")

	request := <-allocator.requests
	var got []string
	for _, player := range request.Players {
		if player.DataVersion != nil {
			t.Fatal("client data must not have a version")
		}
		got = append(got, string(player.UserData))
	}
	if len(got) != 2 || got[0] != `{"rank":"gold"}` || got[1] != "" {
		t.Fatalf("user data = %v", got)
	}
}

func TestTeamMatchSearchUsesRefreshedToken(t *testing.T) {
	verifier := &testRoomAuth{}
	dial := tokenTestServer(t, verifier, testCustomMatchAllocator{})
	host, guest := dial(), dial()
	host.send(map[string]any{"type": "create_team_match", "mode": "party", "token": "host#1"})
	invite := host.receive("team_match_invite")["invite_code"]
	guest.send(map[string]any{"type": "join_team_match", "invite_code": invite, "token": "guest#1"})
	guest.receive("team_match_updated")
	host.send(map[string]any{"type": "find_team_match"})
	var id any
	for id == nil || id == "" {
		id = guest.receive("team_match_updated")["ready_id"]
	}
	// Token mới đi kèm ready, kể cả ở lượt tìm đầu tiên.
	guest.send(map[string]any{"type": "team_match_ready", "ready_id": id, "ready": true, "token": "guest#2"})
	host.send(map[string]any{"type": "team_match_ready", "ready_id": id, "ready": true, "token": "host#2"})
	host.receive("queued")
	guest.receive("queued")
	for user, want := range map[string]string{"host": "host#2", "guest": "guest#2"} {
		if got, _ := verifier.dataReads.Load(user); got != want {
			t.Errorf("%s search used %v, want %s", user, got, want)
		}
	}
}

func TestSoloMatchKeepsConnectionAfterInvalidToken(t *testing.T) {
	verifier := &testRoomAuth{}
	dial := tokenTestServer(t, verifier, testCustomMatchAllocator{})
	player := dial()
	find := func(token string) {
		t.Helper()
		player.send(map[string]any{"type": "find_solo_match", "mode": "five", "token": token})
	}
	find("solo#1")
	ticket := player.receive("queued")["ticket_id"]
	// cancel_solo_match không nhận game_id.
	if err := writeTestCommand(player.ctx, player.ws, map[string]any{"type": "cancel_solo_match", "ticket_id": ticket}); err != nil {
		t.Fatal(err)
	}
	player.receive("canceled")

	find("solo#bad")
	player.expectError(CodeInvalidToken)
	find("solo#2")
	player.receive("queued")
	if got, _ := verifier.dataReads.Load("solo"); got != "solo#2" {
		t.Fatalf("search used %v", got)
	}

	find("solo#banned")
	player.expectClosed()
}

func TestFirstAuthenticationStillClosesOnInvalidToken(t *testing.T) {
	player := tokenTestServer(t, &testRoomAuth{}, testCustomMatchAllocator{})()
	player.send(map[string]any{"type": "find_solo_match", "mode": "five", "token": "solo#bad"})
	player.expectError(CodeInvalidToken)
	player.expectClosed()
}
