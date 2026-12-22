package servers

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHealth(t *testing.T) {
	for _, status := range []string{"READY", "FULL", "DRAINING", "unknown", "legacy", "unavailable"} {
		t.Run(status, func(t *testing.T) {
			key := t.Name()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+key {
					t.Error("incorrect health request")
				}
				body := fmt.Sprintf(`{"success":true,"code":"OK","message":"","data":{"active_matches":2,"player_count":3,"bot_count":0,"status":%q}}`, status)
				if status == "legacy" {
					body = `{"alive":true}`
				}
				if status == "unavailable" {
					w.WriteHeader(503)
					body = `{"success":false,"code":"SERVICE_UNAVAILABLE","message":"","data":null}`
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
