//go:build integration

package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/config"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

func TestAdminPingCooldown(t *testing.T) {
	cfg, err := config.LoadAdminAPI()
	if err != nil {
		t.Fatal("admin configuration unavailable")
	}
	store := redisstore.New(redisstore.Options{Addr: cfg.RedisAddr, Username: cfg.RedisUsername, Password: cfg.RedisPassword, DB: cfg.RedisDB})
	defer func() {
		if err := store.Close(); err != nil {
			t.Error("redis close failed")
		}
	}()
	a := &API{redis: store}
	next := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	ping := a.limitAdminPing(next)
	monitor := a.limitAdminPing(next)
	request := func(handler http.HandlerFunc, id, path string) *httptest.ResponseRecorder {
		ctx := context.WithValue(t.Context(), userKey, &postgres.AdminUser{ID: id})
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, nil)
		res := httptest.NewRecorder()
		handler(res, req)
		return res
	}

	account := fmt.Sprintf("ping_test_%d", time.Now().UnixNano())
	const single = "/api/admin/servers/a/ping"
	const batch = "/api/admin/servers/monitor"
	results := make(chan *httptest.ResponseRecorder, 2)
	start := make(chan struct{})
	go func() {
		<-start
		results <- request(ping, account, single)
	}()
	go func() {
		<-start
		results <- request(monitor, account, batch)
	}()
	close(start)
	first, second := <-results, <-results
	if first.Code == http.StatusTooManyRequests {
		first, second = second, first
	}
	if first.Code != http.StatusNoContent || second.Code != http.StatusTooManyRequests {
		t.Fatalf("concurrent Ping and Ping All returned %d and %d", first.Code, second.Code)
	}
	if wait, err := strconv.Atoi(second.Header().Get("Retry-After")); err != nil || wait < 1 || wait > 5 {
		t.Fatalf("invalid Retry-After: %q", second.Header().Get("Retry-After"))
	}
	if res := request(ping, account, "/api/admin/servers/b/ping"); res.Code != http.StatusTooManyRequests {
		t.Fatalf("switching server bypassed cooldown: %d", res.Code)
	}
	if res := request(monitor, account+"_other", batch); res.Code != http.StatusNoContent {
		t.Fatalf("different account was blocked: %d", res.Code)
	}
	timer := time.NewTimer(adminPingInterval)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-t.Context().Done():
		t.Fatal(t.Context().Err())
	}
	if res := request(monitor, account, batch); res.Code != http.StatusNoContent {
		t.Fatalf("cooldown did not expire: %d", res.Code)
	}
}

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
	if _, err := db.Pool.Exec(ctx, `INSERT INTO game_servers(server_id,game_id,region,health_url,accept_url,is_online,drain_url,resume_url,config_url) VALUES ($1,$1,'test',$2,$3,false,$4,$5,$6)`, id, srv.URL, srv.URL+"/accept", srv.URL+"/drain", srv.URL+"/resume", srv.URL+"/config"); err != nil {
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
	if err != nil || server.IsOnline {
		t.Fatal("monitor changed allocation status")
	}
	view, err := api.toGameServer(ctx, *server)
	if err != nil || string(view.LastHealth) != "null" {
		t.Fatal("monitor saved results to redis", err)
	}

	reader := &postgres.AdminUser{Status: postgres.AdminStatusActive, CanRead: true}
	writer := &postgres.AdminUser{Status: postgres.AdminStatusActive, CanRead: true, CanWrite: true}
	call := func(user *postgres.AdminUser, bulk bool) {
		t.Helper()
		userCtx := context.WithValue(ctx, userKey, user)
		w := httptest.NewRecorder()
		if bulk {
			body := strings.NewReader(fmt.Sprintf(`{"server_ids":[%q]}`, id))
			api.handleMonitorServers(w, httptest.NewRequestWithContext(userCtx, "POST", "/api/admin/servers/monitor", body))
		} else {
			req := httptest.NewRequestWithContext(userCtx, "POST", "/api/admin/servers/"+id+"/ping", nil)
			req.SetPathValue("server_id", id)
			api.handlePingServer(w, req)
		}
		if w.Code != http.StatusOK {
			t.Fatalf("ping response status %d", w.Code)
		}
	}
	check := func(step string, unresponsive, keptPenalty bool) {
		t.Helper()
		got, err := api.repo.GetGameServer(ctx, id)
		if err != nil || got.Unresponsive != unresponsive {
			t.Fatalf("%s: unexpected unresponsive flag (%v)", step, err)
		}
		_, _, cooling, err := store.Cooldown(ctx, id)
		if err != nil || cooling != keptPenalty {
			t.Fatalf("%s: unexpected cooldown (%v)", step, err)
		}
		failures, err := store.Failures(ctx, id)
		if err != nil || (failures != 0) != keptPenalty {
			t.Fatalf("%s: unexpected failure count %d (%v)", step, failures, err)
		}
	}
	if err := store.SetCooldown(ctx, id, "test", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := store.IncrementFailures(ctx, id); err != nil {
		t.Fatal(err)
	}
	// An unreachable address, so that the check reports a connection failure.
	setURL := func(url string) {
		t.Helper()
		if _, err := db.Pool.Exec(ctx, `UPDATE game_servers SET health_url=$2 WHERE server_id=$1`, id, url); err != nil {
			t.Fatal(err)
		}
	}
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()

	setURL(closed.URL)
	call(reader, false)
	call(reader, true)
	check("reader failed ping", false, true)
	call(writer, true)
	check("writer failed Ping All", true, true)

	setURL(srv.URL)
	call(reader, false)
	call(reader, true)
	check("reader successful ping", true, true)
	call(writer, false)
	check("writer successful ping", false, false)
}
