package frontend

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/coder/websocket"
	"github.com/googleforgames/open-match2/v2/pkg/pb"
	"github.com/redis/go-redis/v9"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/KemNetServices/game_matchmaking_server/internal/tickets"
)

type fakeOM struct {
	mu          sync.Mutex
	created     []*pb.Ticket
	activated   []string
	deactivated []string
	createErr   error
	activateErr error
	next        int
}

func (f *fakeOM) CreateTicket(_ context.Context, ticket *pb.Ticket) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.createErr != nil {
		return "", f.createErr
	}
	f.created = append(f.created, ticket)
	f.next++
	return "om-" + strings.Repeat("x", f.next), nil
}

func (f *fakeOM) ActivateTickets(_ context.Context, ids []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.activateErr != nil {
		return f.activateErr
	}
	f.activated = append(f.activated, ids...)
	return nil
}

func (f *fakeOM) DeactivateTickets(_ context.Context, ids []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deactivated = append(f.deactivated, ids...)
	return nil
}

func (f *fakeOM) snapshot() ([]*pb.Ticket, []string, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*pb.Ticket(nil), f.created...), append([]string(nil), f.activated...), append([]string(nil), f.deactivated...)
}

type stubAuth struct {
	calls int
	info  auth.PlayerInfo
	err   error
	fn    func(token, gameID string) (auth.PlayerInfo, error)
}

func (s *stubAuth) VerifyPlayer(_ context.Context, token, gameID string) (auth.PlayerInfo, error) {
	s.calls++
	if s.fn != nil {
		return s.fn(token, gameID)
	}
	return s.info, s.err
}

type env struct {
	t      *testing.T
	mr     *miniredis.Miniredis
	rdb    *redisstore.Store
	om     *fakeOM
	auth   auth.UserAuthClient
	server *httptest.Server
	svc    *Server
}

const modesJSON = `[{"mode_id":"duel","display_name":"Duel","enabled":true,"team_count":2,"players_per_team":1,"initial_mmr_range":100,"expand_step":50,"expand_interval_sec":10,"max_mmr_range":600,"max_wait_sec":60,"allow_bot_fill":false,"ready_check_enabled":false,"ready_check_timeout_sec":15},{"mode_id":"off","display_name":"Off","enabled":false,"team_count":2,"players_per_team":1,"initial_mmr_range":100,"expand_step":50,"expand_interval_sec":10,"max_mmr_range":600,"max_wait_sec":60,"allow_bot_fill":false,"ready_check_enabled":false,"ready_check_timeout_sec":15}]`

func newEnv(t *testing.T, authClient auth.UserAuthClient, mutate func(*Options)) *env {
	t.Helper()
	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	rdb := redisstore.NewWithClient(client)
	ctx := context.Background()
	if _, err := rdb.SetGameConfig(ctx, redisstore.GameConfig{GameID: "game_demo_1v1", Name: "Demo", Status: "enabled", Modes: json.RawMessage(modesJSON)}); err != nil {
		t.Fatal(err)
	}
	if _, err := rdb.SetGameConfig(ctx, redisstore.GameConfig{GameID: "game_disabled", Name: "Off", Status: "disabled", Modes: json.RawMessage(modesJSON)}); err != nil {
		t.Fatal(err)
	}
	cache := configcache.New(rdb, nil, time.Minute, nil)
	if err := cache.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	om := &fakeOM{}
	opts := Options{
		FrontendID:          "frontend-test",
		DefaultRegion:       "ap-southeast",
		RateLimitIPPerMin:   100,
		RateLimitUserPerMin: 100,
		TicketStateTTL:      900 * time.Second,
		WSMaxMessageBytes:   4096,
		WSIdleTimeout:       30 * time.Second,
		WSAllowedOrigins:    "*",
		PingInterval:        20 * time.Second,
	}
	if mutate != nil {
		mutate(&opts)
	}
	svc := NewServer(rdb, tickets.NewStore(rdb, opts.TicketStateTTL), cache, om, authClient, opts, nil)
	mux := http.NewServeMux()
	svc.Register(mux)
	ts := httptest.NewServer(mux)
	t.Cleanup(func() {
		ts.Close()
		_ = client.Close()
	})
	return &env{t: t, mr: mr, rdb: rdb, om: om, auth: authClient, server: ts, svc: svc}
}

