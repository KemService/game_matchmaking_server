//go:build integration

package frontend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/director"
	"github.com/KemNetServices/game_matchmaking_server/internal/openmatch"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/KemNetServices/game_matchmaking_server/internal/tickets"
	"github.com/coder/websocket"
	"github.com/googleforgames/open-match2/v2/pkg/pb"
)

func TestSearchOutlivesTicketTTL(t *testing.T) {
	redisAddr, omAddr := os.Getenv("MM_TEST_REDIS_ADDR"), os.Getenv("MM_TEST_OM_ADDR")
	if redisAddr == "" || omAddr == "" {
		t.Skip("requires disposable Redis and Open Match")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 24*time.Second)
	defer cancel()
	redis := redisstore.New(redisstore.Options{Addr: redisAddr})
	defer func() {
		if err := redis.Close(); err != nil {
			t.Error(err)
		}
	}()
	om, err := openmatch.Dial(omAddr, "127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := om.Close(); err != nil {
			t.Error(err)
		}
	}()
	gameID := fmt.Sprintf("lifecycle_%d", time.Now().UnixNano())
	cfg := redisstore.GameConfig{GameID: gameID, Status: "enabled", UpdatedAt: time.Now(),
		Modes: json.RawMessage(`[{"mode_id":"duel","display_name":"Duel","enabled":true,"ready_check_enabled":false,"ready_check_timeout_sec":15,"algorithm":"mmr","algorithm_config":{"max_wait_sec":0}}]`)}
	_, err = redis.SetGameConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := redis.DeleteGameConfig(ctx, gameID); err != nil {
			t.Error(err)
		}
	}()
	cache := configcache.New(redis, nil, time.Second, nil)
	if err := cache.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	const ttl = 5 * time.Second
	store := tickets.NewStore(redis, ttl)
	server := NewServer(redis, store, cache, om, nil, Options{TicketStateTTL: ttl, RateLimitIPPerMin: 10, RateLimitUserPerMin: 10}, nil)
	mux := http.NewServeMux()
	server.Register(mux)
	httpServer := httptest.NewServer(mux)
	defer httpServer.Close()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(httpServer.URL, "http")+"/ws/matchmaking", testDialOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := ws.CloseNow(); err != nil {
			t.Log(err)
		}
	}()
	authenticate(t, ctx, ws, "")
	if err := writeTestCommand(ctx, ws, []byte(fmt.Sprintf(`{"type":"find_solo_match","game_code":%q,"mode":"duel","user_data":{"mmr":1500,"user_id":"forged"}}`, gameID))); err != nil {
		t.Fatal(err)
	}
	raw, err := readTestRaw(ctx, ws)
	if err != nil {
		t.Fatal(err)
	}
	var queued QueuedMessage
	if err := json.Unmarshal(raw, &queued); err != nil {
		t.Fatal(err)
	}
	if queued.Type != "queued" || queued.MaxWaitSec != 0 {
		t.Fatalf("unexpected queue response %s", raw)
	}
	start := time.Now()
	initial, err := store.Get(ctx, queued.TicketID)
	if err != nil {
		t.Fatal(err)
	}
	if initial.MMR != 1500 || initial.UserID == "forged" || initial.QueueSequence <= 0 {
		t.Fatal("unexpected player data")
	}
	distinct := map[string]bool{initial.OMTicketID: true}
	for time.Since(start) < 2*ttl+time.Second {
		timer := time.NewTimer(250 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			t.Fatal(ctx.Err())
		case <-timer.C:
		}
		current, err := store.Get(ctx, queued.TicketID)
		if err != nil {
			t.Fatal(err)
		}
		if current.TicketID != queued.TicketID || current.QueuedAt != queued.QueuedAt || current.QueueSequence != initial.QueueSequence || current.State != tickets.StateQueued {
			t.Fatal("ticket identity or state changed")
		}
		distinct[current.OMTicketID] = true
	}
	if len(distinct) < 3 {
		t.Fatalf("only observed %d Open Match IDs", len(distinct))
	}
	if err := writeTestCommand(ctx, ws, []byte(fmt.Sprintf(`{"type":"cancel_solo_match","ticket_id":%q}`, queued.TicketID))); err != nil {
		t.Fatal(err)
	}
	raw, err = readTestRaw(ctx, ws)
	if err != nil {
		t.Fatal(err)
	}
	var result CanceledMessage
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if result.Type != "canceled" || result.TicketID != queued.TicketID {
		t.Fatalf("unexpected cancel response %s", raw)
	}
	if _, err := store.Get(ctx, queued.TicketID); !errors.Is(err, tickets.ErrNotFound) {
		t.Fatalf("ticket still exists: %v", err)
	}
	if err := writeTestCommand(ctx, ws, []byte(fmt.Sprintf(`{"type":"find_solo_match","game_code":%q,"mode":"duel","user_data":{"mmr":1500}}`, gameID))); err != nil {
		t.Fatal(err)
	}
	raw, err = readTestRaw(ctx, ws)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &queued); err != nil || queued.Type != "queued" || queued.MaxWaitSec != 0 {
		t.Fatalf("unexpected second queue response %s: %v", raw, err)
	}
	cfg.Modes = json.RawMessage(strings.Replace(string(cfg.Modes), `"max_wait_sec":0`, `"max_wait_sec":1`, 1))
	cfg.UpdatedAt = time.Now()
	if _, err := redis.SetGameConfig(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	if err := cache.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	runCtx, stopDirector := context.WithCancel(ctx)
	defer stopDirector()
	stopped := make(chan struct{})
	d := director.New(redis, store, cache, sweepMatchmaker{om}, nil, director.Options{Interval: 100 * time.Millisecond}, nil)
	go func() { defer close(stopped); d.Run(runCtx) }()
	defer func() { stopDirector(); <-stopped }()
	raw, err = readTestRaw(ctx, ws)
	if err != nil {
		t.Fatal(err)
	}
	var timeout struct {
		Code     string `json:"code"`
		TicketID string `json:"ticket_id"`
	}
	if err := json.Unmarshal(raw, &timeout); err != nil || timeout.Code != director.CodeQueueTimeout || timeout.TicketID != queued.TicketID {
		t.Fatalf("unexpected hot reload response %s: %v", raw, err)
	}
}

type sweepMatchmaker struct{ *openmatch.Client }

func (sweepMatchmaker) InvokeMatchmakingFunctions(context.Context, string, string, string, int64) ([]*pb.Match, error) {
	return nil, nil
}
