//go:build integration

package director

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

// Use only with a disposable migrated database. Both allocators intentionally
// retain their original enabled snapshot throughout the test.
func TestTwoDirectorsDrain(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	db, err := postgres.Connect(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal("database unavailable")
	}
	defer db.Close()
	repo := postgres.NewRepo(db)
	id := fmt.Sprintf("drain_%d", time.Now().UnixNano())
	if _, err := db.Pool.Exec(ctx, `INSERT INTO games(game_id,game_code,name) VALUES ($1,$1,$1)`, id); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := db.Pool.Exec(ctx, `DELETE FROM games WHERE game_id=$1`, id); err != nil {
			t.Error(err)
		}
	}()
	calls := make(chan string, 6)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- r.URL.Path
		if _, err := io.WriteString(w, `{"success":true,"error_code":"","error_message":"","data":{"client_host":"game","client_port":1234}}`); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()
	cache := testAllocationCache{}
	for _, suffix := range []string{"a", "b"} {
		s, err := repo.CreateGameServer(ctx, postgres.GameServer{GameID: id, ServerID: id + suffix, Region: "test", IsOnline: true, IsApproved: true, HealthURL: srv.URL + "/health/" + suffix, DrainURL: srv.URL + "/drain/" + suffix, ResumeURL: srv.URL + "/resume/" + suffix, ConfigURL: srv.URL + "/config/" + suffix, AcceptURL: srv.URL + "/" + suffix})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Pool.Exec(ctx, `UPDATE game_servers SET server_secret=$2,verified_at=now() WHERE server_id=$1`, s.ServerID, id+suffix); err != nil {
			t.Fatal(err)
		}
		cache.candidates = append(cache.candidates, redisstore.ServerConfig{GameID: id, ServerID: s.ServerID, Region: s.Region, AcceptURL: s.AcceptURL, IsOnline: s.IsOnline, IsApproved: s.IsApproved})
	}
	makeDirector := func() *Allocator {
		a := NewAllocator(nil, nil, repo, nil, time.Second, time.Second, 3, nil)
		a.cache = cache
		a.redis = &testAllocationState{}
		return a
	}
	first, second := makeDirector(), makeDirector()
	allocate := func(a *Allocator, match, want string) {
		got, err := a.Allocate(ctx, AllocateRequest{GameID: id, MatchID: match, Region: "test"})
		if err != nil || got == nil || got.Server.ServerID != id+want || len(calls) != 1 || <-calls != "/"+want {
			t.Fatal("unexpected allocation", match, err)
		}
	}
	allocate(first, "one", "a")
	if _, err := repo.PauseAdmission(ctx, id+"a"); err != nil {
		t.Fatal(err)
	}
	allocate(first, "two", "b")
	allocate(second, "three", "b")
	if _, err := repo.CompleteAdmission(ctx, id+"a", false, func(_ context.Context, url string) error {
		if url != srv.URL+"/resume/a" {
			t.Error("wrong resume URL")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	allocate(second, "four", "a")
}
