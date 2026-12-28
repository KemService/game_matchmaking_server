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
)

// trackingAllocator ghi khóa trận như director.Allocator.
type trackingAllocator struct{ store *redisstore.Store }

func (a trackingAllocator) AllocateCustomMatch(ctx context.Context, req director.AllocateRequest) (*director.Allocation, error) {
	if err := a.store.SetMatchActive(ctx, req.MatchID, redisstore.ActiveMatch{ServerID: "srv"}); err != nil {
		return nil, err
	}
	return &director.Allocation{Host: "localhost", Port: 1234}, nil
}

type roomHarness struct {
	t      *testing.T
	ctx    context.Context
	store  *redisstore.Store
	server *Server
	url    string
}

func newRoomHarness(t *testing.T, opts Options) *roomHarness {
	t.Helper()
	redis := miniredis.RunT(t)
	store := redisstore.New(redisstore.Options{Addr: redis.Addr()})
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	t.Cleanup(cancel)
	if _, err := store.SetGameConfig(ctx, redisstore.GameConfig{GameID: "game", Status: "enabled",
		Modes:            json.RawMessage(`[{"mode_id":"five","display_name":"Five","enabled":true,"algorithm":"mmr","algorithm_config":{"players_per_team":2},"ready_check_enabled":false,"ready_check_timeout_sec":15}]`),
		TeamMatchModes:   json.RawMessage(`[{"mode_id":"party","display_name":"Party","enabled":true,"solo_mode_id":"five","algorithm":"team_mmr","algorithm_config":{}}]`),
		CustomMatchModes: json.RawMessage(`[{"mode_id":"duel","display_name":"Duel","enabled":true,"algorithm":"each_team_occupied","algorithm_config":{"players_per_team":2,"allow_bots":true},"ready_check_enabled":false,"ready_check_timeout_sec":30}]`),
	}); err != nil {
		t.Fatal(err)
	}
	cache := configcache.New(store, nil, time.Second, nil)
	if err := cache.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	opts.CustomMatchAllocator = trackingAllocator{store}
	opts.RateLimitIPPerMin, opts.RateLimitUserPerMin = 100, 100
	server := NewServer(store, nil, cache, nil, nil, opts, nil)
	httpServer := httptest.NewServer(http.HandlerFunc(server.handleWS))
	t.Cleanup(httpServer.Close)
	return &roomHarness{t: t, ctx: ctx, store: store, server: server, url: "ws" + strings.TrimPrefix(httpServer.URL, "http")}
}

func (h *roomHarness) dial() *websocket.Conn {
	h.t.Helper()
	ws, _, err := websocket.Dial(h.ctx, h.url, testDialOptions())
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() {
		if err := ws.CloseNow(); err != nil {
			h.t.Log(err)
		}
	})
	authenticate(h.t, h.ctx, ws, "")
	return ws
}

func (h *roomHarness) send(ws *websocket.Conn, body map[string]any) {
	h.t.Helper()
	body["game_code"] = "game"
	if err := writeTestCommand(h.ctx, ws, body); err != nil {
		h.t.Fatal(err)
	}
}

// until đọc tới sự kiện loại kind thỏa match.
func (h *roomHarness) until(ws *websocket.Conn, kind string, match func(map[string]any) bool) map[string]any {
	h.t.Helper()
	for {
		var body map[string]any
		if err := readTestMessage(h.ctx, ws, &body); err != nil {
			h.t.Fatalf("waiting for %s: %v", kind, err)
		}
		if body["type"] == kind && (match == nil || match(body)) {
			return body
		}
		if body["type"] == "error" {
			h.t.Fatalf("waiting for %s, got error %v", kind, body["code"])
		}
	}
}

func (h *roomHarness) rejected(ws *websocket.Conn, body map[string]any, code string) {
	h.t.Helper()
	h.send(ws, body)
	got := h.until(ws, "error", nil)["code"]
	if got != code {
		h.t.Fatalf("expected %s, got %v", code, got)
	}
}

func (h *roomHarness) sweep() {
	h.t.Helper()
	if err := h.server.sweepCustomMatches(h.ctx, "game"); err != nil {
		h.t.Fatal(err)
	}
}