func (e *env) dial() *websocket.Conn {
	e.t.Helper()
	url := "ws" + strings.TrimPrefix(e.server.URL, "http") + "/ws/matchmaking"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, url, nil)
	if err != nil {
		e.t.Fatalf("dial: %v", err)
	}
	e.t.Cleanup(func() { _ = c.CloseNow() })
	return c
}

func send(t *testing.T, c *websocket.Conn, msg string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageText, []byte(msg)); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func recv(t *testing.T, c *websocket.Conn) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
	return out
}

func findMatch(token, game, mode string) string {
	b, _ := json.Marshal(map[string]any{
		"type": "find_match", "token": token, "game_id": game, "mode": mode,
		"user_id": "spoofed", "mmr": 99999,
	})
	return string(b)
}

func expectError(t *testing.T, msg map[string]any, code string) {
	t.Helper()
	if msg["type"] != "error" || msg["code"] != code {
		t.Fatalf("got %v, want error %s", msg, code)
	}
	if _, ok := msg["ticket_id"]; !ok {
		t.Fatalf("error must include ticket_id field: %v", msg)
	}
}

func TestFindMatchQueuesTicket(t *testing.T) {
	e := newEnv(t, auth.NewMockUserAuthClient(1000), nil)
	c := e.dial()
	send(t, c, `{"type":"find_match","token":"mock:u_101:1200","game_id":"game_demo_1v1","mode":"duel","user_id":"spoofed","mmr":1}`)
	msg := recv(t, c)
	if msg["type"] != "queued" {
		t.Fatalf("got %v", msg)
	}
	ticketID, _ := msg["ticket_id"].(string)
	if !strings.HasPrefix(ticketID, "tkt_") || len(ticketID) != 4+26 {
		t.Fatalf("ticket_id = %q", ticketID)
	}
	if msg["region"] != "ap-southeast" || msg["max_wait_sec"] != float64(60) || msg["game_id"] != "game_demo_1v1" || msg["mode"] != "duel" {
		t.Fatalf("queued payload = %v", msg)
	}

	created, activated, _ := e.om.snapshot()
	if len(created) != 1 || len(activated) != 1 {
		t.Fatalf("created=%d activated=%v", len(created), activated)
	}
	tk := created[0]
	args := tk.GetAttributes().GetStringArgs()
	if args["user_id"] != "u_101" {
		t.Fatalf("user_id from client must be ignored, got %q", args["user_id"])
	}
	if tk.GetAttributes().GetDoubleArgs()["mmr"] != 1200 {
		t.Fatalf("mmr = %v", tk.GetAttributes().GetDoubleArgs()["mmr"])
	}
	tags := strings.Join(tk.GetAttributes().GetTags(), ",")
	for _, want := range []string{"game:game_demo_1v1", "mode:duel", "region:ap-southeast"} {
		if !strings.Contains(tags, want) {
			t.Fatalf("tags %q missing %s", tags, want)
		}
	}
	if _, ok := tk.GetExtensions()["mm.meta"]; !ok {
		t.Fatal("missing mm.meta extension")
	}
	if tk.GetExpirationTime() == nil {
		t.Fatal("missing expiration_time")
	}

	st, err := tickets.NewStore(e.rdb, 900*time.Second).Get(context.Background(), ticketID)
	if err != nil {
		t.Fatal(err)
	}
	if st.UserID != "u_101" || st.State != tickets.StateQueued || st.FrontendID != "frontend-test" || st.OMTicketID != activated[0] {
		t.Fatalf("ticket state = %+v", st)
	}
	lock, err := e.rdb.GetUserTicket(context.Background(), "game_demo_1v1", "u_101")
	if err != nil || lock != ticketID {
		t.Fatalf("user lock = %q, err = %v", lock, err)
	}
	if !e.mr.Exists(redisstore.KeyTicketOM(activated[0])) {
		t.Fatal("missing om ticket mapping")
	}
	waiting, err := e.rdb.ListWaitingTickets(context.Background())
	if err != nil || len(waiting) != 1 || waiting[0].TicketID != ticketID {
		t.Fatalf("waiting = %v, err = %v", waiting, err)
	}
	queues, err := e.rdb.ListActiveQueues(context.Background())
	if err != nil || len(queues) != 1 || queues[0] != "game_demo_1v1|duel|ap-southeast" {
		t.Fatalf("active queues = %v, err = %v", queues, err)
	}
}

