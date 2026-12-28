package frontend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/coder/websocket"

	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

func TestListModes(t *testing.T) {
	redis := miniredis.RunT(t)
	store := redisstore.New(redisstore.Options{Addr: redis.Addr()})
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	solo := func(id string, enabled string) string {
		return `{"mode_id":"` + id + `","display_name":"Solo ` + id + `","enabled":` + enabled + `,"algorithm":"mmr","algorithm_config":{"players_per_team":2},"ready_check_enabled":false,"ready_check_timeout_sec":15}`
	}
	team := func(id, soloID, enabled string) string {
		return `{"mode_id":"` + id + `","display_name":"Team ` + id + `","enabled":` + enabled + `,"solo_mode_id":"` + soloID + `","algorithm":"team_mmr","algorithm_config":{}}`
	}
	custom := func(id, enabled string) string {
		return `{"mode_id":"` + id + `","display_name":"Room ` + id + `","enabled":` + enabled + `,"algorithm":"each_team_occupied","algorithm_config":{"players_per_team":2,"allow_bots":true}}`
	}
	for _, config := range []redisstore.GameConfig{
		{
			GameID: "game", GameCode: "chess", Status: "enabled",
			Modes:            json.RawMessage(`[` + solo("five", "true") + `,` + solo("off", "false") + `,` + solo("duo", "true") + `]`),
			TeamMatchModes:   json.RawMessage(`[` + team("party", "five", "true") + `,` + team("hidden", "five", "false") + `,` + team("orphan", "off", "true") + `]`),
			CustomMatchModes: json.RawMessage(`[` + custom("duel", "true") + `,` + custom("closed", "false") + `]`),
		},
		{GameID: "empty", Status: "enabled", Modes: json.RawMessage(`[]`)},
		{GameID: "stopped", Status: "disabled", Modes: json.RawMessage(`[]`)},
	} {
		if _, err := store.SetGameConfig(ctx, config); err != nil {
			t.Fatal(err)
		}
	}
	cache := configcache.New(store, nil, time.Second, nil)
	if err := cache.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	server := NewServer(store, nil, cache, nil, &testRoomAuth{}, Options{AuthEnabled: true, RateLimitIPPerMin: 100, RateLimitUserPerMin: 100}, nil)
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
			t.Error("websocket cleanup timed out")
		}
	})
	authenticate(t, ctx, ws, "player")

	send := func(body map[string]any) {
		t.Helper()
		if err := writeTestCommand(ctx, ws, body); err != nil {
			t.Fatal(err)
		}
	}
	// receive bỏ qua các sự kiện khác, ví dụ trạng thái team.
	receive := func(kind string) map[string]any {
		t.Helper()
		for {
			var body map[string]any
			if err := readTestMessage(ctx, ws, &body); err != nil {
				t.Fatal(err)
			}
			if body["type"] == kind {
				return body
			}
			if body["type"] == "error" {
				t.Fatalf("unexpected error: %v", body["code"])
			}
		}
	}
	list := func(command, game string, want ...string) {
		t.Helper()
		send(map[string]any{"type": command, "game_code": game})
		body := receive("mode_list")
		got := []string{}
		items, ok := body["items"].([]any)
		if !ok {
			t.Fatalf("%s %s: items is not an array: %v", command, game, body["items"])
		}
		for _, item := range items {
			fields := item.(map[string]any)
			got = append(got, fields["mode_id"].(string)+"/"+fields["display_name"].(string))
		}
		if body["game_code"] != game || !reflect.DeepEqual(got, append([]string{}, want...)) {
			t.Fatalf("%s %s: got %v, want %v", command, game, got, want)
		}
	}
	listAll := func() {
		t.Helper()
		list("list_solo_match_modes", "chess", "five/Solo five", "duo/Solo duo")
		list("list_team_match_modes", "chess", "party/Team party")
		list("list_custom_match_modes", "chess", "duel/Room duel")
	}

	listAll()
	// game_code không phân biệt hoa thường; response luôn trả mã đã lưu.
	for command, kind := range map[string]string{"list_solo_match_modes": "mode_list", "list_custom_matches": "custom_match_list"} {
		send(map[string]any{"type": command, "game_code": "ChEsS"})
		if body := receive(kind); body["game_code"] != "chess" {
			t.Fatalf("%s: got game_code %v", command, body["game_code"])
		}
	}
	for _, command := range []string{"list_solo_match_modes", "list_team_match_modes", "list_custom_match_modes"} {
		list(command, "empty")
	}
	for _, rejected := range []struct {
		body map[string]any
		code string
	}{
		{map[string]any{"game_code": "missing"}, CodeGameNotFound},
		{map[string]any{"game_code": "stopped"}, CodeGameDisabled},
		{map[string]any{"game_code": " "}, CodeInvalidRequest},
		{map[string]any{"game_code": 1}, CodeInvalidRequest},
		{map[string]any{"game_code": "chess", "mode": "five"}, CodeInvalidRequest},
		{map[string]any{"game_code": "game"}, CodeGameNotFound},
		{map[string]any{"game_id": "game"}, CodeInvalidRequest},
	} {
		rejected.body["type"] = "list_solo_match_modes"
		send(rejected.body)
		if got := receive("error")["code"]; got != rejected.code {
			t.Fatalf("%v: got %v, want %s", rejected.body, got, rejected.code)
		}
	}

	send(map[string]any{"type": "create_team_match", "game_code": "chess", "mode": "party"})
	// Sự kiện chỉ mang game_code, không lộ game_id nội bộ.
	state := receive("team_match_updated")
	if _, leaked := state["game_id"]; leaked || state["game_code"] != "chess" {
		t.Fatalf("team state: %v", state)
	}
	listAll()
}
