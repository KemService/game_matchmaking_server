package frontend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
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
	body["game_code"] = "game"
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

// tokenTestServer trả hàm mở kết nối. Truyền token thì kết nối được xác thực trước.
func tokenTestServer(t *testing.T, verifier *testRoomAuth, allocator testCustomMatchAllocator, configure ...func(*Options)) (func(token ...string) tokenClient, *redisstore.Store) {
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
	return func(token ...string) tokenClient {
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(httpServer.URL, "http"), testDialOptions())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := ws.CloseNow(); err != nil {
				t.Log(err)
			}
		})
		if len(token) > 0 {
			authenticate(t, ctx, ws, token[0])
		}
		return tokenClient{t: t, ctx: ctx, ws: ws}
	}, store
}

// command gửi lệnh không kèm game_id.
func (c tokenClient) command(body map[string]any) {
	c.t.Helper()
	if err := writeTestCommand(c.ctx, c.ws, body); err != nil {
		c.t.Fatal(err)
	}
}

func TestAuthenticationComesFirst(t *testing.T) {
	verifier := &testRoomAuth{}
	dial, _ := tokenTestServer(t, verifier, testCustomMatchAllocator{})
	player := dial()

	player.send(map[string]any{"type": "find_solo_match", "mode": "five"})
	player.expectError(CodeNotAuthenticated)
	player.command(map[string]any{"type": "cancel_solo_match"})
	player.expectError(CodeNotAuthenticated)
	player.command(map[string]any{"type": "authenticate"})
	player.expectError(CodeInvalidRequest)
	// Lỗi tạm thời của Account Service cho phép thử lại.
	player.command(map[string]any{"type": "authenticate", "access_token": "solo#down"})
	player.expectError(CodeInternalError)
	authenticate(t, player.ctx, player.ws, "solo")
	player.command(map[string]any{"type": "authenticate", "access_token": "other"})
	player.expectError(CodeAlreadyAuthenticated)
	if got := verifier.authCalls.Load(); got != 2 {
		t.Fatalf("authenticate calls = %d", got)
	}

	for token, code := range map[string]string{"solo#bad": CodeInvalidToken, "solo#banned": CodeUserBanned} {
		rejected := dial()
		rejected.command(map[string]any{"type": "authenticate", "access_token": token})
		rejected.expectError(code)
		rejected.expectClosed()
	}
}

func TestAuthenticationDeadline(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		dial, _ := tokenTestServer(t, &testRoomAuth{}, testCustomMatchAllocator{}, func(o *Options) {
			o.AuthEnabled, o.WSAuthTimeout = enabled, 300*time.Millisecond
		})
		idle := dial()
		// PING không gia hạn thời gian xác thực.
		idle.command(map[string]any{"type": "ping"})
		idle.receive("pong")
		idle.expectClosed()

		token := ""
		if enabled {
			token = "solo"
		}
		player := dial(token)
		time.Sleep(400 * time.Millisecond)
		player.command(map[string]any{"type": "ping"})
		player.receive("pong")
	}
}

func TestSoloMatchChecksStatus(t *testing.T) {
	verifier := &testRoomAuth{}
	dial, _ := tokenTestServer(t, verifier, testCustomMatchAllocator{})
	player := dial("solo")
	find := func() { player.send(map[string]any{"type": "find_solo_match", "mode": "five"}) }

	// Game bị tắt và lỗi tạm thời không ngắt kết nối.
	verifier.refuse.Store("solo", auth.ErrGameDisabled)
	find()
	player.expectError(CodeGameDisabled)
	verifier.refuse.Store("solo", auth.ErrAuthUnavailable)
	find()
	player.expectError(CodeInternalError)

	verifier.refuse.Delete("solo")
	find()
	ticket := player.receive("queued")["ticket_id"]
	if got, _ := verifier.checked.Load("solo"); got != testSession("solo") {
		t.Fatalf("status checked with session %v", got)
	}
	player.command(map[string]any{"type": "cancel_solo_match", "ticket_id": ticket})
	player.receive("canceled")

	for code, refusal := range map[string]error{CodeInvalidToken: auth.ErrInvalidToken, CodeUserBanned: auth.ErrUserBanned, CodeAccountArchived: auth.ErrAccountRemoved} {
		verifier.refuse.Delete("solo")
		player = dial("solo")
		verifier.refuse.Store("solo", refusal)
		find()
		player.expectError(code)
		player.expectClosed()
	}
}

// openTeamReady tạo đội hai người, mở lượt ready và trả ready_id.
func openTeamReady(host, guest tokenClient) any {
	host.t.Helper()
	host.send(map[string]any{"type": "create_team_match", "mode": "party"})
	invite := host.receive("team_match_invite")["invite_code"]
	guest.send(map[string]any{"type": "join_team_match", "invite_code": invite})
	guest.receive("team_match_updated")
	host.send(map[string]any{"type": "find_team_match"})
	var id any
	for id == nil || id == "" {
		id = guest.receive("team_match_updated")["ready_id"]
	}
	return id
}