func TestFindMatchInvalidPayload(t *testing.T) {
	stub := &stubAuth{info: auth.PlayerInfo{Valid: true, UserID: "u"}}
	e := newEnv(t, stub, nil)
	c := e.dial()
	cases := []string{
		`not json`,
		`{"type":"find_match"}`,
		`{"type":"find_match","token":"","game_id":"game_demo_1v1","mode":"duel"}`,
		`{"type":"find_match","token":"x","game_id":"game_demo_1v1"}`,
		`{"type":"find_match","token":1,"game_id":"game_demo_1v1","mode":"duel"}`,
		`[]`,
	}
	for _, msg := range cases {
		send(t, c, msg)
		expectError(t, recv(t, c), "INVALID_PAYLOAD")
	}
	send(t, c, `{"type":"dance"}`)
	expectError(t, recv(t, c), "INVALID_PAYLOAD")
	if stub.calls != 0 {
		t.Fatalf("auth called %d times for invalid payload", stub.calls)
	}

	send(t, c, `{"type":"ping"}`)
	pong := recv(t, c)
	if pong["type"] != "pong" {
		t.Fatalf("connection should stay open, got %v", pong)
	}
}

func TestFindMatchErrorOrder(t *testing.T) {
	t.Run("ip rate limit before connection ticket and auth", func(t *testing.T) {
		stub := &stubAuth{info: auth.PlayerInfo{Valid: false}}
		e := newEnv(t, stub, func(o *Options) { o.RateLimitIPPerMin = 1 })
		c := e.dial()
		send(t, c, findMatch("mock:u", "game_demo_1v1", "duel"))
		expectError(t, recv(t, c), "INVALID_TOKEN")
		send(t, c, findMatch("mock:u", "game_demo_1v1", "duel"))
		expectError(t, recv(t, c), "RATE_LIMITED")
		if stub.calls != 1 {
			t.Fatalf("auth calls = %d", stub.calls)
		}
	})

	t.Run("connection ticket before auth", func(t *testing.T) {
		e := newEnv(t, auth.NewMockUserAuthClient(1000), nil)
		c := e.dial()
		send(t, c, findMatch("mock:u_1:1000", "game_demo_1v1", "duel"))
		if msg := recv(t, c); msg["type"] != "queued" {
			t.Fatalf("got %v", msg)
		}
		send(t, c, findMatch("mock:invalid", "missing", "duel"))
		expectError(t, recv(t, c), "ALREADY_IN_QUEUE")
	})

	t.Run("auth before user rate limit and game", func(t *testing.T) {
		e := newEnv(t, auth.NewMockUserAuthClient(1000), func(o *Options) { o.RateLimitUserPerMin = 0 })
		c := e.dial()
		send(t, c, findMatch("mock:invalid", "missing_game", "duel"))
		expectError(t, recv(t, c), "INVALID_TOKEN")
		send(t, c, findMatch("mock:banned:u_2", "missing_game", "duel"))
		expectError(t, recv(t, c), "USER_BANNED")
		send(t, c, findMatch("mock:u_3", "missing_game", "duel"))
		expectError(t, recv(t, c), "RATE_LIMITED")
	})

	t.Run("auth errors", func(t *testing.T) {
		stub := &stubAuth{fn: func(token, _ string) (auth.PlayerInfo, error) {
			switch token {
			case "unauth":
				return auth.PlayerInfo{}, auth.ErrInvalidToken
			case "down":
				return auth.PlayerInfo{}, auth.ErrAuthUnavailable
			case "empty":
				return auth.PlayerInfo{Valid: true}, nil
			}
			return auth.PlayerInfo{}, errors.New("other")
		}}
		e := newEnv(t, stub, nil)
		c := e.dial()
		send(t, c, findMatch("unauth", "game_demo_1v1", "duel"))
		expectError(t, recv(t, c), "INVALID_TOKEN")
		send(t, c, findMatch("down", "game_demo_1v1", "duel"))
		expectError(t, recv(t, c), "INTERNAL_ERROR")
		send(t, c, findMatch("empty", "game_demo_1v1", "duel"))
		expectError(t, recv(t, c), "INTERNAL_ERROR")
	})

	t.Run("game then mode and region", func(t *testing.T) {
		e := newEnv(t, auth.NewMockUserAuthClient(1000), nil)
		c := e.dial()
		send(t, c, findMatch("mock:u_1", "missing_game", "nope"))
		expectError(t, recv(t, c), "GAME_NOT_FOUND")
		send(t, c, findMatch("mock:u_1", "game_disabled", "nope"))
		expectError(t, recv(t, c), "GAME_DISABLED")
		send(t, c, findMatch("mock:u_1", "game_demo_1v1", "missing"))
		expectError(t, recv(t, c), "INVALID_MODE")
		send(t, c, findMatch("mock:u_1", "game_demo_1v1", "off"))
		expectError(t, recv(t, c), "INVALID_MODE")
		send(t, c, `{"type":"find_match","token":"mock:u_1","game_id":"game_demo_1v1","mode":"duel","region":"BAD REGION"}`)
		expectError(t, recv(t, c), "INVALID_PAYLOAD")
	})

	t.Run("user lock held elsewhere", func(t *testing.T) {
		e := newEnv(t, auth.NewMockUserAuthClient(1000), nil)
		ok, err := e.rdb.AcquireUserTicket(context.Background(), "game_demo_1v1", "u_1", "tkt_other", time.Minute)
		if err != nil || !ok {
			t.Fatal(err)
		}
		c := e.dial()
		send(t, c, findMatch("mock:u_1", "game_demo_1v1", "duel"))
		expectError(t, recv(t, c), "ALREADY_IN_QUEUE")
		created, _, _ := e.om.snapshot()
		if len(created) != 0 {
			t.Fatal("ticket must not be created when user lock exists")
		}
	})
}

