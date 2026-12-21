//go:build e2e

package e2e

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

var fullKeyPattern = regexp.MustCompile(`mm_reg_[A-Za-z0-9_-]{43}`)

type suite struct {
	admin    *adminClient
	password string
	regKey   string
	regKeyID string
	match    map[string]any
	match2   map[string]any
	expire   string
	expireAt time.Time
}

func TestPhase1E2E(t *testing.T) {
	suiteT = t
	s := &suite{admin: newAdminClient(), password: cfg.adminPass}

	steps := []struct {
		name string
		fn   func(*testing.T)
	}{
		{"E2E-01", s.e2e01},
		{"E2E-02", s.e2e02},
		{"E2E-04", s.e2e04},
		{"E2E-05", s.e2e05},
		{"E2E-06", s.e2e06},
		{"E2E-07", s.e2e07},
		{"E2E-08", s.e2e08},
		{"E2E-03", s.e2e03},
		{"E2E-09", s.e2e09},
		{"E2E-10", s.e2e10},
		{"E2E-11", s.e2e11},
		{"E2E-12", s.e2e12},
		{"E2E-13", s.e2e13},
		{"E2E-14", s.e2e14},
		{"E2E-15", s.e2e15},
		{"E2E-16", s.e2e16},
		{"E2E-17", s.e2e17},
		{"E2E-21", s.e2e21},
		{"E2E-22", s.e2e22},
		{"E2E-23", s.e2e23},
		{"E2E-25", s.e2e25},
		{"E2E-26", s.e2e26},
		{"E2E-27", s.e2e27},
		{"E2E-28", s.e2e28},
		{"E2E-35", s.e2e35},
		{"E2E-32", s.e2e32},
		{"E2E-33", s.e2e33},
		{"E2E-34", s.e2e34},
		{"E2E-31", s.e2e31},
		{"E2E-24", s.e2e24},
		{"E2E-29", s.e2e29},
		{"E2E-18", s.e2e18},
		{"E2E-19", s.e2e19},
		{"E2E-20", s.e2e20},
		{"E2E-30", s.e2e30},
		{"E2E-36", s.e2e36},
		{"E2E-37", s.e2e37},
		{"E2E-38", s.e2e38},
		{"E2E-39", s.e2e39},
	}
	failed := false
	for _, st := range steps {
		ok := t.Run(st.name, func(t *testing.T) {
			st.fn(t)
		})
		if ok {
			t.Logf("RESULT %s PASS", st.name)
		} else {
			failed = true
			t.Logf("RESULT %s FAIL", st.name)
		}
	}
	if failed {
		t.Log("some E2E checks failed")
	}
}

func (s *suite) waitAdminHealthy(t *testing.T) {
	t.Helper()
	id := containerID(t, "admin-api")
	waitFor(t, 90*time.Second, "admin-api healthy", func() bool {
		out, err := exec.Command("docker", "inspect", "--format", "{{.State.Health.Status}}", id).Output()
		return err == nil && strings.TrimSpace(string(out)) == "healthy"
	})
	waitFor(t, 30*time.Second, "admin-web reachable", func() bool {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.adminURL+"/healthz", nil)
		if err != nil {
			return false
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode == 200
	})
}

func (s *suite) e2e01(t *testing.T) {
	compose(t, "--profile", "dev", "rm", "-sf", "mock-game-server")
	out := compose(t, "ps", "--status", "running", "--format", "{{.Service}}")
	services := strings.Fields(out)
	if len(services) != 8 {
		t.Fatalf("running services without dev profile = %d (%v), want 8", len(services), services)
	}
	for _, svc := range []string{"postgres", "redis", "om-core", "admin-api", "admin-web", "mmf", "director", "frontend"} {
		found := false
		for _, got := range services {
			if got == svc {
				found = true
			}
		}
		if !found {
			t.Errorf("service %s is not running", svc)
		}
	}
	for _, svc := range []string{"postgres", "redis", "admin-api"} {
		id := containerID(t, svc)
		status := strings.TrimSpace(docker(t, "inspect", "--format", "{{.State.Health.Status}}", id))
		if status != "healthy" {
			t.Errorf("%s health = %s, want healthy", svc, status)
		}
	}
	if r := getURL(t, cfg.frontend+"/healthz"); r.status != 200 {
		t.Errorf("frontend /healthz = %d", r.status)
	}
	if r := getURL(t, cfg.adminURL+"/healthz"); r.status != 200 {
		t.Errorf("admin-web /healthz = %d", r.status)
	}

	for _, svc := range []string{"postgres", "redis", "om-core", "mmf", "director", "admin-api"} {
		id := containerID(t, svc)
		ports := strings.TrimSpace(docker(t, "inspect", "--format", "{{json .HostConfig.PortBindings}}", id))
		if ports != "{}" && ports != "null" && ports != "" && strings.Contains(ports, "HostPort") {
			var bindings map[string][]map[string]string
			if err := json.Unmarshal([]byte(ports), &bindings); err == nil {
				for _, list := range bindings {
					for _, b := range list {
						if b["HostPort"] != "" {
							t.Errorf("%s publishes host port %s", svc, b["HostPort"])
						}
					}
				}
			}
		}
	}
	for _, svc := range []string{"frontend", "admin-api", "mmf", "director"} {
		id := containerID(t, svc)
		user := strings.TrimSpace(docker(t, "inspect", "--format", "{{.Config.User}}", id))
		if user == "" || user == "root" || user == "0" {
			t.Errorf("%s runs as root (user=%q)", svc, user)
		}
	}
	webID := containerID(t, "admin-web")
	binding := docker(t, "inspect", "--format", "{{json .HostConfig.PortBindings}}", webID)
	if !strings.Contains(binding, `"HostIp":"127.0.0.1"`) {
		t.Errorf("admin-web is not bound to 127.0.0.1: %s", strings.TrimSpace(binding))
	}
	webUser := strings.TrimSpace(docker(t, "inspect", "--format", "{{.Config.User}}", webID))
	procs := docker(t, "top", webID)
	t.Logf("admin-web configured user=%q; processes:\n%s", webUser, procs)
	if webUser == "" || webUser == "root" || webUser == "0" {
		t.Errorf("admin-web container runs as root")
	}
}

func (s *suite) e2e02(t *testing.T) {
	compose(t, "restart", "admin-api")
	s.waitAdminHealthy(t)
	logs := compose(t, "logs", "--no-color", "admin-api")
	lower := strings.ToLower(logs)
	if strings.Contains(lower, "migrate:") && strings.Contains(lower, "error") {
		t.Errorf("admin-api logs mention migration error")
	}
	id := containerID(t, "admin-api")
	state := strings.TrimSpace(docker(t, "inspect", "--format", "{{.State.Status}} {{.RestartCount}}", id))
	if !strings.HasPrefix(state, "running") {
		t.Errorf("admin-api state = %s", state)
	}
	count := psql(t, `SELECT count(*) FROM information_schema.tables WHERE table_schema='public' AND table_name IN ('admin_users','games','registration_keys','game_servers','audit_logs')`)
	if count != "5" {
		t.Fatalf("application tables = %s, want 5", count)
	}
	versions := psql(t, `SELECT count(*) FROM schema_migrations WHERE version='001_init'`)
	if versions != "1" {
		t.Fatalf("schema_migrations 001_init rows = %s", versions)
	}
}

