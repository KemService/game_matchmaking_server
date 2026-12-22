//go:build integration

package adminapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/config"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

// Run against a disposable Compose database with migrations applied.
func TestManualMonitoring(t *testing.T) {
	cfg, err := config.LoadAdminAPI()
	if err != nil {
		t.Fatal("admin configuration unavailable")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	db, err := postgres.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Fatal("database unavailable")
	}
	defer db.Close()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	store := redisstore.New(redisstore.Options{Addr: cfg.RedisAddr, Username: cfg.RedisUsername, Password: cfg.RedisPassword, DB: cfg.RedisDB})
	defer func() {
		if err := store.Close(); err != nil {
			t.Error("redis close failed")
		}
	}()
	var down atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if _, err := io.WriteString(w, `{"success":true,"code":"OK","message":"","data":{"active_matches":2,"player_count":8,"bot_count":0,"max_bots":0,"status":"READY"}}`); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	cfg.RegistrationAllowedControlCIDRs = nil
	api, err := New(cfg, db, store, nil)
	if err != nil {
		t.Fatal("admin API init failed")
	}
	id := fmt.Sprintf("monitor_test_%d", time.Now().UnixNano())
	if _, err := db.Pool.Exec(ctx, `INSERT INTO games(game_id,game_code,name) VALUES ($1,$1,$1)`, id); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if _, err := db.Pool.Exec(cleanup, `DELETE FROM games WHERE game_id=$1`, id); err != nil {
			t.Error(err)
		}
		if err := store.DeleteServerState(cleanup, id); err != nil {
			t.Error("redis cleanup failed")
		}
	}()
	if _, err := db.Pool.Exec(ctx, `INSERT INTO game_servers(server_id,game_id,region,health_url,accept_url,status,drain_url,resume_url,config_url) VALUES ($1,$1,'test',$2,$3,'offline',$4,$5,$6)`, id, srv.URL, srv.URL+"/accept", srv.URL+"/drain", srv.URL+"/resume", srv.URL+"/config"); err != nil {
		t.Fatal(err)
	}
	ping := func() monitorResult {
		req := httptest.NewRequestWithContext(ctx, "POST", "/api/admin/servers/monitor", strings.NewReader(fmt.Sprintf(`{"server_ids":[%q]}`, id)))
		w := httptest.NewRecorder()
		api.handleMonitorServers(w, req)
		var res struct {
			Servers []monitorResult `json:"servers"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil || len(res.Servers) != 1 {
			t.Fatalf("monitor response status %d", w.Code)
		}
		if strings.Contains(w.Body.String(), "last_success") || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("unexpected persistence metadata")
		}
		return res.Servers[0]
	}
	var removed bool
	if err := db.Pool.QueryRow(ctx, `SELECT to_regclass('game_server_last_success') IS NULL`).Scan(&removed); err != nil || !removed {
		t.Fatal("obsolete monitoring table still present", err)
	}
	first := ping()
	if !first.Health.OK || first.Health.Metrics == nil || first.Health.Metrics.MaxBots == nil {
		t.Fatal("missing live metrics")
	}
	down.Store(true)
	failed := ping()
	if failed.Health.OK || failed.Health.Metrics != nil {
		t.Fatal("failed ping displayed old metrics")
	}
	down.Store(false)
	if !ping().Health.OK {
		t.Fatal("recovery missing")
	}
	server, err := api.repo.GetGameServer(ctx, id)
	if err != nil || server.Status != "offline" {
		t.Fatal("monitor changed allocation status")
	}
	view, err := api.toGameServer(ctx, *server)
	if err != nil || string(view.LastHealth) != "null" {
		t.Fatal("monitor saved results to redis", err)
	}
}
