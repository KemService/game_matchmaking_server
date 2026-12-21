//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

type envConfig struct {
	adminURL   string
	wsURL      string
	frontend   string
	joinURL    string
	adminUser  string
	adminPass  string
	root       string
	composeEnv []string
}

var cfg envConfig

func getenv(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func TestMain(m *testing.M) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		fmt.Fprintln(os.Stderr, "resolve repo root:", err)
		os.Exit(1)
	}
	frontendPort := getenv("E2E_FRONTEND_PORT", "8080")
	adminPort := getenv("E2E_ADMIN_WEB_PORT", "8081")
	clientPort := getenv("E2E_MOCK_CLIENT_PORT", "7777")
	cfg = envConfig{
		adminURL:  "http://127.0.0.1:" + adminPort,
		wsURL:     "ws://127.0.0.1:" + frontendPort + "/ws/matchmaking",
		frontend:  "http://127.0.0.1:" + frontendPort,
		joinURL:   "http://127.0.0.1:" + clientPort + "/join",
		adminUser: getenv("ADMIN_INIT_USER", "admin"),
		adminPass: os.Getenv("ADMIN_INIT_PASSWORD"),
		root:      root,
	}
	if f := os.Getenv("E2E_COMPOSE_ENV_FILE"); f != "" {
		cfg.composeEnv = []string{"--env-file", f}
	}
	if cfg.adminPass == "" {
		fmt.Fprintln(os.Stderr, "ADMIN_INIT_PASSWORD is required for E2E")
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func compose(t *testing.T, args ...string) string {
	t.Helper()
	out, err := composeRaw(args...)
	if err != nil {
		t.Fatalf("docker compose %s failed: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func composeRaw(args ...string) (string, error) {
	full := append([]string{"compose"}, cfg.composeEnv...)
	if p := os.Getenv("E2E_COMPOSE_PROJECT"); p != "" {
		full = append(full, "-p", p)
	}
	full = append(full, args...)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", full...)
	cmd.Dir = cfg.root
	cmd.Env = os.Environ()
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	return buf.String(), err
}

func docker(t *testing.T, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s failed: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func containerID(t *testing.T, service string) string {
	t.Helper()
	out := compose(t, "--profile", "dev", "ps", "-a", "-q", service)
	id := strings.TrimSpace(out)
	if id == "" {
		t.Fatalf("container for service %s not found", service)
	}
	return strings.Fields(id)[0]
}

func psql(t *testing.T, query string) string {
	t.Helper()
	out := compose(t, "exec", "-T", "postgres", "sh", "-c",
		`psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -tA -c "$1"`, "sh", query)
	return strings.TrimSpace(out)
}

func redisCmd(t *testing.T, args ...string) string {
	t.Helper()
	full := []string{"exec", "-T", "redis", "sh", "-c",
		`REDISCLI_AUTH="$REDIS_PASSWORD" redis-cli --no-auth-warning "$@"`, "sh"}
	full = append(full, args...)
	return strings.TrimSpace(compose(t, full...))
}

type httpResult struct {
	status  int
	body    []byte
	header  http.Header
	cookies []*http.Cookie
}

func (r httpResult) json(t *testing.T) map[string]any {
	t.Helper()
	var m map[string]any
	if len(bytes.TrimSpace(r.body)) == 0 {
		return m
	}
	if err := json.Unmarshal(r.body, &m); err != nil {
		t.Fatalf("decode JSON response (status %d): %v; body=%s", r.status, err, truncate(r.body))
	}
	return m
}

func (r httpResult) errorCode() string {
	var m struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(r.body, &m); err != nil {
		return ""
	}
	return m.Error.Code
}

func truncate(b []byte) string {
	s := string(b)
	if len(s) > 600 {
		return s[:600] + "..."
	}
	return s
}

type adminClient struct {
	http    *http.Client
	base    string
	csrf    bool
	cookies []*http.Cookie
}

func newAdminClient() *adminClient {
	jar, _ := cookiejar.New(nil)
	return &adminClient{
		http: &http.Client{Jar: jar, Timeout: 20 * time.Second},
		base: cfg.adminURL,
		csrf: true,
	}
}

func (c *adminClient) do(t *testing.T, method, path string, body any, headers map[string]string) httpResult {
	t.Helper()
	var reader io.Reader
	if body != nil {
		switch b := body.(type) {
		case string:
			reader = strings.NewReader(b)
		default:
			data, err := json.Marshal(b)
			if err != nil {
				t.Fatalf("encode request: %v", err)
			}
			reader = bytes.NewReader(data)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		t.Fatalf("create request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.csrf && method != http.MethodGet {
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, ck := range c.cookies {
		req.AddCookie(ck)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return httpResult{status: resp.StatusCode, body: data, header: resp.Header, cookies: resp.Cookies()}
}

func (c *adminClient) login(t *testing.T, user, pass string) httpResult {
	t.Helper()
	return c.do(t, http.MethodPost, "/api/admin/auth/login", map[string]string{"username": user, "password": pass}, nil)
}

func expectStatus(t *testing.T, r httpResult, status int, code string) {
	t.Helper()
	if r.status != status {
		t.Fatalf("status = %d, want %d; body=%s", r.status, status, truncate(r.body))
	}
	if code != "" && r.errorCode() != code {
		t.Fatalf("error code = %q, want %q; body=%s", r.errorCode(), code, truncate(r.body))
	}
}

func getURL(t *testing.T, url string) httpResult {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return httpResult{status: resp.StatusCode, body: data, header: resp.Header}
}

func postJSON(t *testing.T, url string, body any, headers map[string]string) httpResult {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return httpResult{status: resp.StatusCode, body: out, header: resp.Header}
}

type wsClient struct {
	conn *websocket.Conn
	msgs chan map[string]any
	done chan struct{}
	once sync.Once
}

func dialWS(t *testing.T) *wsClient {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, cfg.wsURL, nil)
	if err != nil {
		t.Fatalf("websocket dial: %v", err)
	}
	c := &wsClient{conn: conn, msgs: make(chan map[string]any, 64), done: make(chan struct{})}
	go func() {
		defer close(c.msgs)
		for {
			_, data, err := conn.Read(context.Background())
			if err != nil {
				return
			}
			var m map[string]any
			if err := json.Unmarshal(data, &m); err != nil {
				continue
			}
			c.msgs <- m
		}
	}()
	if suiteT != nil {
		suiteT.Cleanup(c.close)
	} else {
		t.Cleanup(c.close)
	}
	return c
}

// suiteT is the parent test. WebSocket connections opened in one subtest stay
// open for later subtests, and are closed when the whole suite finishes.
var suiteT *testing.T

func (c *wsClient) close() {
	c.once.Do(func() {
		_ = c.conn.Close(websocket.StatusNormalClosure, "")
		close(c.done)
	})
}

func (c *wsClient) send(t *testing.T, msg any) {
	t.Helper()
	data, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.conn.Write(ctx, websocket.MessageText, data); err != nil {
		t.Fatalf("websocket write: %v", err)
	}
}

func (c *wsClient) findMatch(t *testing.T, token, gameID, mode, region string) {
	t.Helper()
	msg := map[string]any{"type": "find_match", "token": token, "mode": mode}
	if gameID != "" {
		msg["game_id"] = gameID
	}
	if region != "" {
		msg["region"] = region
	}
	c.send(t, msg)
}

// next waits for the next server message, skipping pong.
func (c *wsClient) next(t *testing.T, timeout time.Duration) map[string]any {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case m, ok := <-c.msgs:
			if !ok {
				t.Fatalf("websocket closed while waiting for a message")
			}
			if m["type"] == "pong" {
				continue
			}
			return m
		case <-deadline:
			t.Fatalf("timed out after %s waiting for websocket message", timeout)
			return nil
		}
	}
}

func (c *wsClient) expectType(t *testing.T, typ string, timeout time.Duration) map[string]any {
	t.Helper()
	m := c.next(t, timeout)
	if m["type"] != typ {
		t.Fatalf("message type = %v, want %s; message=%v", m["type"], typ, redact(m))
	}
	return m
}

func (c *wsClient) expectError(t *testing.T, code string, timeout time.Duration) map[string]any {
	t.Helper()
	m := c.expectType(t, "error", timeout)
	if m["code"] != code {
		t.Fatalf("error code = %v, want %s; message=%v", m["code"], code, redact(m))
	}
	return m
}

// expectNone fails if a message of one of the given types arrives within timeout.
func (c *wsClient) expectNone(t *testing.T, timeout time.Duration, types ...string) {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case m, ok := <-c.msgs:
			if !ok {
				return
			}
			for _, typ := range types {
				if m["type"] == typ {
					t.Fatalf("unexpected %s message: %v", typ, redact(m))
				}
			}
		case <-deadline:
			return
		}
	}
}

func redact(m map[string]any) map[string]any {
	cp := make(map[string]any, len(m))
	for k, v := range m {
		if k == "join_token" {
			cp[k] = "<redacted>"
			continue
		}
		cp[k] = v
	}
	return cp
}

func str(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("timed out after %s waiting for %s", timeout, what)
}

func duelMode(id string, teamPlayers int, maxWait int) map[string]any {
	return map[string]any{
		"mode_id":                 id,
		"display_name":            id,
		"enabled":                 true,
		"team_count":              2,
		"players_per_team":        teamPlayers,
		"initial_mmr_range":       100,
		"expand_step":             50,
		"expand_interval_sec":     10,
		"max_mmr_range":           600,
		"max_wait_sec":            maxWait,
		"allow_bot_fill":          false,
		"ready_check_enabled":     false,
		"ready_check_timeout_sec": 15,
	}
}