func (s *suite) e2e04(t *testing.T) {
	logs := compose(t, "logs", "--no-color", "om-core")
	for _, line := range strings.Split(logs, "\n") {
		l := strings.ToUpper(line)
		if strings.Contains(l, "NOAUTH") || strings.Contains(l, "WRONGPASS") || strings.Contains(l, "AUTHENTICATION") && strings.Contains(l, "FAIL") {
			t.Fatalf("om-core log has Redis authentication error: %s", line)
		}
	}
	id := containerID(t, "om-core")
	if st := strings.TrimSpace(docker(t, "inspect", "--format", "{{.State.Status}}", id)); st != "running" {
		t.Fatalf("om-core state = %s", st)
	}
}

func (s *suite) e2e05(t *testing.T) {
	r := s.admin.login(t, cfg.adminUser, s.password)
	expectStatus(t, r, 200, "")
	var cookie *http.Cookie
	for _, c := range r.cookies {
		if c.Name == "mm_admin_session" {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatalf("login did not set mm_admin_session cookie")
	}
	if !cookie.HttpOnly {
		t.Errorf("session cookie is not HttpOnly")
	}
	if cookie.SameSite != http.SameSiteStrictMode {
		t.Errorf("session cookie SameSite = %v, want Strict", cookie.SameSite)
	}
	raw := strings.Join(r.header.Values("Set-Cookie"), ";")
	if !strings.Contains(raw, "SameSite=Strict") || !strings.Contains(strings.ToLower(raw), "httponly") {
		t.Errorf("Set-Cookie missing attributes: %s", strings.ReplaceAll(raw, cookie.Value, "<redacted>"))
	}
	me := s.admin.do(t, http.MethodGet, "/api/admin/auth/me", nil, nil)
	expectStatus(t, me, 200, "")
	body := me.json(t)
	if body["username"] != cfg.adminUser || body["role"] != "super_admin" {
		t.Fatalf("/auth/me = %s", truncate(me.body))
	}
}

func (s *suite) e2e06(t *testing.T) {
	c := newAdminClient()
	r := c.login(t, "e2e_wrong_user", "definitely-wrong-password")
	expectStatus(t, r, 401, "INVALID_CREDENTIALS")

	limited := false
	for i := 0; i < 10; i++ {
		r = c.login(t, "e2e_ratelimit_user", "definitely-wrong-password")
		if r.status == 429 {
			if r.errorCode() != "RATE_LIMITED" {
				t.Fatalf("429 code = %s", r.errorCode())
			}
			limited = true
			break
		}
		if r.status != 401 {
			t.Fatalf("attempt %d status = %d body=%s", i+1, r.status, truncate(r.body))
		}
	}
	if !limited {
		t.Fatalf("login was not rate limited after repeated failures")
	}
}

func (s *suite) e2e07(t *testing.T) {
	anon := newAdminClient()
	r := anon.do(t, http.MethodGet, "/api/admin/games", nil, nil)
	expectStatus(t, r, 401, "UNAUTHENTICATED")

	noCSRF := newAdminClient()
	noCSRF.csrf = false
	r = noCSRF.do(t, http.MethodPost, "/api/admin/auth/login", map[string]string{"username": cfg.adminUser, "password": s.password}, nil)
	expectStatus(t, r, 403, "CSRF_HEADER_MISSING")

	authed := *s.admin
	authed.csrf = false
	r = authed.do(t, http.MethodPost, "/api/admin/games", map[string]any{}, nil)
	expectStatus(t, r, 403, "CSRF_HEADER_MISSING")
}

func (s *suite) e2e08(t *testing.T) {
	c := newAdminClient()
	r := c.login(t, cfg.adminUser, s.password)
	expectStatus(t, r, 200, "")
	var old []*http.Cookie
	for _, ck := range r.cookies {
		if ck.Name == "mm_admin_session" {
			old = append(old, &http.Cookie{Name: ck.Name, Value: ck.Value})
		}
	}
	out := c.do(t, http.MethodPost, "/api/admin/auth/logout", nil, nil)
	expectStatus(t, out, 204, "")

	reuse := newAdminClient()
	reuse.cookies = old
	me := reuse.do(t, http.MethodGet, "/api/admin/auth/me", nil, nil)
	expectStatus(t, me, 401, "UNAUTHENTICATED")

	newPass := s.password + "_changed1"
	ch := s.admin.do(t, http.MethodPost, "/api/admin/auth/change-password", map[string]string{
		"current_password": s.password,
		"new_password":     newPass,
	}, nil)
	expectStatus(t, ch, 204, "")

	oldLogin := newAdminClient().login(t, cfg.adminUser, s.password)
	expectStatus(t, oldLogin, 401, "INVALID_CREDENTIALS")

	fresh := newAdminClient()
	nl := fresh.login(t, cfg.adminUser, newPass)
	expectStatus(t, nl, 200, "")
	s.password = newPass
	s.admin = fresh
}

func (s *suite) e2e03(t *testing.T) {
	role := psql(t, fmt.Sprintf(`SELECT role FROM admin_users WHERE username='%s'`, strings.ReplaceAll(cfg.adminUser, "'", "''")))
	if role != "super_admin" {
		t.Fatalf("seeded role = %q, want super_admin", role)
	}
	compose(t, "restart", "admin-api")
	s.waitAdminHealthy(t)
	c := newAdminClient()
	r := c.login(t, cfg.adminUser, s.password)
	expectStatus(t, r, 200, "")
	s.admin = c
}

func gameBody(id, status string, modes ...map[string]any) map[string]any {
	list := make([]any, 0, len(modes))
	for _, m := range modes {
		list = append(list, m)
	}
	return map[string]any{
		"game_id":     id,
		"name":        "Demo " + id,
		"description": "",
		"status":      status,
		"modes":       list,
	}
}

func (s *suite) createGame(t *testing.T, id string, modes ...map[string]any) {
	t.Helper()
	r := s.admin.do(t, http.MethodPost, "/api/admin/games", gameBody(id, "enabled", modes...), nil)
	if r.status == 409 {
		return
	}
	expectStatus(t, r, 201, "")
}

func (s *suite) e2e09(t *testing.T) {
	squad := duelMode("squad_2v2", 2, 60)
	timeoutMode := duelMode("quick_timeout", 1, 10)
	r := s.admin.do(t, http.MethodPost, "/api/admin/games", gameBody("game_demo_1v1", "enabled", duelMode("duel", 1, 60), squad, timeoutMode), nil)
	expectStatus(t, r, 201, "")

	dup := s.admin.do(t, http.MethodPost, "/api/admin/games", gameBody("game_demo_1v1", "enabled", duelMode("duel", 1, 60)), nil)
	expectStatus(t, dup, 409, "")

	bad := duelMode("duel", 1, 60)
	bad["max_mmr_range"] = 50
	r = s.admin.do(t, http.MethodPost, "/api/admin/games", gameBody("game_bad_mode", "enabled", bad), nil)
	expectStatus(t, r, 400, "VALIDATION_ERROR")

	s.createGame(t, "game_demo_2", duelMode("duel", 1, 60))
}

func (s *suite) updateGame(t *testing.T, id, status string, modes ...map[string]any) {
	t.Helper()
	body := gameBody(id, status, modes...)
	delete(body, "game_id")
	r := s.admin.do(t, http.MethodPut, "/api/admin/games/"+id, body, nil)
	expectStatus(t, r, 200, "")
}

func demoModes(duel map[string]any) []map[string]any {
	return []map[string]any{duel, duelMode("squad_2v2", 2, 60), duelMode("quick_timeout", 1, 10)}
}

func (s *suite) e2e10(t *testing.T) {
	m := duelMode("duel", 1, 60)
	m["display_name"] = "Duel updated by E2E"
	m["max_mmr_range"] = 650
	s.updateGame(t, "game_demo_1v1", "enabled", demoModes(m)...)
	cached := redisCmd(t, "GET", "mm:cfg:game:game_demo_1v1")
	if !strings.Contains(cached, "Duel updated by E2E") || !strings.Contains(cached, "650") {
		t.Fatalf("redis cache mm:cfg:game:game_demo_1v1 not updated: %s", cached)
	}
}

func (s *suite) e2e11(t *testing.T) {
	s.updateGame(t, "game_demo_1v1", "disabled", demoModes(duelMode("duel", 1, 60))...)
	c := dialWS(t)
	c.findMatch(t, "mock:u_e2e11:1000", "game_demo_1v1", "duel", "")
	c.expectError(t, "GAME_DISABLED", 10*time.Second)
	c.close()

	m := duelMode("duel", 1, 60)
	m["display_name"] = "Duel updated by E2E"
	m["max_mmr_range"] = 650
	s.updateGame(t, "game_demo_1v1", "enabled", demoModes(m)...)

	c = dialWS(t)
	c.findMatch(t, "mock:u_e2e11:1000", "game_demo_1v1", "duel", "")
	q := c.expectType(t, "queued", 10*time.Second)
	c.send(t, map[string]any{"type": "cancel_match", "ticket_id": str(q, "ticket_id")})
	c.expectType(t, "canceled", 10*time.Second)
	c.close()

	c = dialWS(t)
	c.findMatch(t, "mock:u_e2e11b:1000", "game_missing", "duel", "")
	c.expectError(t, "GAME_NOT_FOUND", 10*time.Second)
	c.findMatch(t, "mock:u_e2e11b:1000", "game_demo_1v1", "missing_mode", "")
	c.expectError(t, "INVALID_MODE", 10*time.Second)
	c.close()
}

func (s *suite) createKey(t *testing.T, game string, autoApprove bool) (string, string) {
	t.Helper()
	r := s.admin.do(t, http.MethodPost, "/api/admin/games/"+game+"/registration-keys", map[string]any{
		"name": "e2e", "region": nil, "auto_approve": autoApprove,
	}, nil)
	expectStatus(t, r, 201, "")
	body := r.json(t)
	key, _ := body["key"].(string)
	id, _ := body["id"].(string)
	return key, id
}

func (s *suite) e2e12(t *testing.T) {
	key, id := s.createKey(t, "game_demo_1v1", true)
	if !strings.HasPrefix(key, "mm_reg_") {
		t.Fatalf("key does not start with mm_reg_")
	}
	s.regKey, s.regKeyID = key, id

	list := s.admin.do(t, http.MethodGet, "/api/admin/games/game_demo_1v1/registration-keys", nil, nil)
	expectStatus(t, list, 200, "")
	if strings.Contains(string(list.body), key) {
		t.Fatalf("key list contains the plaintext key")
	}
	var parsed struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(list.body, &parsed); err != nil {
		t.Fatal(err)
	}
	for _, item := range parsed.Items {
		if _, ok := item["key"]; ok {
			t.Fatalf("key list item contains field key")
		}
	}
	sum := sha256.Sum256([]byte(key))
	want := hex.EncodeToString(sum[:])
	got := psql(t, fmt.Sprintf(`SELECT key_hash FROM registration_keys WHERE id='%s'`, id))
	if got != want {
		t.Fatalf("stored key_hash does not equal SHA-256 of key")
	}
	plain := psql(t, fmt.Sprintf(`SELECT count(*) FROM registration_keys WHERE key_hash='%s' OR key_prefix='%s'`, key, key))
	if plain != "0" {
		t.Fatalf("plaintext key stored in database")
	}
}

func registerBody(serverID, gameID, controlURL string) map[string]any {
	return map[string]any{
		"server_id":   serverID,
		"game_id":     gameID,
		"region":      "ap-southeast",
		"client_host": "127.0.0.1",
		"client_port": 7777,
		"control_url": controlURL,
		"max_rooms":   50,
	}
}

func (s *suite) register(t *testing.T, key string, body map[string]any) httpResult {
	t.Helper()
	headers := map[string]string{}
	if key != "" {
		headers["Authorization"] = "Bearer " + key
	}
	return postJSON(t, cfg.adminURL+"/api/internal/servers/register", body, headers)
}

func (s *suite) serverStatus(t *testing.T, id string) (string, string, bool) {
	t.Helper()
	r := s.admin.do(t, http.MethodGet, "/api/admin/servers/"+id, nil, nil)
	if r.status == 404 {
		return "", "", false
	}
	expectStatus(t, r, 200, "")
	b := r.json(t)
	return str(b, "status"), str(b, "source"), true
}

func (s *suite) startMockWithKey(t *testing.T) {
	t.Helper()
	prev := os.Getenv("MOCK_GS_REGISTRATION_KEY")
	if err := os.Setenv("MOCK_GS_REGISTRATION_KEY", s.regKey); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Setenv("MOCK_GS_REGISTRATION_KEY", prev); err != nil {
			t.Logf("restore env: %v", err)
		}
	})
	compose(t, "--profile", "dev", "up", "-d", "--force-recreate", "mock-game-server")
}

