//go:build integration

package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/config"
	"github.com/KemNetServices/game_matchmaking_server/internal/ids"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

// Run only against disposable PostgreSQL and Redis instances.
func TestServerControls(t *testing.T) {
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
	store := redisstore.New(redisstore.Options{Addr: cfg.RedisAddr, Username: cfg.RedisUsername, Password: cfg.RedisPassword, DB: cfg.RedisDB})
	defer func() {
		if err := store.Close(); err != nil {
			t.Error("redis close failed")
		}
	}()

	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	cfg.RegistrationAllowedControlCIDRs = nil
	api, err := New(cfg, db, store, nil)
	if err != nil {
		t.Fatal("api init")
	}
	id := fmt.Sprintf("control_%d", time.Now().UnixNano())
	commands := make(chan string, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+id {
			t.Error("missing auth")
		}
		if r.URL.Path == "/health" {
			if _, err := io.WriteString(w, `{"success":true,"error_code":"","error_message":"","data":{"active_matches":2,"player_count":3,"bot_count":0,"status":"READY"}}`); err != nil {
				t.Error(err)
			}
			return
		}
		if r.Method == "POST" {
			var req map[string]any
			if json.NewDecoder(r.Body).Decode(&req) != nil || len(req) != 0 {
				t.Error("wrong control payload")
			}
			if r.URL.Path == "/start" || r.URL.Path == "/stop" || r.URL.Path == "/reset" {
				w.WriteHeader(204)
				return
			}
			commands <- r.URL.Path
			current, err := api.repo.GetGameServer(ctx, id)
			if err != nil || !current.AdmissionPaused {
				t.Error("server must already be paused until remote ack")
			}
			switch r.URL.Path {
			case "/drain":
				w.WriteHeader(204)
			case "/resume":
				if _, err := io.WriteString(w, `{"success":true,"error_code":"","error_message":"","data":null}`); err != nil {
					t.Error(err)
				}
			case "/deny":
				if _, err := io.WriteString(w, `{"success":false}`); err != nil {
					t.Error(err)
				}
			default:
				w.WriteHeader(503)
			}
			return
		}
		if r.Method == "PATCH" {
			var data map[string]int
			if json.NewDecoder(r.Body).Decode(&data) != nil {
				w.WriteHeader(400)
				return
			}
			if data["size"] == 5 {
				if _, err := io.WriteString(w, `{"success":true,"error_code":"","error_message":"","data":{}}`); err != nil {
					t.Error(err)
				}
				return
			}
			if data["size"] != 3 {
				w.WriteHeader(422)
				return
			}
			if _, err := io.WriteString(w, `{"success":true,"error_code":"","error_message":"","data":{"config":{"size":3,"mode":"a"}}}`); err != nil {
				t.Error(err)
			}
			return
		}
		if _, err := io.WriteString(w, `{"success":true,"error_code":"","error_message":"","data":{"size":2,"mode":"a"}}`); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()

	if _, err := db.Pool.Exec(ctx, `INSERT INTO games(game_id,game_code,name) VALUES ($1,$1,$1)`, id); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if _, err := db.Pool.Exec(ctx, `DELETE FROM games WHERE game_id=$1`, id); err != nil {
			t.Error(err)
		}
		if err := api.syncServers(ctx, id); err != nil {
			t.Error(err)
		}
	}()
	token, err := ids.NewRegistrationKey()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.repo.CreateRegistrationKey(ctx, postgres.RegistrationKey{GameID: id, Name: "test", KeyHash: ids.HashRegistrationKey(token), KeyPrefix: ids.RegistrationKeyPrefix(token), KeyLast4: ids.RegistrationKeyLast4(token), AutoApprove: false}); err != nil {
		t.Fatal(err)
	}
	httpsOrigin := strings.Replace(srv.URL, "http://", "https://", 1)
	code := strings.Repeat("a", 43)
	payload := map[string]string{"region": "test", "verification_code": code, "health_url": httpsOrigin + "/health", "accept_url": httpsOrigin + "/join", "config_url": httpsOrigin + "/cfg", "drain_url": httpsOrigin + "/pause", "resume_url": httpsOrigin + "/play"}
	payload["game_id"] = "ignored-game"
	payload["server_id"] = "ignored-server"
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(ctx, "POST", "/", strings.NewReader(string(body)))
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	api.handleRegister(w, req)
	if w.Code != http.StatusCreated || w.Body.Len() != 0 {
		t.Fatal("invalid registration acknowledgement")
	}
	rows, _, err := api.repo.ListGameServers(ctx, postgres.ServerFilter{GameID: id})
	if err != nil || len(rows) != 1 {
		t.Fatal("registered server not found", err)
	}
	registered := rows[0]
	if registered.GameID != id || registered.ServerID == payload["server_id"] {
		t.Fatal("registration used an ID supplied in the payload")
	}
	if _, err := api.approveRegistration(ctx, registered.ServerID); !errors.Is(err, errVerificationPending) {
		t.Fatal("expected failed callback to leave verification pending", err)
	}
	secretRow, err := api.repo.GetGameServer(ctx, registered.ServerID)
	if err != nil || secretRow.ServerSecret == "" || secretRow.IsApproved || secretRow.Verified || secretRow.IsOnline {
		t.Fatal("unexpected pending verification state", err)
	}
	verified, err := api.repo.VerifyServer(ctx, registered.ServerID, time.Second, func(_ context.Context, pending *postgres.GameServer) error {
		if pending.ServerSecret != secretRow.ServerSecret || pending.VerificationCode != code {
			t.Error("retry changed credentials")
		}
		return nil
	})
	if err != nil || !verified.IsApproved || !verified.Verified || !verified.IsOnline {
		t.Fatal("verification did not enable admission", err)
	}
	for _, endpoint := range []http.HandlerFunc{api.handleServerOffline, api.handleServerOnline} {
		req := httptest.NewRequestWithContext(ctx, "POST", "/", nil)
		req.Header.Set("Authorization", "Bearer "+secretRow.ServerSecret)
		w := httptest.NewRecorder()
		endpoint(w, req)
		if w.Code != http.StatusNoContent {
			t.Fatal("expected status acknowledgement", w.Code)
		}
	}
	for _, onlineFirst := range []bool{true, false} {
		before, err := api.repo.GetGameServer(ctx, registered.ServerID)
		if err != nil {
			t.Fatal(err)
		}
		reportOnline := func() {
			req := httptest.NewRequestWithContext(ctx, "POST", "/", nil)
			req.Header.Set("Authorization", "Bearer "+secretRow.ServerSecret)
			w := httptest.NewRecorder()
			api.handleServerOnline(w, req)
			if w.Code != http.StatusNoContent {
				t.Fatal("expected online acknowledgement", w.Code)
			}
		}
		if onlineFirst {
			reportOnline()
		}
		if err := api.repo.FinishStop(ctx, before); err != nil {
			t.Fatal(err)
		}
		after, err := api.repo.GetGameServer(ctx, registered.ServerID)
		expected := onlineFirst
		if err != nil || after.IsOnline != expected || after.Unresponsive == expected {
			t.Fatalf("unexpected status after Reset completion (online first: %t, expected online: %t)", onlineFirst, expected)
		}
		if !onlineFirst {
			reportOnline()
			after, err = api.repo.GetGameServer(ctx, registered.ServerID)
			if err != nil || !after.IsOnline || after.Unresponsive {
				t.Fatal("expected Relay online after Reset")
			}
		}
	}
	for _, attempt := range []struct {
		handler http.HandlerFunc
		want    int
	}{
		{api.handleDeregister, http.StatusNoContent},
		{api.handleServerOnline, http.StatusUnauthorized},
	} {
		req := httptest.NewRequestWithContext(ctx, "POST", "/", nil)
		req.Header.Set("Authorization", "Bearer "+secretRow.ServerSecret)
		w := httptest.NewRecorder()
		attempt.handler(w, req)
		if w.Code != attempt.want {
			t.Fatalf("deregister sequence: got status %d, want %d", w.Code, attempt.want)
		}
	}
	if _, err := api.repo.GetGameServer(ctx, registered.ServerID); !errors.Is(err, postgres.ErrNotFound) {
		t.Fatal("expected server record to be deleted", err)
	}
	server, err := api.repo.CreateGameServer(ctx, postgres.GameServer{ServerID: id, GameID: id, Region: "test", HealthURL: srv.URL + "/health", AcceptURL: srv.URL + "/accept", StartURL: srv.URL + "/start", StopURL: srv.URL + "/stop", ResetURL: srv.URL + "/reset", ConfigURL: srv.URL + "/config", DrainURL: srv.URL + "/drain", ResumeURL: srv.URL + "/resume", IsOnline: true, IsApproved: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE game_servers SET server_secret=$2, verified_at=now() WHERE server_id=$1`, id, id); err != nil {
		t.Fatal(err)
	}
	call := func(method, body string, h http.HandlerFunc, want int) []byte {
		req := httptest.NewRequestWithContext(ctx, method, "/", strings.NewReader(body))
		req.SetPathValue("server_id", id)
		w := httptest.NewRecorder()
		h(w, req)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d", method, w.Code, want)
		}
		return w.Body.Bytes()
	}
	call("POST", "", api.handleLifecycle("stop"), 409)
	call("POST", "", api.handleLifecycle("reset"), 409)
	call("GET", "", api.handleServerConfig, 200)
	updated := call("PATCH", `{"size":3}`, api.handleServerConfig, 200)
	var response struct {
		Config map[string]any `json:"config"`
	}
	if decodeData(updated, &response) != nil || response.Config["size"] != float64(3) || response.Config["mode"] != "a" {
		t.Fatal("expected full current configuration")
	}
	call("PATCH", `{"size":5}`, api.handleServerConfig, 502)
	call("PATCH", `{"size":4}`, api.handleServerConfig, 422)
	call("PATCH", `[]`, api.handleServerConfig, 400)
	call("PATCH", `{"secret":null}`, api.handleServerConfig, 400)
	guard := func(fn func(context.Context)) bool {
		sent, err := api.repo.WithAdmission(ctx, id, id, "test", server.AcceptURL, fn)
		if err != nil {
			t.Fatal(err)
		}
		return sent
	}
	start := time.Now()
	for range 50 {
		if !guard(func(context.Context) {}) {
			t.Fatal("admission failed")
		}
	}
	t.Logf("mean admission transaction, no HTTP: %s; acquired connections after loop: %d", time.Since(start)/50, db.Pool.Stat().AcquiredConns())
	if !guard(func(context.Context) {
		short, stop := context.WithTimeout(ctx, 100*time.Millisecond)
		defer stop()
		if _, err := api.repo.PauseAdmission(short, id); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("expected drain to wait: %v", err)
		}
	}) {
		t.Fatal("expected admission")
	}
	for i := 0; i < 2; i++ {
		call("POST", "", api.handleAdmission(true), 200)
	}
	if _, err := db.Pool.Exec(ctx, `UPDATE game_servers SET is_online = false WHERE server_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	call("POST", "", api.handleAdmission(false), 409)
	call("POST", "", api.handlePingServer, 200)
	call("POST", `{"is_approved":false}`, api.handleApproveServer, 200)
	offline, err := api.repo.GetGameServer(ctx, id)
	if err != nil || offline.IsOnline || offline.IsApproved || !offline.AdmissionPaused {
		t.Fatal("ping or approval changed offline state")
	}
	call("POST", `{"is_approved":true}`, api.handleApproveServer, 200)
	if _, err := db.Pool.Exec(ctx, `UPDATE game_servers SET is_online = true WHERE server_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	restored, err := api.repo.GetGameServer(ctx, id)
	if err != nil || !restored.AdmissionPaused || !restored.IsOnline {
		t.Fatal("pause lost", err)
	}
	if guard(func(context.Context) { t.Error("stale cache accepted") }) {
		t.Fatal("paused server admitted")
	}
	for _, action := range []string{"stop", "reset"} {
		call("POST", "", func(w http.ResponseWriter, r *http.Request) {
			r.URL.RawQuery = "confirmed=2-3-0"
			api.handleLifecycle(action)(w, r)
		}, 204)
		stopped, err := api.repo.GetGameServer(ctx, id)
		if err != nil || stopped.IsOnline || !stopped.Unresponsive {
			t.Fatalf("%s did not mark the server offline and unresponsive: %v", action, err)
		}
		call("POST", "", api.handleLifecycle("start"), 204)
		call("POST", "", api.handleLifecycle("stop"), 409)
		if _, err := api.repo.SetRegisteredServerStatus(ctx, id, true); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		call("POST", "", api.handleAdmission(false), 200)
	}
	if !guard(func(context.Context) {}) {
		t.Fatal("resume")
	}

	setURLs := func(drain, resume string) {
		server.DrainURL = srv.URL + drain
		server.ResumeURL = srv.URL + resume
		if _, err := db.Pool.Exec(ctx, `UPDATE game_servers SET drain_url = $2, resume_url = $3 WHERE server_id = $1`, id, server.DrainURL, server.ResumeURL); err != nil {
			t.Fatal(err)
		}
	}
	setURLs("/unavailable", "/deny")
	call("POST", "", api.handleAdmission(true), 502)
	if guard(func(context.Context) { t.Fatal("failed drain reopened allocation") }) {
		t.Fatal("not paused")
	}
	call("POST", "", api.handleAdmission(false), 502)
	if guard(func(context.Context) { t.Fatal("rejected resume reopened allocation") }) {
		t.Fatal("not paused")
	}
	setURLs("/drain", "/resume")
	call("POST", "", api.handleAdmission(true), 200)
	call("POST", "", api.handleAdmission(false), 200)
	if !guard(func(context.Context) {}) {
		t.Fatal("acknowledged resume did not enable server")
	}
	for _, want := range []string{"/drain", "/drain", "/resume", "/unavailable", "/deny", "/drain", "/resume"} {
		if len(commands) == 0 || <-commands != want {
			t.Fatal("unexpected command order", want)
		}
	}
}