func members(n int) func(map[string]any) bool {
	return func(m map[string]any) bool { return len(m["members"].([]any)) == n }
}

func TestCustomMatchExpires(t *testing.T) {
	h := newRoomHarness(t, Options{CustomMatchStartTimeout: 300 * time.Millisecond})
	host := h.dial()
	h.send(host, map[string]any{"type": "create_custom_match", "mode": "duel"})
	room := h.until(host, "custom_match_updated", nil)["custom_match_id"]
	h.sweep()
	h.send(host, map[string]any{"type": "change_custom_match_team", "custom_match_id": room, "team": 2})
	h.until(host, "custom_match_updated", nil)
	time.Sleep(350 * time.Millisecond)
	h.sweep()
	if reason := h.until(host, "custom_match_left", nil)["reason"]; reason != "expired" {
		t.Fatal(reason)
	}
	h.send(host, map[string]any{"type": "create_custom_match", "mode": "duel"})
	h.until(host, "custom_match_updated", nil)
}

func TestCustomMatchStaysForNextMatch(t *testing.T) {
	h := newRoomHarness(t, Options{MatchReturnTimeout: 500 * time.Millisecond})
	host, guest := h.dial(), h.dial()
	h.send(host, map[string]any{"type": "create_custom_match", "mode": "duel"})
	room := h.until(host, "custom_match_updated", nil)["custom_match_id"]
	code := h.until(host, "custom_match_invite", nil)["invite_code"]
	h.send(guest, map[string]any{"type": "join_custom_match", "invite_code": code})
	h.until(host, "custom_match_updated", members(2))
	// readyUp trả lời ready check mà start_custom_match vừa mở.
	readyUp := func(players ...*websocket.Conn) {
		t.Helper()
		id := h.until(host, "custom_match_updated", inState("ready"))["ready_id"]
		for _, ws := range players {
			h.send(ws, map[string]any{"type": "custom_match_ready", "custom_match_id": room, "ready_id": id, "ready": true})
		}
	}
	h.send(host, map[string]any{"type": "start_custom_match", "custom_match_id": room})
	readyUp(host, guest)
	match := h.until(host, "match_found", nil)["match_id"].(string)
	h.until(guest, "match_found", nil)

	start := map[string]any{"type": "start_custom_match", "custom_match_id": room}
	back := map[string]any{"type": "custom_match_return", "custom_match_id": room}
	h.rejected(host, start, "CUSTOM_MATCH_IN_PROGRESS")
	h.sweep()
	h.rejected(host, start, "CUSTOM_MATCH_IN_PROGRESS")
	// Chủ phòng quay về sớm và chờ; người còn lại chưa quay về.
	h.send(host, back)
	h.until(host, "custom_match_updated", func(m map[string]any) bool {
		return m["state"] == customMatchInMatch && m["members"].([]any)[0].(map[string]any)["away"] == false
	})

	if _, owned, err := h.store.EndMatch(h.ctx, match, "other"); err != nil || owned {
		t.Fatal("another server ended the match", err)
	}
	if _, owned, err := h.store.EndMatch(h.ctx, match, "srv"); err != nil || !owned {
		t.Fatal("match was not ended", err)
	}
	h.sweep()
	h.rejected(host, start, "CUSTOM_MATCH_START_CONDITIONS_NOT_MET")
	time.Sleep(550 * time.Millisecond)
	h.sweep()
	if reason := h.until(guest, "custom_match_left", nil)["reason"]; reason != "not_returned" {
		t.Fatal(reason)
	}
	h.until(host, "custom_match_updated", members(1))
	h.send(host, map[string]any{"type": "add_custom_match_bot", "custom_match_id": room})
	h.until(host, "custom_match_updated", members(2))
	h.send(host, start)
	readyUp(host)
	h.until(host, "match_found", nil)
}