func (s *suite) e2e13(t *testing.T) {
	s.startMockWithKey(t)
	waitFor(t, 90*time.Second, "mock-game-server auto registration", func() bool {
		status, source, ok := s.serverStatus(t, "mock-gs-01")
		return ok && status == "enabled" && source == "auto"
	})
	row := psql(t, `SELECT source || '|' || status FROM game_servers WHERE server_id='mock-gs-01'`)
	if row != "auto|enabled" {
		t.Fatalf("game_servers row = %q", row)
	}
	audit := psql(t, `SELECT count(*) FROM audit_logs WHERE action='server.auto_register' AND target_id='mock-gs-01'`)
	if audit == "0" {
		t.Fatalf("audit log server.auto_register missing")
	}
}

func (s *suite) e2e14(t *testing.T) {
	body := registerBody("e2e-key-check", "game_demo_1v1", "http://mock-game-server:9000")

	r := s.register(t, "mm_reg_"+strings.Repeat("A", 43), body)
	expectStatus(t, r, 401, "REGISTRATION_KEY_INVALID")

	revoked, revokedID := s.createKey(t, "game_demo_1v1", true)
	del := s.admin.do(t, http.MethodDelete, "/api/admin/registration-keys/"+revokedID, nil, nil)
	expectStatus(t, del, 204, "")
	r = s.register(t, revoked, body)
	expectStatus(t, r, 401, "REGISTRATION_KEY_REVOKED")

	otherKey, _ := s.createKey(t, "game_demo_2", true)
	r = s.register(t, otherKey, body)
	expectStatus(t, r, 403, "REGISTRATION_KEY_SCOPE_MISMATCH")

	r = s.register(t, "", body)
	expectStatus(t, r, 401, "REGISTRATION_KEY_MISSING")
}

