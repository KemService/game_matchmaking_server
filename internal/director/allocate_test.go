package director

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/servers"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

func TestRankCandidatesOrderAndCooldown(t *testing.T) {
	all := []redisstore.ServerConfig{
		{ServerID: "busy", GameID: "g1", Region: "r1", Status: "enabled", Source: "manual"},
		{ServerID: "idle", GameID: "g1", Region: "r1", Status: "enabled", Source: "auto"},
		{ServerID: "cool", GameID: "g1", Region: "r1", Status: "enabled", Source: "auto"},
		{ServerID: "draining", GameID: "g1", Region: "r1", Status: "draining"},
		{ServerID: "other-game", GameID: "g2", Region: "r1", Status: "enabled"},
		{ServerID: "other-region", GameID: "g1", Region: "r2", Status: "enabled"},
		{ServerID: "unknown", GameID: "g1", Region: "r1", Status: "enabled"},
		{ServerID: "tie-b", GameID: "g1", Region: "r1", Status: "enabled"},
	}
	cooldown := map[string]bool{"cool": true}
	rooms := map[string]int{"busy": 9, "idle": 1, "cool": 0, "tie-b": 1}

	got := RankCandidates(all, "g1", "r1", cooldown, rooms)
	want := []string{"unknown", "idle", "tie-b", "busy"}
	if len(got) != len(want) {
		t.Fatalf("got %d candidates, want %d: %+v", len(got), len(want), got)
	}
	for i, id := range want {
		if got[i].Server.ServerID != id {
			t.Fatalf("candidate %d = %s, want %s", i, got[i].Server.ServerID, id)
		}
	}
}

func TestShouldMarkOfflineOnlyAuto(t *testing.T) {
	cases := []struct {
		source   string
		failures int64
		want     bool
	}{
		{"auto", 2, false},
		{"auto", 3, true},
		{"auto", 4, true},
		{"manual", 3, false},
		{"manual", 10, false},
	}
	for _, c := range cases {
		if got := ShouldMarkOffline(c.source, c.failures, 3); got != c.want {
			t.Errorf("ShouldMarkOffline(%s, %d) = %v, want %v", c.source, c.failures, got, c.want)
		}
	}
}

type fakeServers struct {
	servers map[string]*postgres.GameServer
	audits  []postgres.AuditLog
}

func (f *fakeServers) GetGameServer(_ context.Context, id string) (*postgres.GameServer, error) {
	s, ok := f.servers[id]
	if !ok {
		return nil, postgres.ErrNotFound
	}
	cp := *s
	return &cp, nil
}

func (f *fakeServers) UpdateGameServerStatus(_ context.Context, id, status string) (*postgres.GameServer, error) {
	s, ok := f.servers[id]
	if !ok {
		return nil, postgres.ErrNotFound
	}
	s.Status = status
	cp := *s
	return &cp, nil
}

func (f *fakeServers) ListAllGameServers(context.Context) ([]postgres.GameServer, error) {
	out := make([]postgres.GameServer, 0, len(f.servers))
	for _, s := range f.servers {
		out = append(out, *s)
	}
	return out, nil
}

func (f *fakeServers) InsertAuditLog(_ context.Context, entry postgres.AuditLog) (int64, error) {
	f.audits = append(f.audits, entry)
	return int64(len(f.audits)), nil
}

func failingHealthServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestFailureThresholdOfflineDependsOnSource(t *testing.T) {
	for _, source := range []string{"auto", "manual"} {
		t.Run(source, func(t *testing.T) {
			ctx := context.Background()
			mr := miniredis.RunT(t)
			client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
			t.Cleanup(func() { _ = client.Close() })
			store := redisstore.NewWithClient(client)

			gs := failingHealthServer(t)
			serverID := "gs-" + source
			cfg := redisstore.ServerConfig{
				ServerID: serverID, GameID: "g1", Region: "r1", Source: source,
				ClientHost: "127.0.0.1", ClientPort: 7777, ControlURL: gs.URL,
				MaxRooms: 10, Status: "enabled",
			}
			if _, err := store.ReplaceServers(ctx, []redisstore.ServerConfig{cfg}); err != nil {
				t.Fatal(err)
			}
			cache := configcache.New(store, nil, time.Minute, slog.Default())
			if err := cache.Reload(ctx); err != nil {
				t.Fatal(err)
			}
			db := &fakeServers{servers: map[string]*postgres.GameServer{
				serverID: {ServerID: serverID, GameID: "g1", Region: "r1", Source: source, ControlURL: gs.URL, Status: "enabled"},
			}}
			checker := servers.NewChecker("secret", time.Second, nil)
			alloc := NewAllocator(store, cache, db, checker, "secret", nil, time.Second, 20*time.Second, 3, slog.Default())

			for i := 0; i < 3; i++ {
				if err := store.ClearCooldown(ctx, serverID); err != nil {
					t.Fatal(err)
				}
				res, err := alloc.Allocate(ctx, AllocateRequest{MatchID: "m_test", GameID: "g1", Region: "r1"})
				if err != nil {
					t.Fatal(err)
				}
				if res != nil {
					t.Fatal("unhealthy server was selected")
				}
			}

			reason, _, active, err := store.Cooldown(ctx, serverID)
			if err != nil {
				t.Fatal(err)
			}
			if !active || reason == "" {
				t.Fatalf("expected cooldown after health failure, active=%v reason=%q", active, reason)
			}
			failures, err := store.Failures(ctx, serverID)
			if err != nil {
				t.Fatal(err)
			}
			if failures != 3 {
				t.Fatalf("failures = %d, want 3", failures)
			}

			status := db.servers[serverID].Status
			if source == "auto" {
				if status != "offline" {
					t.Fatalf("auto server status = %s, want offline", status)
				}
				if len(db.audits) != 1 || db.audits[0].Action != "server.auto_offline" || db.audits[0].ActorType != "system" {
					t.Fatalf("unexpected audit logs: %+v", db.audits)
				}
				cached, _, err := store.ListServers(ctx)
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, s := range cached {
					if s.ServerID == serverID {
						found = true
						if s.Status != "offline" {
							t.Fatalf("cached status = %s, want offline", s.Status)
						}
					}
				}
				if !found {
					t.Fatal("server missing from cache")
				}
			} else {
				if status != "enabled" {
					t.Fatalf("manual server status = %s, want enabled", status)
				}
				if len(db.audits) != 0 {
					t.Fatalf("manual server wrote audit: %+v", db.audits)
				}
			}

			data, err := store.GetServerHealth(ctx, serverID)
			if err != nil {
				t.Fatal(err)
			}
			var health servers.HealthResult
			if err := json.Unmarshal(data, &health); err != nil {
				t.Fatal(err)
			}
		})
	}
}