func TestCancelMatch(t *testing.T) {
	e := newEnv(t, auth.NewMockUserAuthClient(1000), nil)
	c := e.dial()
	send(t, c, `{"type":"cancel_match"}`)
	expectError(t, recv(t, c), "TICKET_NOT_FOUND")

	send(t, c, findMatch("mock:u_1", "game_demo_1v1", "duel"))
	queued := recv(t, c)
	ticketID := queued["ticket_id"].(string)

	send(t, c, `{"type":"cancel_match","ticket_id":"tkt_other"}`)
	msg := recv(t, c)
	expectError(t, msg, "TICKET_NOT_FOUND")

	send(t, c, `{"type":"cancel_match","ticket_id":"`+ticketID+`"}`)
	msg = recv(t, c)
	if msg["type"] != "canceled" || msg["ticket_id"] != ticketID || msg["reason"] != "client_cancel" {
		t.Fatalf("cancel response = %v", msg)
	}
	_, activated, deactivated := e.om.snapshot()
	if len(deactivated) != 1 || deactivated[0] != activated[0] {
		t.Fatalf("deactivated = %v, activated = %v", deactivated, activated)
	}
	if _, err := e.rdb.GetUserTicket(context.Background(), "game_demo_1v1", "u_1"); !errors.Is(err, redisstore.ErrNotFound) {
		t.Fatalf("user lock still present: %v", err)
	}
	if e.mr.Exists(redisstore.KeyTicket(ticketID)) {
		t.Fatal("ticket state still present")
	}
	waiting, _ := e.rdb.ListWaitingTickets(context.Background())
	if len(waiting) != 0 {
		t.Fatalf("waiting = %v", waiting)
	}

	send(t, c, findMatch("mock:u_1", "game_demo_1v1", "duel"))
	if msg := recv(t, c); msg["type"] != "queued" {
		t.Fatalf("requeue after cancel = %v", msg)
	}
}