func (s *suite) e2e15(t *testing.T) {
	r := s.register(t, s.regKey, registerBody("e2e-unreachable", "game_demo_1v1", "http://unreachable-game-server:9000"))
	expectStatus(t, r, 422, "SERVER_HEALTHCHECK_FAILED")

	r = s.register(t, s.regKey, registerBody("e2e-mismatch", "game_demo_1v1", "http://mock-game-server:9000"))
	expectStatus(t, r, 422, "SERVER_HEALTHCHECK_FAILED")

	n := psql(t, `SELECT count(*) FROM game_servers WHERE server_id IN ('e2e-unreachable','e2e-mismatch')`)
	if n != "0" {
		t.Fatalf("failed registration created %s records", n)
	}
}

func networkName(t *testing.T) string {
	t.Helper()
	id := containerID(t, "admin-api")
	out := docker(t, "inspect", "--format", "{{range $k, $v := .NetworkSettings.Networks}}{{$k}} {{end}}", id)
	fields := strings.Fields(out)
	if len(fields) == 0 {
		t.Fatal("admin-api network not found")
	}
	return fields[0]
}

func (s *suite) runExtraMock(t *testing.T, name, serverID, gameID string, register bool, key string) {
	t.Helper()
	_ = exec.Command("docker", "rm", "-f", name).Run()
	mockID := containerID(t, "mock-game-server")
	image := strings.TrimSpace(docker(t, "inspect", "--format", "{{.Config.Image}}", mockID))
	args := []string{
		"run", "-d", "--name", name, "--network", networkName(t),
		"--env-file", envFileForExtra(t),
		"-e", "SERVER_ID=" + serverID,
		"-e", "GAME_ID=" + gameID,
		"-e", "REGION=ap-southeast",
		"-e", "CONTROL_URL=http://" + name + ":9000",
		"-e", "CONTROL_LISTEN_ADDR=:9000",
		"-e", "MOCK_GS_CLIENT_LISTEN_ADDR=:7777",
		"-e", "MAX_ROOMS=50",
	}
	if register {
		args = append(args, "-e", "MATCHMAKING_REGISTER_URL=http://admin-api:8082", "-e", "MM_REGISTRATION_KEY="+key)
	} else {
		args = append(args, "-e", "MATCHMAKING_REGISTER_URL=", "-e", "MM_REGISTRATION_KEY=")
	}
	args = append(args, image)
	docker(t, args...)
	t.Cleanup(func() {
		if out, err := exec.Command("docker", "rm", "-f", name).CombinedOutput(); err != nil {
			t.Logf("remove %s: %v %s", name, err, out)
		}
	})
}

