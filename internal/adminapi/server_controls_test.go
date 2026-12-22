package adminapi

import (
	"encoding/json"
	"github.com/KemNetServices/game_matchmaking_server/internal/servers"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestEditableConfig(t *testing.T) {
	for _, s := range []string{`null`, `[]`, `{}` + `{}`, `{"a":[{"join_token":null}]}`, `{"GAME_SERVER_SECRET":null}`, `{"password":0}`} {
		if safeConfig([]byte(s)) {
			t.Error("invalid config accepted")
		}
	}
	if !safeConfig([]byte(`{"size":4,"rules":[true,null]}`)) {
		t.Error("valid config rejected")
	}
}

func TestRequiredServerURLs(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	fields := map[string]json.RawMessage{}
	for _, name := range []string{"health_url", "accept_url", "drain_url", "resume_url", "config_url"} {
		fields[name] = json.RawMessage(`"` + srv.URL + "/" + name + `"`)
	}
	validate := func(required bool) bool {
		return applyServerFields(httptest.NewRecorder(), fields, &serverFields{}, required, "VALIDATION_ERROR", "test")
	}
	if !validate(true) {
		t.Fatal("full registration rejected")
	}
	for _, name := range []string{"start_url", "stop_url", "reset_url"} {
		fields[name] = json.RawMessage(`"relative"`)
		if validate(true) || validate(false) {
			t.Fatal("invalid lifecycle endpoint accepted", name)
		}
		fields[name] = json.RawMessage(`"` + srv.URL + "/custom-" + name + `"`)
		if !validate(true) || !validate(false) {
			t.Fatal("custom endpoint rejected", name)
		}
		delete(fields, name)
	}
	for name, value := range fields {
		delete(fields, name)
		if validate(true) || !validate(false) {
			t.Fatal("incorrect required field", name)
		}
		for _, invalid := range []string{`null`, `""`, `"relative"`, `12`} {
			fields[name] = json.RawMessage(invalid)
			if validate(false) {
				t.Fatal("invalid URL accepted", name)
			}
		}
		fields[name] = value
	}
	if sameEndpoints(&postgres.GameServer{HealthURL: "https://host/a"}, serverFields{HealthURL: "https://host:8443/a"}) {
		t.Fatal("changed port accepted")
	}
}

func TestConfigTransport(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/config", 302)
		case "/slow":
			<-r.Context().Done()
		default:
			if _, err := io.WriteString(w, `{"size":3}`); err != nil {
				t.Error(err)
			}
		}
	}))
	defer srv.Close()
	c := servers.NewChecker(t.Name(), time.Second, nil)
	if _, status, err := c.Config(t.Context(), srv.URL+"/redirect", "GET", nil, 100); err != nil || status != 302 {
		t.Error("redirect followed")
	}
	if _, _, err := c.Config(t.Context(), srv.URL, "GET", nil, 2); err == nil {
		t.Error("oversized response")
	}
	c = servers.NewChecker(t.Name(), 50*time.Millisecond, nil)
	if _, _, err := c.Config(t.Context(), srv.URL+"/slow", "GET", nil, 100); err == nil {
		t.Error("expected timeout")
	}
}
