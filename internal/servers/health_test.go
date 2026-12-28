package servers

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLifecycle(t *testing.T) {
	c := NewChecker(t.Name(), time.Second, nil)
	for _, action := range []string{"start", "stop", "reset"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != `{}` || r.Method != "POST" ||
				r.URL.Path != "/custom/"+action+"-game" || r.Header.Get("Authorization") != "Bearer "+t.Name() {
				t.Error("unexpected command")
			}
			if action == "stop" {
				w.WriteHeader(204)
				return
			}
			if _, err := fmt.Fprintf(w, `{"success":%t}`, action != "reset"); err != nil {
				t.Error(err)
			}
		}))
		err := c.Lifecycle(t.Context(), srv.URL+"/custom/"+action+"-game", "gs1", action)
		srv.Close()
		if (err != nil) != (action == "reset") {
			t.Errorf("unexpected acknowledgement for %s", action)
		}
	}
}

func TestHealth(t *testing.T) {
	for _, status := range []string{"READY", "FULL", "DRAINING", "unknown", "legacy", "unavailable"} {
		t.Run(status, func(t *testing.T) {
			key := t.Name()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+key {
					t.Error("incorrect health request")
				}
				body := fmt.Sprintf(`{"success":true,"error_code":"","error_message":"","data":{"active_matches":2,"player_count":3,"bot_count":0,"status":%q}}`, status)
				if status == "legacy" {
					body = `{"alive":true}`
				}
				if status == "unavailable" {
					w.WriteHeader(503)
					body = `{"success":false,"error_code":"SERVICE_UNAVAILABLE","error_message":"","data":null}`
				}
				if _, err := io.WriteString(w, body); err != nil {
					t.Error(err)
				}
			}))
			defer srv.Close()
			got := NewChecker(key, time.Second, nil).Check(t.Context(), srv.URL)
			want := status == "READY" || status == "FULL" || status == "DRAINING"
			if got.OK != want {
				t.Fatal("incorrect health result")
			}
			if want && (got.Metrics == nil || got.Metrics.Status != status || *got.Metrics.PlayerCount != 3 || *got.Metrics.ActiveMatches != 2 || *got.Metrics.BotCount != 0) {
				t.Error("incorrect metrics")
			}
		})
	}
}

func TestHealthLatencyIncludesResponseBody(t *testing.T) {
	const bodyDelay = 25 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
			return
		}
		time.Sleep(bodyDelay)
		if _, err := io.WriteString(w, `{"success":true,"error_code":"","error_message":"","data":{"active_matches":0,"player_count":0,"bot_count":0,"status":"READY"}}`); err != nil {
			t.Error(err)
		}
	}))
	defer srv.Close()

	got := NewChecker(t.Name(), time.Second, nil).Check(t.Context(), srv.URL)
	if !got.OK {
		t.Fatal("health check failed")
	}
	if got.LatencyMS < bodyDelay.Milliseconds() {
		t.Errorf("latency was %d ms, want at least %d ms", got.LatencyMS, bodyDelay.Milliseconds())
	}
}

func TestOptionalCapacity(t *testing.T) {
	for _, tc := range []struct {
		extra string
		valid bool
	}{
		{`,"max_bots":0`, true}, {`,"max_matches":50,"max_players":200,"max_bots":0`, true},
		{`,"max_players":-1`, false}, {`,"max_matches":"50"`, false}, {`,"max_bots":1.5`, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, err := fmt.Fprintf(w, `{"success":true,"error_code":"","error_message":"","data":{"active_matches":2,"player_count":3,"bot_count":0,"status":"READY"%s}}`, tc.extra); err != nil {
				t.Error(err)
			}
		}))
		got := NewChecker(t.Name(), time.Second, nil).Check(t.Context(), srv.URL)
		srv.Close()
		if got.OK != tc.valid {
			t.Errorf("unexpected result for %s", tc.extra)
		}
		if got.OK && (got.Metrics.MaxBots == nil || *got.Metrics.MaxBots != 0) {
			t.Error("missing explicit zero")
		}
	}
}