// envFileForExtra writes GAME_SERVER_SECRET from the running mock container into a
// temporary env file so the value never appears in command output.
func envFileForExtra(t *testing.T) string {
	t.Helper()
	id := containerID(t, "mock-game-server")
	out := docker(t, "inspect", "--format", "{{range .Config.Env}}{{println .}}{{end}}", id)
	var secretLine string
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "GAME_SERVER_SECRET=") {
			secretLine = strings.TrimSpace(line)
		}
	}
	path := filepath.Join(t.TempDir(), "extra.env")
	if err := os.WriteFile(path, []byte(secretLine+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func (s *suite) e2e16(t *testing.T) {
	key, _ := s.createKey(t, "game_demo_2", false)
	s.runExtraMock(t, "e2e-pending-gs", "e2e-pending-gs", "game_demo_2", true, key)
	waitFor(t, 60*time.Second, "pending registration", func() bool {
		status, source, ok := s.serverStatus(t, "e2e-pending-gs")
		return ok && status == "pending" && source == "auto"
	})

	a := dialWS(t)
	b := dialWS(t)
	a.findMatch(t, "mock:u_pend_a:1000", "game_demo_2", "duel", "")
	b.findMatch(t, "mock:u_pend_b:1000", "game_demo_2", "duel", "")
	a.expectType(t, "queued", 10*time.Second)
	b.expectType(t, "queued", 10*time.Second)
	a.expectNone(t, 6*time.Second, "match_found")
	a.close()
	b.close()

	r := s.admin.do(t, http.MethodPost, "/api/admin/servers/e2e-pending-gs/approve", nil, nil)
	expectStatus(t, r, 200, "")
	if st := str(r.json(t), "status"); st != "enabled" {
		t.Fatalf("approved status = %s", st)
	}
	r = s.admin.do(t, http.MethodPost, "/api/admin/servers/e2e-pending-gs/approve", nil, nil)
	expectStatus(t, r, 409, "INVALID_STATUS_TRANSITION")

	del := s.admin.do(t, http.MethodDelete, "/api/admin/servers/e2e-pending-gs", nil, nil)
	expectStatus(t, del, 204, "")
}

func (s *suite) e2e17(t *testing.T) {
	r := s.admin.do(t, http.MethodPost, "/api/admin/servers", map[string]any{
		"server_id":   "gs-manual-01",
		"game_id":     "game_demo_2",
		"region":      "ap-southeast",
		"client_host": "127.0.0.1",
		"client_port": 7777,
		"control_url": "http://mock-game-server:9000",
		"max_rooms":   50,
		"status":      "disabled",
	}, nil)
	expectStatus(t, r, 201, "")
	if src := str(r.json(t), "source"); src != "manual" {
		t.Fatalf("source = %s, want manual", src)
	}
	key, _ := s.createKey(t, "game_demo_2", true)
	reg := s.register(t, key, registerBody("gs-manual-01", "game_demo_2", "http://mock-game-server:9000"))
	expectStatus(t, reg, 409, "SERVER_ID_CONFLICT")
}

type pair struct {
	a, b   *wsClient
	ma, mb map[string]any
}

var clients struct {
	a, b *wsClient
}

func (s *suite) e2e21(t *testing.T) {
	clients.a = dialWS(t)
	clients.b = dialWS(t)
	clients.a.findMatch(t, "mock:u_101:1000", "game_demo_1v1", "duel", "ap-southeast")
	clients.b.findMatch(t, "mock:u_204:1050", "game_demo_1v1", "duel", "ap-southeast")
	for _, c := range []*wsClient{clients.a, clients.b} {
		q := c.expectType(t, "queued", 10*time.Second)
		if !strings.HasPrefix(str(q, "ticket_id"), "tkt_") {
			t.Fatalf("queued ticket_id = %v", q["ticket_id"])
		}
	}
}

func (s *suite) e2e22(t *testing.T) {
	if clients.a == nil || clients.b == nil {
		t.Fatal("E2E-21 did not create clients")
	}
	s.match = clients.a.expectType(t, "match_found", 20*time.Second)
	s.match2 = clients.b.expectType(t, "match_found", 20*time.Second)
	if str(s.match, "match_id") == "" || str(s.match, "match_id") != str(s.match2, "match_id") {
		t.Fatalf("match_id differs: %v vs %v", s.match["match_id"], s.match2["match_id"])
	}
	for _, m := range []map[string]any{s.match, s.match2} {
		if str(m, "server_id") != "mock-gs-01" {
			t.Errorf("server_id = %v", m["server_id"])
		}
		exp, _ := m["expires_at"].(float64)
		delta := time.Until(time.Unix(int64(exp), 0))
		if delta < 45*time.Second || delta > 65*time.Second {
			t.Errorf("expires_at is %s from now, want about 60s", delta.Round(time.Second))
		}
		if len(str(m, "join_token")) != 43 {
			t.Errorf("join_token length = %d", len(str(m, "join_token")))
		}
	}
	if str(s.match, "join_token") == str(s.match2, "join_token") {
		t.Errorf("join tokens are equal")
	}
	teams := map[float64]bool{}
	for _, m := range []map[string]any{s.match, s.match2} {
		team, _ := m["team"].(float64)
		teams[team] = true
	}
	if !teams[1] || !teams[2] {
		t.Errorf("teams = %v, want 1 and 2", teams)
	}
	s.expire = str(s.match2, "join_token")
	exp, _ := s.match2["expires_at"].(float64)
	s.expireAt = time.Unix(int64(exp), 0)
	clients.a.close()
	clients.b.close()
}

func join(t *testing.T, token, user string) httpResult {
	t.Helper()
	body := map[string]any{"join_token": token}
	if user != "" {
		body["user_id"] = user
	}
	return postJSON(t, cfg.joinURL, body, nil)
}

func joinError(r httpResult) string {
	var m map[string]any
	if err := json.Unmarshal(r.body, &m); err != nil {
		return ""
	}
	return str(m, "error")
}

func (s *suite) e2e23(t *testing.T) {
	if s.match == nil {
		t.Fatal("no match from E2E-22")
	}
	r := join(t, str(s.match, "join_token"), "u_101")
	expectStatus(t, r, 200, "")
	if ok, _ := r.json(t)["ok"].(bool); !ok {
		t.Fatalf("join response: %s", truncate(r.body))
	}
	r = join(t, str(s.match, "join_token"), "u_101")
	if r.status != 409 || joinError(r) != "TOKEN_ALREADY_USED" {
		t.Fatalf("reuse: status=%d body=%s", r.status, truncate(r.body))
	}
	r = join(t, strings.Repeat("Z", 43), "")
	if r.status != 404 || joinError(r) != "TOKEN_NOT_FOUND" {
		t.Fatalf("fake token: status=%d body=%s", r.status, truncate(r.body))
	}
}

func (s *suite) e2e24(t *testing.T) {
	if s.expire == "" {
		t.Fatal("no token saved for expiry check")
	}
	if wait := time.Until(s.expireAt.Add(2 * time.Second)); wait > 0 {
		time.Sleep(wait)
	}
	r := join(t, s.expire, "u_204")
	if r.status != 410 || joinError(r) != "TOKEN_EXPIRED" {
		t.Fatalf("expired token: status=%d body=%s", r.status, truncate(r.body))
	}
}

func (s *suite) e2e25(t *testing.T) {
	c := dialWS(t)
	c.findMatch(t, "mock:invalid", "game_demo_1v1", "duel", "")
	c.expectError(t, "INVALID_TOKEN", 10*time.Second)
	c.findMatch(t, "mock:banned:u_9", "game_demo_1v1", "duel", "")
	c.expectError(t, "USER_BANNED", 10*time.Second)
	c.send(t, map[string]any{"type": "find_match", "token": "mock:u_payload:1000", "mode": "duel"})
	c.expectError(t, "INVALID_PAYLOAD", 10*time.Second)
	c.close()
}

func cancelQueued(t *testing.T, c *wsClient, ticket string) {
	t.Helper()
	c.send(t, map[string]any{"type": "cancel_match", "ticket_id": ticket})
	m := c.expectType(t, "canceled", 10*time.Second)
	if str(m, "reason") != "client_cancel" {
		t.Fatalf("cancel reason = %v", m["reason"])
	}
}

func (s *suite) e2e26(t *testing.T) {
	a := dialWS(t)
	a.findMatch(t, "mock:u_dup:1000", "game_demo_1v1", "quick_timeout", "")
	q := a.expectType(t, "queued", 10*time.Second)

	b := dialWS(t)
	b.findMatch(t, "mock:u_dup:1000", "game_demo_1v1", "quick_timeout", "")
	b.expectError(t, "ALREADY_IN_QUEUE", 10*time.Second)

	cancelQueued(t, a, str(q, "ticket_id"))

	b.findMatch(t, "mock:u_dup:1000", "game_demo_1v1", "quick_timeout", "")
	q2 := b.expectType(t, "queued", 10*time.Second)
	cancelQueued(t, b, str(q2, "ticket_id"))
	a.close()
	b.close()
}

func (s *suite) e2e27(t *testing.T) {
	a := dialWS(t)
	a.findMatch(t, "mock:u_cancel:1000", "game_demo_1v1", "duel", "")
	q := a.expectType(t, "queued", 10*time.Second)
	cancelQueued(t, a, str(q, "ticket_id"))

	b := dialWS(t)
	b.findMatch(t, "mock:u_after_cancel:1000", "game_demo_1v1", "duel", "")
	q2 := b.expectType(t, "queued", 10*time.Second)
	b.expectNone(t, 5*time.Second, "match_found")
	cancelQueued(t, b, str(q2, "ticket_id"))
	a.close()
	b.close()
}

func (s *suite) e2e28(t *testing.T) {
	a := dialWS(t)
	a.findMatch(t, "mock:u_disc:1000", "game_demo_1v1", "duel", "")
	a.expectType(t, "queued", 10*time.Second)
	a.close()

	waitFor(t, 10*time.Second, "user lock released", func() bool {
		return redisCmd(t, "EXISTS", "mm:user_ticket:game_demo_1v1:u_disc") == "0"
	})

	b := dialWS(t)
	b.findMatch(t, "mock:u_disc:1000", "game_demo_1v1", "duel", "")
	q := b.expectType(t, "queued", 10*time.Second)
	cancelQueued(t, b, str(q, "ticket_id"))
	b.close()
}

func (s *suite) e2e35(t *testing.T) {
	c := dialWS(t)
	c.findMatch(t, "mock:u_overview:1000", "game_demo_1v1", "duel", "")
	q := c.expectType(t, "queued", 10*time.Second)

	waitFor(t, 10*time.Second, "overview queued players", func() bool {
		r := s.admin.do(t, http.MethodGet, "/api/admin/overview", nil, nil)
		if r.status != 200 {
			return false
		}
		b := r.json(t)
		total, _ := b["queued_players_total"].(float64)
		servers, _ := b["servers"].(map[string]any)
		byStatus, _ := servers["by_status"].(map[string]any)
		enabled, _ := byStatus["enabled"].(float64)
		return total >= 1 && enabled >= 1
	})
	cancelQueued(t, c, str(q, "ticket_id"))
	c.close()
}

func (s *suite) e2e32(t *testing.T) {
	// Different games.
	a := dialWS(t)
	b := dialWS(t)
	a.findMatch(t, "mock:u_g1:1000", "game_demo_1v1", "duel", "")
	b.findMatch(t, "mock:u_g2:1000", "game_demo_2", "duel", "")
	qa := a.expectType(t, "queued", 10*time.Second)
	qb := b.expectType(t, "queued", 10*time.Second)
	a.expectNone(t, 5*time.Second, "match_found")
	b.expectNone(t, 1*time.Second, "match_found")
	cancelQueued(t, a, str(qa, "ticket_id"))
	cancelQueued(t, b, str(qb, "ticket_id"))
	a.close()
	b.close()

	// Different regions.
	a = dialWS(t)
	b = dialWS(t)
	a.findMatch(t, "mock:u_r1:1000", "game_demo_1v1", "duel", "ap-southeast")
	b.findMatch(t, "mock:u_r2:1000", "game_demo_1v1", "duel", "eu-west")
	qa = a.expectType(t, "queued", 10*time.Second)
	qb = b.expectType(t, "queued", 10*time.Second)
	a.expectNone(t, 5*time.Second, "match_found")
	b.expectNone(t, 1*time.Second, "match_found")
	cancelQueued(t, a, str(qa, "ticket_id"))
	cancelQueued(t, b, str(qb, "ticket_id"))
	a.close()
	b.close()
}

func (s *suite) e2e33(t *testing.T) {
	a := dialWS(t)
	b := dialWS(t)
	start := time.Now()
	a.findMatch(t, "mock:u_mmr_a:1000", "game_demo_1v1", "duel", "")
	b.findMatch(t, "mock:u_mmr_b:1500", "game_demo_1v1", "duel", "")
	a.expectType(t, "queued", 10*time.Second)
	b.expectType(t, "queued", 10*time.Second)
	a.expectNone(t, 5*time.Second, "match_found")

	ma := a.next(t, 90*time.Second)
	mb := b.next(t, 30*time.Second)
	elapsed := time.Since(start)
	switch ma["type"] {
	case "match_found":
		if mb["type"] != "match_found" || str(ma, "match_id") != str(mb, "match_id") {
			t.Fatalf("second client result = %v", redact(mb))
		}
		// Difference 500 needs allowed range >= 500: 100 + 50*floor(wait/10) >= 500 => wait >= 80s.
		if elapsed < 60*time.Second {
			t.Fatalf("matched after %s, expected matching only after MMR range expanded", elapsed.Round(time.Second))
		}
		t.Logf("MMR 1000 and 1500 matched after %s", elapsed.Round(time.Second))
	case "error":
		if ma["code"] != "QUEUE_TIMEOUT" {
			t.Fatalf("unexpected error %v", ma["code"])
		}
		t.Logf("MMR 1000 and 1500 ended with QUEUE_TIMEOUT after %s", elapsed.Round(time.Second))
	default:
		t.Fatalf("unexpected message %v", redact(ma))
	}
	a.close()
	b.close()
}

func (s *suite) e2e34(t *testing.T) {
	cs := make([]*wsClient, 4)
	for i := range cs {
		cs[i] = dialWS(t)
		cs[i].findMatch(t, fmt.Sprintf("mock:u_squad_%d:%d", i, 1000+i*10), "game_demo_1v1", "squad_2v2", "")
	}
	for _, c := range cs {
		c.expectType(t, "queued", 10*time.Second)
	}
	matchID := ""
	teams := map[float64]int{}
	for _, c := range cs {
		m := c.expectType(t, "match_found", 20*time.Second)
		if matchID == "" {
			matchID = str(m, "match_id")
		} else if str(m, "match_id") != matchID {
			t.Fatalf("match_id differs among 2v2 players")
		}
		team, _ := m["team"].(float64)
		teams[team]++
		players, _ := m["players"].([]any)
		if len(players) != 4 {
			t.Errorf("players in match = %d, want 4", len(players))
		}
		c.close()
	}
	if teams[1] != 2 || teams[2] != 2 {
		t.Fatalf("team distribution = %v, want 2 and 2", teams)
	}
}

func (s *suite) e2e31(t *testing.T) {
	limited := false
	for i := 0; i < 15; i++ {
		c := dialWS(t)
		c.findMatch(t, "mock:u_ratelimit:1000", "game_missing", "duel", "")
		m := c.next(t, 10*time.Second)
		c.close()
		if m["type"] == "error" && m["code"] == "RATE_LIMITED" {
			limited = true
			t.Logf("RATE_LIMITED after %d requests", i+1)
			break
		}
	}
	if !limited {
		t.Fatalf("user rate limit did not trigger")
	}
}

func (s *suite) e2e29(t *testing.T) {
	c := dialWS(t)
	start := time.Now()
	c.findMatch(t, "mock:u_timeout:1000", "game_demo_1v1", "quick_timeout", "")
	c.expectType(t, "queued", 10*time.Second)
	c.expectError(t, "QUEUE_TIMEOUT", 40*time.Second)
	t.Logf("QUEUE_TIMEOUT after %s", time.Since(start).Round(time.Second))
	c.close()
}

func (s *suite) ping(t *testing.T, id string) bool {
	t.Helper()
	r := s.admin.do(t, http.MethodPost, "/api/admin/servers/"+id+"/ping", nil, nil)
	expectStatus(t, r, 200, "")
	health, _ := r.json(t)["health"].(map[string]any)
	ok, _ := health["ok"].(bool)
	return ok
}

func (s *suite) e2e18(t *testing.T) {
	if !s.ping(t, "mock-gs-01") {
		t.Fatalf("ping health.ok=false while mock server is running")
	}
	compose(t, "--profile", "dev", "stop", "mock-game-server")
	if s.ping(t, "mock-gs-01") {
		t.Fatalf("ping health.ok=true while mock server is stopped")
	}
}

func (s *suite) e2e19(t *testing.T) {
	// mock-game-server was stopped with SIGTERM by E2E-18.
	waitFor(t, 15*time.Second, "mock-gs-01 offline after graceful stop", func() bool {
		status, _, ok := s.serverStatus(t, "mock-gs-01")
		return ok && status == "offline"
	})
	compose(t, "--profile", "dev", "start", "mock-game-server")
	waitFor(t, 90*time.Second, "mock-gs-01 enabled after restart", func() bool {
		status, _, ok := s.serverStatus(t, "mock-gs-01")
		return ok && status == "enabled"
	})
}

func overviewCooldown(t *testing.T, s *suite, id string) bool {
	t.Helper()
	r := s.admin.do(t, http.MethodGet, "/api/admin/overview", nil, nil)
	if r.status != 200 {
		return false
	}
	list, _ := r.json(t)["cooldown_servers"].([]any)
	for _, item := range list {
		m, _ := item.(map[string]any)
		if str(m, "server_id") == id {
			return true
		}
	}
	return false
}

func (s *suite) driveLobbies(t *testing.T, game, prefix string, duration time.Duration, observe func()) {
	t.Helper()
	deadline := time.Now().Add(duration)
	i := 0
	for time.Now().Before(deadline) {
		a := dialWS(t)
		b := dialWS(t)
		a.findMatch(t, fmt.Sprintf("mock:%s_a%d:1000", prefix, i), game, "duel", "")
		b.findMatch(t, fmt.Sprintf("mock:%s_b%d:1000", prefix, i), game, "duel", "")
		i++
		end := time.Now().Add(4 * time.Second)
		for time.Now().Before(end) {
			if observe != nil {
				observe()
			}
			time.Sleep(500 * time.Millisecond)
		}
		a.close()
		b.close()
		if observe != nil {
			observe()
		}
	}
}

func (s *suite) e2e20(t *testing.T) {
	id := containerID(t, "mock-game-server")
	docker(t, "update", "--restart=no", id)
	docker(t, "kill", id)

	sawCooldown := false
	s.driveLobbies(t, "game_demo_1v1", "u_kill", 150*time.Second, func() {
		if overviewCooldown(t, s, "mock-gs-01") {
			sawCooldown = true
		}
		status, _, ok := s.serverStatus(t, "mock-gs-01")
		if ok && status == "offline" && sawCooldown {
			return
		}
	})
	status, _, _ := s.serverStatus(t, "mock-gs-01")
	// Continue until offline if needed.
	deadline := time.Now().Add(60 * time.Second)
	for status != "offline" && time.Now().Before(deadline) {
		s.driveLobbies(t, "game_demo_1v1", fmt.Sprintf("u_killx%d", time.Now().UnixNano()%1000), 10*time.Second, func() {
			if overviewCooldown(t, s, "mock-gs-01") {
				sawCooldown = true
			}
		})
		status, _, _ = s.serverStatus(t, "mock-gs-01")
	}
	if status != "offline" {
		t.Errorf("auto server status after kill = %s, want offline", status)
	}
	if !sawCooldown {
		t.Errorf("mock-gs-01 never appeared in overview cooldown_servers")
	}
	audit := psql(t, `SELECT count(*) FROM audit_logs WHERE action='server.auto_offline' AND target_id='mock-gs-01'`)
	if audit == "0" {
		t.Errorf("audit server.auto_offline missing")
	}

	// Manual server in the same situation: only cooldown.
	s.createGame(t, "game_manual_fail", duelMode("duel", 1, 60))
	r := s.admin.do(t, http.MethodPost, "/api/admin/servers", map[string]any{
		"server_id":   "gs-manual-dead",
		"game_id":     "game_manual_fail",
		"region":      "ap-southeast",
		"client_host": "127.0.0.1",
		"client_port": 7777,
		"control_url": "http://unreachable-manual-server:9000",
		"max_rooms":   50,
		"status":      "enabled",
	}, nil)
	expectStatus(t, r, 201, "")
	manualCooldown := false
	s.driveLobbies(t, "game_manual_fail", "u_manual", 100*time.Second, func() {
		if overviewCooldown(t, s, "gs-manual-dead") {
			manualCooldown = true
		}
	})
	status, source, _ := s.serverStatus(t, "gs-manual-dead")
	if source != "manual" || status != "enabled" {
		t.Errorf("manual server = source %s status %s, want manual/enabled", source, status)
	}
	if !manualCooldown {
		t.Errorf("manual server never appeared in cooldown_servers")
	}
}

func (s *suite) e2e30(t *testing.T) {
	s.createGame(t, "game_no_server", duelMode("duel", 1, 120))
	a := dialWS(t)
	b := dialWS(t)
	a.findMatch(t, "mock:u_nosrv_a:1000", "game_no_server", "duel", "")
	b.findMatch(t, "mock:u_nosrv_b:1000", "game_no_server", "duel", "")
	a.expectType(t, "queued", 10*time.Second)
	b.expectType(t, "queued", 10*time.Second)
	a.expectError(t, "NO_SERVER_AVAILABLE", 60*time.Second)
	b.expectError(t, "NO_SERVER_AVAILABLE", 30*time.Second)
	a.close()
	b.close()
}

func (s *suite) e2e36(t *testing.T) {
	actions := map[string]bool{}
	var all []byte
	for page := 1; page <= 20; page++ {
		r := s.admin.do(t, http.MethodGet, fmt.Sprintf("/api/admin/audit-logs?page=%d&page_size=100", page), nil, nil)
		expectStatus(t, r, 200, "")
		all = append(all, r.body...)
		var parsed struct {
			Items []struct {
				Action string          `json:"action"`
				Diff   json.RawMessage `json:"diff"`
			} `json:"items"`
		}
		if err := json.Unmarshal(r.body, &parsed); err != nil {
			t.Fatal(err)
		}
		for _, it := range parsed.Items {
			actions[it.Action] = true
			d := strings.ToLower(string(it.Diff))
			for _, bad := range []string{"password", "password_hash", "key_hash", `"key"`} {
				if strings.Contains(d, bad) {
					t.Errorf("audit diff for %s contains %q", it.Action, bad)
				}
			}
			// key_prefix (16 ký tự đầu) được phép hiển thị để nhận diện; key đầy đủ thì không.
			if fullKeyPattern.MatchString(string(it.Diff)) {
				t.Errorf("audit diff for %s contains a full registration key", it.Action)
			}
		}
		if len(parsed.Items) < 100 {
			break
		}
	}
	for _, a := range []string{"game.create", "registration_key.create", "server.auto_register", "auth.login"} {
		if !actions[a] {
			t.Errorf("audit logs missing action %s", a)
		}
	}
	for _, secret := range []string{s.password, cfg.adminPass, s.regKey} {
		if secret != "" && strings.Contains(string(all), secret) {
			t.Errorf("audit log response contains a secret value")
		}
	}
}

func runCmd(t *testing.T, dir, name string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s failed: %v\n%s", name, strings.Join(args, " "), err, truncate(out))
	}
	t.Logf("%s %s: ok", name, strings.Join(args, " "))
}

func (s *suite) e2e37(t *testing.T) {
	runCmd(t, cfg.root, "go", "vet", "./...")
	runCmd(t, cfg.root, "go", "test", "./...")
	web := filepath.Join(cfg.root, "web", "admin")
	if _, err := os.Stat(filepath.Join(web, "node_modules")); err != nil {
		npm := "npm"
		if _, err := exec.LookPath("npm.cmd"); err == nil {
			npm = "npm.cmd"
		}
		runCmd(t, web, npm, "ci")
	}
	npm := "npm"
	if _, err := exec.LookPath("npm.cmd"); err == nil {
		npm = "npm.cmd"
	}
	runCmd(t, web, npm, "run", "build")
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(cfg.root, path))
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func (s *suite) e2e38(t *testing.T) {
	readme := readFile(t, "README.md")
	for _, want := range []string{
		"Docker Compose v2",
		"cp .env.example .env",
		"docker compose up -d",
		"docker compose --profile dev up -d",
		"http://127.0.0.1:8081",
		"ADMIN_INIT_USER",
		"ADMIN_INIT_PASSWORD",
		"ws://127.0.0.1:8080/ws/matchmaking",
		"AUTH_MODE=mock",
		"mock:u_101:1000",
		"MOCK_GS_REGISTRATION_KEY",
		"/internal/health",
		"/internal/rooms/allocate",
		"/api/internal/servers/register",
		"/api/internal/servers/deregister",
		"Apache-2.0",
	} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.md missing %q", want)
		}
	}
	envExample := readFile(t, ".env.example")
	for _, key := range []string{
		"LOG_LEVEL", "DEFAULT_REGION", "CONFIG_RESYNC_INTERVAL_SEC",
		"POSTGRES_DB", "POSTGRES_USER", "POSTGRES_PASSWORD",
		"REDIS_USERNAME", "REDIS_PASSWORD", "REDIS_DB",
		"OM_CORE_IMAGE", "OM_CACHE_TICKET_TTL_MS",
		"FRONTEND_PORT", "AUTH_MODE", "USER_SERVICE_ADDR", "USER_SERVICE_TLS", "USER_SERVICE_TIMEOUT_MS",
		"MOCK_AUTH_DEFAULT_MMR", "RATE_LIMIT_IP_PER_MIN", "RATE_LIMIT_USER_PER_MIN", "TICKET_STATE_TTL_SEC",
		"WS_MAX_MESSAGE_BYTES", "WS_IDLE_TIMEOUT_SEC", "WS_ALLOWED_ORIGINS", "TRUST_PROXY_HEADERS",
		"ADMIN_WEB_BIND", "ADMIN_WEB_PORT", "ADMIN_INIT_USER", "ADMIN_INIT_PASSWORD", "ADMIN_SESSION_TTL_MIN",
		"ADMIN_COOKIE_SECURE", "ADMIN_LOGIN_MAX_FAILURES", "ADMIN_LOGIN_WINDOW_SEC",
		"GAME_SERVER_SECRET", "HEALTHCHECK_TIMEOUT_MS", "ALLOCATE_TIMEOUT_MS", "SERVER_COOLDOWN_SEC",
		"SERVER_OFFLINE_FAILURE_THRESHOLD", "JOIN_TOKEN_TTL_SEC", "NO_SERVER_REQUEUE_GRACE_SEC",
		"REGISTRATION_ALLOWED_CONTROL_CIDRS", "REGISTRATION_RATE_LIMIT_IP_PER_MIN", "DIRECTOR_INTERVAL_MS",
		"MOCK_GS_SERVER_ID", "MOCK_GS_GAME_ID", "MOCK_GS_REGION", "MOCK_GS_CLIENT_HOST", "MOCK_GS_CLIENT_PORT",
		"MOCK_GS_CONTROL_PORT", "MOCK_GS_CONTROL_URL", "MOCK_GS_MAX_ROOMS", "MOCK_GS_REGISTRATION_KEY",
		"MOCK_GS_REGISTER_RETRY_MAX",
	} {
		if !strings.Contains(envExample, "\n"+key+"=") {
			t.Errorf(".env.example missing %s", key)
		}
	}
	license := readFile(t, "LICENSE")
	if !strings.Contains(license, "Apache License") || !strings.Contains(license, "Version 2.0") {
		t.Errorf("LICENSE is not Apache-2.0")
	}
}