func TestTeamMatchSearchChecksStatus(t *testing.T) {
	verifier := &testRoomAuth{}
	dial, _ := tokenTestServer(t, verifier, testCustomMatchAllocator{})
	host, guest := dial("host"), dial("guest")
	id := openTeamReady(host, guest)
	if verifier.statusCalls.Load() != 0 {
		t.Fatal("status checked before the search")
	}
	for _, client := range []tokenClient{guest, host} {
		client.send(map[string]any{"type": "team_match_ready", "ready_id": id, "ready": true})
	}
	host.receive("queued")
	guest.receive("queued")
	for _, user := range []string{"host", "guest"} {
		if got, _ := verifier.checked.Load(user); got != testSession(user) {
			t.Errorf("%s checked with session %v", user, got)
		}
	}
}

// Người ready cuối cùng bắt đầu lượt tìm và nhận lỗi trong Response, người khác chỉ
// thấy start_error, nên test ép thứ tự ready thay vì để hai kết nối chạy đua.
func TestTeamMatchDisconnectsRefusedMember(t *testing.T) {
	for name, hostLast := range map[string]bool{"host ready last": true, "refused member ready last": false} {
		t.Run(name, func(t *testing.T) {
			verifier := &testRoomAuth{}
			dial, _ := tokenTestServer(t, verifier, testCustomMatchAllocator{})
			host, guest := dial("host"), dial("guest")
			id := openTeamReady(host, guest)
			verifier.refuse.Store("guest", auth.ErrUserBanned)
			ready := map[string]any{"type": "team_match_ready", "ready_id": id, "ready": true}
			first, last, firstIndex := host, guest, 0
			if hostLast {
				first, last, firstIndex = guest, host, 1
			}
			first.send(ready)
			for {
				// Sự kiện cũ còn trong hàng đợi của host có thể chỉ có một thành viên.
				members := last.receive("team_match_updated")["members"].([]any)
				if len(members) == 2 && members[firstIndex].(map[string]any)["ready"] == true {
					break
				}
			}
			last.send(ready)
			guest.expectClosed()

			// Response lỗi và sự kiện phòng do hai goroutine gửi, thứ tự không cố định.
			gotError, gotRoom := !hostLast, false
			for !gotError || !gotRoom {
				var body map[string]any
				if err := readTestMessage(host.ctx, host.ws, &body); err != nil {
					t.Fatal(err)
				}
				switch body["type"] {
				case "error":
					if !hostLast || body["code"] != "TEAM_MATCH_CONDITIONS_NOT_MET" {
						t.Fatalf("unexpected error: %v", body["code"])
					}
					gotError = true
				case "team_match_updated":
					if len(body["members"].([]any)) == 1 && body["start_error"] == "TEAM_MATCH_CONDITIONS_NOT_MET" {
						gotRoom = true
					}
				}
			}
		})
	}
}

func TestCustomMatchStartChecksStatus(t *testing.T) {
	verifier := &testRoomAuth{}
	allocator := testCustomMatchAllocator{make(chan director.AllocateRequest, 1)}
	dial, store := tokenTestServer(t, verifier, allocator)
	host, guest := dial("host"), dial("guest")

	host.send(map[string]any{"type": "create_custom_match", "mode": "duel"})
	room := host.receive("custom_match_updated")["custom_match_id"]
	invite := host.receive("custom_match_invite")["invite_code"]
	guest.send(map[string]any{"type": "join_custom_match", "invite_code": invite})
	guest.receive("custom_match_updated")
	stored, err := store.Client().Get(host.ctx, customMatchKey("game")).Result()
	if err != nil || !strings.Contains(stored, testSession("guest")) || strings.Contains(stored, "access_token") {
		t.Fatalf("stored room: %s, %v", stored, err)
	}
	start := func() {
		host.send(map[string]any{"type": "start_custom_match", "custom_match_id": room})
		ready := host.receive("custom_match_updated")
		for ready["state"] != customMatchReady {
			ready = host.receive("custom_match_updated")
		}
		for _, client := range []tokenClient{host, guest} {
			client.send(map[string]any{"type": "custom_match_ready", "custom_match_id": room, "ready_id": ready["ready_id"], "ready": true})
		}
	}

	// Người bị từ chối rời phòng và bị ngắt, người còn lại được báo.
	verifier.refuse.Store("guest", auth.ErrInvalidToken)
	start()
	if reason := guest.receive("custom_match_left")["reason"]; reason != "invalid_token" {
		t.Fatalf("reason = %v", reason)
	}
	guest.expectClosed()
	if code := host.receive("custom_match_start_failed")["error_code"]; code != "CUSTOM_MATCH_ALLOCATION_FAILED" {
		t.Fatalf("start failure: %v", code)
	}
	if len(allocator.requests) != 0 {
		t.Fatal("allocated with a refused player")
	}

	verifier.refuse.Delete("guest")
	guest = dial("guest")
	guest.send(map[string]any{"type": "join_custom_match", "invite_code": invite})
	guest.receive("custom_match_updated")
	start()
	host.receive("match_found")
	request := <-allocator.requests
	for _, player := range request.Players {
		if string(player.UserData) != `{"name":"`+player.PlayerID+`"}` || player.DataVersion == nil {
			t.Fatalf("unexpected user data %s", player.UserData)
		}
	}
}

func TestCustomMatchForwardsClientUserData(t *testing.T) {
	allocator := testCustomMatchAllocator{make(chan director.AllocateRequest, 1)}
	dial, _ := tokenTestServer(t, &testRoomAuth{}, allocator, func(o *Options) { o.AuthEnabled = false })
	host, guest := dial(""), dial("")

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