func TestTeamMatchExpires(t *testing.T) {
	h := newRoomHarness(t, Options{TeamMatchSearchTimeout: 500 * time.Millisecond})
	host, guest := h.dial(), h.dial()
	h.send(host, map[string]any{"type": "create_team_match", "mode": "party"})
	code := h.until(host, "team_match_invite", nil)["invite_code"]
	h.send(guest, map[string]any{"type": "join_team_match", "invite_code": code})
	for _, ws := range []*websocket.Conn{host, guest} {
		if reason := h.until(ws, "team_match_left", nil)["reason"]; reason != "expired" {
			t.Fatal(reason)
		}
	}
	h.send(host, map[string]any{"type": "create_team_match", "mode": "party"})
	h.until(host, "team_match_invite", nil)
}

func TestTeamMatchStaysForNextMatch(t *testing.T) {
	h := newRoomHarness(t, Options{MatchReturnTimeout: 2 * time.Second, TeamMatchSearchTimeout: time.Minute})
	host, guest, late := h.dial(), h.dial(), h.dial()
	h.send(host, map[string]any{"type": "create_team_match", "mode": "party"})
	code := h.until(host, "team_match_invite", nil)["invite_code"].(string)
	h.send(guest, map[string]any{"type": "join_team_match", "invite_code": code})
	h.until(guest, "team_match_updated", members(2))

	// Đặt đội vào trận như sau khi nhận match_found.
	if err := h.store.SetMatchActive(h.ctx, "match", redisstore.ActiveMatch{ServerID: "srv"}); err != nil {
		t.Fatal(err)
	}
	team := &teamMatch{game: "game", roomID: code}
	if err := team.update(h.ctx, h.server, func(room *teamMatchRoom) (bool, error) {
		room.MatchID = "match"
		for i := range room.Members {
			room.Members[i].Away = true
		}
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	// Trưởng đội quay về sớm và chờ.
	h.send(host, map[string]any{"type": "team_match_return"})
	h.until(host, "team_match_updated", func(m map[string]any) bool {
		return m["in_match"] == true && m["members"].([]any)[0].(map[string]any)["away"] == false
	})
	h.rejected(host, map[string]any{"type": "find_team_match"}, "TEAM_MATCH_IN_PROGRESS")
	h.rejected(late, map[string]any{"type": "join_team_match", "invite_code": code}, "TEAM_MATCH_IN_PROGRESS")

	if _, owned, err := h.store.EndMatch(h.ctx, "match", "srv"); err != nil || !owned {
		t.Fatal("match was not ended", err)
	}
	h.until(host, "team_match_updated", func(m map[string]any) bool { return m["in_match"] == false })
	if reason := h.until(guest, "team_match_left", nil)["reason"]; reason != "not_returned" {
		t.Fatal(reason)
	}
	h.until(host, "team_match_updated", members(1))
}

func TestSearchPausesRoomExpiry(t *testing.T) {
	near := func(got int64, want time.Duration) bool {
		left := time.Until(time.UnixMilli(got))
		return left > want-time.Second && left <= want
	}
	room := &teamMatchRoom{Members: []teamMatchMember{{Ready: true}}}
	room.refreshDeadlines(time.Minute)
	room.ExpiresAt = deadlineAfter(20 * time.Second)
	room.Search = &teamMatchSearch{}
	room.refreshDeadlines(time.Minute)
	if room.ExpiresAt != 0 {
		t.Fatal("search must not count towards expiry")
	}
	room.Search = nil
	room.refreshDeadlines(time.Minute)
	if !near(room.ExpiresAt, 20*time.Second) {
		t.Fatal("cancelled search must resume the remaining time")
	}
	room.Search, room.MatchID = &teamMatchSearch{}, "match"
	room.refreshDeadlines(time.Minute)
	room.Search, room.MatchID = nil, ""
	room.refreshDeadlines(time.Minute)
	if !near(room.ExpiresAt, time.Minute) {
		t.Fatal("a played match must reset the expiry")
	}

	custom := &customMatch{ExpiresAt: deadlineAfter(20 * time.Second)}
	custom.pauseExpiry()
	if custom.ExpiresAt != 0 {
		t.Fatal("starting must not count towards expiry")
	}
	custom.resetReady()
	if !near(custom.ExpiresAt, 20*time.Second) {
		t.Fatal("failed start must resume the remaining time")
	}
}