func (s *suite) e2e39(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "ls-files")
	cmd.Dir = cfg.root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	files := strings.Fields(string(out))
	for _, f := range files {
		base := filepath.Base(f)
		if base == ".env" || (strings.HasPrefix(base, ".env.") && base != ".env.example") {
			t.Errorf("secret env file tracked: %s", f)
		}
		if strings.HasSuffix(base, ".pem") || strings.HasSuffix(base, ".dump") {
			t.Errorf("sensitive file tracked: %s", f)
		}
	}
	check := exec.CommandContext(ctx, "git", "check-ignore", ".env")
	check.Dir = cfg.root
	if err := check.Run(); err != nil {
		t.Errorf(".env is not ignored by .gitignore")
	}

	routes := readFile(t, "internal/adminapi/router.go") + readFile(t, "internal/mockgs/server.go")
	for _, bad := range []string{"heartbeat", "/renew", "/lease"} {
		if strings.Contains(strings.ToLower(routes), bad) {
			t.Errorf("route definitions mention %q", bad)
		}
	}
	mock := readFile(t, "internal/mockgs/server.go")
	if strings.Count(mock, "/api/internal/servers/") != strings.Count(mock, "/api/internal/servers/register")+strings.Count(mock, "/api/internal/servers/deregister") {
		t.Errorf("mock-game-server calls an internal endpoint other than register and deregister")
	}
}