func TestDisconnectReleasesQueuedTicket(t *testing.T) {
	e := newEnv(t, auth.NewMockUserAuthClient(1000), nil)
	c := e.dial()
	send(t, c, findMatch("mock:u_7", "game_demo_1v1", "duel"))
	queued := recv(t, c)
	ticketID := queued["ticket_id"].(string)
	if err := c.Close(websocket.StatusNormalClosure, ""); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		_, err := e.rdb.GetUserTicket(context.Background(), "game_demo_1v1", "u_7")
		if errors.Is(err, redisstore.ErrNotFound) && !e.mr.Exists(redisstore.KeyTicket(ticketID)) {
			_, _, deactivated := e.om.snapshot()
			if len(deactivated) == 1 {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("disconnect did not release ticket")
}

func TestMatchResultDelivered(t *testing.T) {
	e := newEnv(t, auth.NewMockUserAuthClient(1000), nil)
	c := e.dial()
	send(t, c, findMatch("mock:u_5", "game_demo_1v1", "duel"))
	queued := recv(t, c)
	ticketID := queued["ticket_id"].(string)

	payload := `{"type":"match_found","ticket_id":"` + ticketID + `","match_id":"m_1","game_id":"game_demo_1v1","mode":"duel","region":"ap-southeast","server_id":"mock-gs-01","server_host":"127.0.0.1","server_port":7777,"team":1,"join_token":"abc","expires_at":1,"players":[{"user_id":"u_5","team":1,"is_bot":false}]}`
	deadline := time.Now().Add(3 * time.Second)
	for {
		if err := e.rdb.PublishMatchResult(context.Background(), ticketID, []byte(payload)); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		_, data, err := c.Read(ctx)
		cancel()
		if err == nil {
			var msg map[string]any
			if err := json.Unmarshal(data, &msg); err != nil {
				t.Fatal(err)
			}
			if msg["type"] != "match_found" || msg["join_token"] != "abc" || msg["ticket_id"] != ticketID {
				t.Fatalf("result = %s", data)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("match result not delivered: %v", err)
		}
	}

	send(t, c, `{"type":"cancel_match"}`)
	expectError(t, recv(t, c), "TICKET_NOT_FOUND")

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := e.rdb.GetUserTicket(context.Background(), "game_demo_1v1", "u_5"); errors.Is(err, redisstore.ErrNotFound) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("user lock not released after match_found")
}

func TestQueueErrorFromPubSub(t *testing.T) {
	e := newEnv(t, auth.NewMockUserAuthClient(1000), nil)
	c := e.dial()
	send(t, c, findMatch("mock:u_6", "game_demo_1v1", "duel"))
	queued := recv(t, c)
	ticketID := queued["ticket_id"].(string)
	payload := `{"type":"error","ticket_id":"` + ticketID + `","code":"QUEUE_TIMEOUT","message":"no match found within max_wait_sec"}`
	deadline := time.Now().Add(3 * time.Second)
	for {
		if err := e.rdb.PublishMatchResult(context.Background(), ticketID, []byte(payload)); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		_, data, err := c.Read(ctx)
		cancel()
		if err == nil {
			var msg map[string]any
			_ = json.Unmarshal(data, &msg)
			if msg["code"] != "QUEUE_TIMEOUT" || msg["ticket_id"] != ticketID {
				t.Fatalf("error payload = %s", data)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("timeout error not delivered")
		}
	}
}

func TestHealthEndpoints(t *testing.T) {
	e := newEnv(t, auth.NewMockUserAuthClient(1000), nil)
	for _, path := range []string{"/healthz", "/readyz"} {
		resp, err := http.Get(e.server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s status = %d", path, resp.StatusCode)
		}
	}
}

func TestIdleTimeoutClosesConnection(t *testing.T) {
	e := newEnv(t, auth.NewMockUserAuthClient(1000), func(o *Options) { o.WSIdleTimeout = 300 * time.Millisecond })
	c := e.dial()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := c.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusPolicyViolation {
		t.Fatalf("close status = %v, err = %v", websocket.CloseStatus(err), err)
	}
}

func TestOversizedMessageClosesConnection(t *testing.T) {
	e := newEnv(t, auth.NewMockUserAuthClient(1000), func(o *Options) { o.WSMaxMessageBytes = 64 })
	c := e.dial()
	send(t, c, `{"type":"ping","pad":"`+strings.Repeat("a", 200)+`"}`)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _, err := c.Read(ctx)
	if websocket.CloseStatus(err) != websocket.StatusMessageTooBig {
		t.Fatalf("close status = %v, err = %v", websocket.CloseStatus(err), err)
	}
}

func TestOriginRejected(t *testing.T) {
	e := newEnv(t, auth.NewMockUserAuthClient(1000), func(o *Options) { o.WSAllowedOrigins = "https://allowed.example" })
	url := "ws" + strings.TrimPrefix(e.server.URL, "http") + "/ws/matchmaking"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{HTTPHeader: http.Header{"Origin": []string{"https://evil.example"}}})
	if err == nil {
		t.Fatal("expected origin rejection")
	}
	if resp != nil && resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}
