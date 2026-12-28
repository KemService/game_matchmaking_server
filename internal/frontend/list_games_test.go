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

func TestListGames(t *testing.T) {
	enabled := []redisstore.GameConfig{
		// game_id ngược thứ tự game_code để kiểm tra việc sắp xếp.
		{GameID: "id-1", GameCode: "go", Name: "Go", Status: "enabled"},
		{GameID: "id-2", GameCode: "chess", Name: "Chess", Status: "enabled"},
		{GameID: "id-3", GameCode: "stopped", Name: "Stopped", Status: "disabled"},
	}
	for _, tc := range []struct {
		name    string
		configs []redisstore.GameConfig
		want    []any
	}{
		{"enabled games", enabled, []any{
			map[string]any{"game_code": "chess", "name": "Chess"},
			map[string]any{"game_code": "go", "name": "Go"},
		}},
		{"no games", nil, []any{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			redis := miniredis.RunT(t)
			store := redisstore.New(redisstore.Options{Addr: redis.Addr()})
			t.Cleanup(func() {
				if err := store.Close(); err != nil {
					t.Error(err)
				}
			})
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()

			for _, config := range tc.configs {
				config.Modes = json.RawMessage(`[]`)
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

			send := func(body map[string]any) map[string]any {
				t.Helper()
				if err := writeTestCommand(ctx, ws, body); err != nil {
					t.Fatal(err)
				}
				var response map[string]any
				if err := readTestMessage(ctx, ws, &response); err != nil {
					t.Fatal(err)
				}
				return response
			}

			if got := send(map[string]any{"type": "list_games"}); got["code"] != CodeNotAuthenticated {
				t.Fatalf("before authenticate: %v", got)
			}
			authenticate(t, ctx, ws, "player")

			want := map[string]any{"type": "game_list", "items": tc.want}
			if got := send(map[string]any{"type": "list_games"}); !reflect.DeepEqual(got, want) {
				t.Fatalf("got %v, want %v", got, want)
			}
			if got := send(map[string]any{"type": "list_games", "game_code": "chess"}); got["code"] != CodeInvalidRequest {
				t.Fatalf("unknown field: %v", got)
			}
		})
	}
}
