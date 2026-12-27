package admin

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/config"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/alicebob/miniredis/v2"
)

// testUserDataWriter ghi nhận các lần ghi; người tên "stale" bị từ chối.
type testUserDataWriter struct {
	calls    int
	gameCode string
	updates  []auth.UserDataUpdate
}

func (w *testUserDataWriter) SaveUserData(_ context.Context, gameCode string, updates []auth.UserDataUpdate) []error {
	w.calls++
	w.gameCode, w.updates = gameCode, updates
	errs := make([]error, len(updates))
	for i, u := range updates {
		if u.UserID == "stale" {
			errs[i] = auth.ErrAuthUnavailable
		}
	}
	return errs
}

func TestMatchEndSavesUserData(t *testing.T) {
	redis := miniredis.RunT(t)
	store := redisstore.New(redisstore.Options{Addr: redis.Addr()})
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	writer := &testUserDataWriter{}
	a := &API{cfg: &config.Config{}, redis: store, logger: slog.Default(), userData: writer}
	match := redisstore.ActiveMatch{ServerID: "owner", GameCode: "chess", Versions: map[string]int64{"a": 3, "stale": 0}}
	if err := store.SetMatchActive(t.Context(), "match", match); err != nil {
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
	// Request sai không được tiêu thụ bản ghi trận.
	for _, body := range []string{
		`{"match_id":"match","players":{}}`,
		`{"match_id":"match","players":[{"user_id":"a"}]}`,
		`{"match_id":"match","players":[{"user_id":"a","user_data":1}]}`,
		`{"match_id":"match","players":[{"user_id":"a","user_data":null}]}`,
		`{"match_id":"match","players":[{"user_id":"a","user_data":{}},{"user_id":"a","user_data":{}}]}`,
		`{"match_id":"match","players":[{"user_data":{}}]}`,
		`{"match_id":"match"} {}`,
	} {
		call("owner", body, http.StatusBadRequest)
	}
	body := `{"match_id":"match","players":[{"user_id":"stale","user_data":{"mmr":1}},{"user_id":"outsider","user_data":{"mmr":2}},{"user_id":"a","user_data":{"mmr":3}}]}`
	call("other", body, http.StatusForbidden)
	if writer.calls != 0 {
		t.Fatal("saved before the match ended")
	}
	call("owner", body, http.StatusNoContent)
	call("owner", body, http.StatusNoContent)
	if writer.calls != 1 || writer.gameCode != "chess" || len(writer.updates) != 2 {
		t.Fatalf("calls = %d, game = %s, updates = %d", writer.calls, writer.gameCode, len(writer.updates))
	}
	for i, want := range []auth.UserDataUpdate{
		{UserID: "stale", UserData: json.RawMessage(`{"mmr":1}`), Version: 0},
		{UserID: "a", UserData: json.RawMessage(`{"mmr":3}`), Version: 3},
	} {
		got := writer.updates[i]
		if got.UserID != want.UserID || got.Version != want.Version || string(got.UserData) != string(want.UserData) {
			t.Fatalf("update %d = %s %s %d", i, got.UserID, got.UserData, got.Version)
		}
	}
}

func TestMatchEnd(t *testing.T) {
	redis := miniredis.RunT(t)
	store := redisstore.New(redisstore.Options{Addr: redis.Addr()})
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	a := &API{cfg: &config.Config{RegistrationRateLimitIPPerMin: 10}, redis: store, logger: slog.Default()}
	if err := store.SetMatchActive(t.Context(), "match", redisstore.ActiveMatch{ServerID: "owner"}); err != nil {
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
