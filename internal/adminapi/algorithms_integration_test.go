//go:build integration

package adminapi

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/games"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

func TestAlgorithmModesRoundTrip(t *testing.T) {
	dbURL, redisAddr := os.Getenv("MM_TEST_POSTGRES_URL"), os.Getenv("MM_TEST_REDIS_ADDR")
	if dbURL == "" || redisAddr == "" {
		t.Skip("requires disposable PostgreSQL and Redis")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	db, err := postgres.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal("test database unavailable")
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	redis := redisstore.New(redisstore.Options{Addr: redisAddr, Password: os.Getenv("MM_TEST_REDIS_PASSWORD")})
	defer func() {
		if err := redis.Close(); err != nil {
			t.Error(err)
		}
	}()
	api := &API{repo: postgres.NewRepo(db), redis: redis, logger: slog.Default()}
	schema := httptest.NewRecorder()
	api.handleSoloMatchAlgorithms(schema, httptest.NewRequest(http.MethodGet, "/api/admin/solo-match-algorithms", nil))
	var algorithms []matchmaking.Schema
	if err := json.Unmarshal(schema.Body.Bytes(), &algorithms); err != nil || len(algorithms) != 2 || algorithms[0].ID != "mmr" || len(algorithms[0].Fields) != 13 || algorithms[1].ID != "fifo" {
		t.Fatalf("unexpected algorithm schema: %v", err)
	}
	body := fmt.Sprintf(`{"game_code":%q,"name":"Mode config test","status":"enabled","custom_match_enabled":true,"custom_match_modes":[{"mode_id":"duel","display_name":"Custom Duel","enabled":true,"ready_check_enabled":true,"algorithm":"each_team_occupied","algorithm_config":{"allow_bots":true}}],"modes":[
  {"mode_id":"duel","display_name":"Duel","enabled":true,"ready_check_enabled":true,"ready_check_timeout_sec":15,"algorithm":"mmr","algorithm_config":{"max_wait_sec":0}},
  {"mode_id":"ranked","display_name":"Ranked","enabled":true,"ready_check_enabled":false,"ready_check_timeout_sec":20,"algorithm":"mmr","algorithm_config":{"max_wait_sec":120,"allow_bot_fill":true,"bot_fill_after_sec":60}}
 ]}`, fmt.Sprintf("mode_config_%d", time.Now().UnixNano()))
	w := httptest.NewRecorder()
	api.handleCreateGame(w, httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/admin/games", strings.NewReader(body)))
	if w.Code != http.StatusCreated {
		t.Fatalf("create game: %d %s", w.Code, w.Body)
	}
	var created struct {
		GameID string `json:"game_id"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || created.GameID == "" {
		t.Fatalf("missing game ID: %v", err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer stop()
		if _, err := redis.DeleteGameConfig(cleanup, created.GameID); err != nil {
			t.Error(err)
		}
		if err := api.repo.DeleteGame(cleanup, created.GameID); err != nil {
			t.Error(err)
		}
	}()
	check := func(want int) {
		t.Helper()
		cache := configcache.New(redis, nil, time.Second, nil)
		if err := cache.Reload(ctx); err != nil {
			t.Fatal(err)
		}
		game, ok := cache.Game(created.GameID)
		if !ok || len(game.Modes) != 2 || !game.Modes[0].ReadyCheckEnabled {
			t.Fatal("stored modes missing")
		}
		customMatchModes, err := games.ParseCustomMatchModes(game.CustomMatchModes)
		if err != nil || len(customMatchModes) != 1 || customMatchModes[0].ReadyCheckTimeoutSec != 30 || game.CustomMatchEnabled != (want == 120) || game.SoloMatchDisabled {
			t.Fatalf("wrong saved room mode or flags: %v", err)
		}
		rules, err := customMatchModes[0].CustomMatchRules()
		if err != nil || !rules.AllowBots {
			t.Fatalf("wrong saved bot rules: %v", err)
		}
		for i, seconds := range []int{0, want} {
			m, err := game.Modes[i].Matcher()
			if err != nil || m.QueuePolicy().MaxWaitSec != seconds {
				t.Fatalf("wrong saved config for mode %d: %v", i, err)
			}
		}
	}
	check(120)
	update := func(seconds string) int {
		input := strings.Replace(body, `"max_wait_sec":120`, `"max_wait_sec":`+seconds, 1)
		input = strings.Replace(input, `"custom_match_enabled":true`, `"custom_match_enabled":false`, 1)
		request := httptest.NewRequestWithContext(ctx, http.MethodPut, "/api/admin/games/"+created.GameID, strings.NewReader(input))
		request.SetPathValue("game_id", created.GameID)
		result := httptest.NewRecorder()
		api.handleUpdateGame(result, request)
		return result.Code
	}
	if status := update("60"); status < 400 || status >= 500 {
		t.Fatalf("invalid delay accepted: %d", status)
	}
	check(120)
	if status := update("180"); status != http.StatusOK {
		t.Fatalf("update failed: %d", status)
	}
	check(180)
	row, err := api.repo.GetGame(ctx, created.GameID)
	if err != nil {
		t.Fatal(err)
	}
	if row.CustomMatchEnabled || !strings.Contains(string(row.CustomMatchModes), "each_team_occupied") {
		t.Fatal("room configuration missing from postgres")
	}
	if !strings.Contains(string(row.Modes), `"algorithm_config"`) || !strings.Contains(string(row.Modes), "180") {
		t.Fatal("new config missing from postgres")
	}
}
