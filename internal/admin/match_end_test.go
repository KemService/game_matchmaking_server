package admin

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/KemNetServices/game_matchmaking_server/internal/config"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/alicebob/miniredis/v2"
)

func TestMatchEnd(t *testing.T) {
	redis := miniredis.RunT(t)
	store := redisstore.New(redisstore.Options{Addr: redis.Addr()})
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	a := &API{cfg: &config.Config{RegistrationRateLimitIPPerMin: 10}, redis: store, logger: slog.Default()}
	if err := store.SetMatchActive(t.Context(), "match", "owner"); err != nil {
		t.Fatal(err)
	}
	call := func(server, body string, want int) {
		t.Helper()
		w := httptest.NewRecorder()
		a.endMatch(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)), server)
		if w.Code != want {
			t.Fatalf("status = %d, want %d: %s", w.Code, want, w.Body)
		}
	}
	call("owner", `{}`, http.StatusBadRequest)
	call("other", `{"match_id":"match"}`, http.StatusForbidden)
	call("owner", `{"match_id":"match"}`, http.StatusNoContent)
	call("owner", `{"match_id":"match"}`, http.StatusNoContent)

	w := httptest.NewRecorder()
	a.handleMatchEnd(w, httptest.NewRequest(http.MethodPost, "/", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status without credential = %d", w.Code)
	}
}
