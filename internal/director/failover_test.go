package director

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

type testAllocationState struct {
	allocationState
	failures, resets, cooldowns []string
}

func (s *testAllocationState) Cooldown(context.Context, string) (string, time.Duration, bool, error) {
	return "", 0, false, nil
}
func (s *testAllocationState) SetCooldown(_ context.Context, id, reason string, _ time.Duration) error {
	s.cooldowns = append(s.cooldowns, id)
	return nil
}
func (s *testAllocationState) IncrementFailures(_ context.Context, id string) (int64, error) {
	s.failures = append(s.failures, id)
	return 1, nil
}
func (s *testAllocationState) ResetFailures(_ context.Context, id string) error {
	s.resets = append(s.resets, id)
	return nil
}

type testAllocationCache struct {
	allocationCache
	candidates []redisstore.ServerConfig
}

func (c testAllocationCache) Servers() []redisstore.ServerConfig { return c.candidates }

func TestAllocateDirectAcceptFailover(t *testing.T) {
	for _, scenario := range []string{"timeout", "SERVER_FULL", "DRAINING", "stale cache"} {
		t.Run(scenario, func(t *testing.T) {
			seen := make(chan string, 4)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req AllocateRequest
				if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&req) != nil || req.MatchID != "match" {
					t.Error("expected Accept for the same match")
					w.WriteHeader(400)
					return
				}
				seen <- r.URL.Path
				if r.URL.Path == "/first" {
					if scenario == "timeout" {
						select {
						case <-r.Context().Done():
						case <-time.After(time.Second):
						}
						return
					}
					w.WriteHeader(409)
					if err := json.NewEncoder(w).Encode(map[string]any{"success": false, "code": scenario, "message": "", "data": nil}); err != nil {
						t.Error(err)
					}
					return
				}
				if _, err := io.WriteString(w, `{"success":true,"code":"OK","message":"","data":{"client_host":"game","client_port":1234}}`); err != nil {
					t.Error(err)
				}
			}))
			defer srv.Close()
			state := &testAllocationState{}
			a := NewAllocator(nil, nil, testAdmission{secret: t.Name()}, nil, 300*time.Millisecond, time.Second, 3, nil)
			a.redis = state
			if scenario == "stale cache" {
				a.db = testAdmission{paused: "a", secret: t.Name()}
			}
			a.cache = testAllocationCache{candidates: []redisstore.ServerConfig{
				{ServerID: "a", GameID: "game", Region: "r", Status: "online", IsApproved: true, HealthURL: srv.URL + "/health", AcceptURL: srv.URL + "/first"},
				{ServerID: "b", GameID: "game", Region: "r", Status: "online", IsApproved: true, HealthURL: srv.URL + "/health", AcceptURL: srv.URL + "/second"},
			}}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			got, err := a.Allocate(ctx, AllocateRequest{GameID: "game", Region: "r", MatchID: "match"})
			if err != nil || got == nil || got.Server.ServerID != "b" || (scenario != "stale cache" && (len(seen) != 2 || <-seen != "/first")) || len(seen) != 1 || <-seen != "/second" {
				t.Fatal("expected allocation on b", err)
			}
			if len(state.resets) != 1 || state.resets[0] != "b" {
				t.Fatal("only accepted server should reset failures")
			}
			if scenario == "timeout" {
				if len(state.failures) != 1 || state.failures[0] != "a" || len(state.cooldowns) != 1 || state.cooldowns[0] != "a" {
					t.Fatal("timeout must penalize a once")
				}
			} else if len(state.failures)+len(state.cooldowns) != 0 {
				t.Fatal("unexpected penalty")
			}
		})
	}
}

type testAdmission struct {
	ServerStore
	paused string
	secret string
}

func (s testAdmission) ServerSecret(context.Context, string) (string, error) { return s.secret, nil }

func (s testAdmission) WithAdmission(ctx context.Context, id, game, region, url string, send func(context.Context)) (bool, error) {
	if id == s.paused {
		return false, nil
	}
	send(ctx)
	return true, nil
}
