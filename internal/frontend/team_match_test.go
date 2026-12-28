package frontend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/director"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchfunction"
	"github.com/KemNetServices/game_matchmaking_server/internal/openmatch"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/KemNetServices/game_matchmaking_server/internal/tickets"
	"github.com/alicebob/miniredis/v2"
	"github.com/coder/websocket"
	"github.com/googleforgames/open-match2/v2/pkg/pb"
	"google.golang.org/protobuf/proto"
)

func TestTeamMatchAcrossFrontends(t *testing.T) {
	redis := miniredis.RunT(t)
	db := redisstore.New(redisstore.Options{Addr: redis.Addr()})
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	_, err := db.SetGameConfig(ctx, redisstore.GameConfig{GameID: "game", Status: "enabled", Modes: json.RawMessage(`[{"mode_id":"five","display_name":"Five","enabled":true,"algorithm":"mmr","algorithm_config":{"players_per_team":2},"ready_check_enabled":false,"ready_check_timeout_sec":15}]`), TeamMatchModes: json.RawMessage(`[{"mode_id":"party","display_name":"Party","enabled":true,"solo_mode_id":"five","algorithm":"team_mmr","algorithm_config":{}}]`)})
	if err != nil {
		t.Fatal(err)
	}
	cache := configcache.New(db, nil, time.Second, nil)
	if err := cache.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	state := tickets.NewStore(db, time.Minute)
	om := &teamMatchTestOpenMatch{service: matchfunction.NewService(cache, nil)}
	frontend := NewServer(db, state, cache, om, nil, Options{TicketStateTTL: time.Minute, RateLimitIPPerMin: 100, RateLimitUserPerMin: 100}, nil)
	guestOM := &teamMatchFailingTicketClient{TicketClient: om}
	other := NewServer(db, state, cache, guestOM, nil, frontend.opts, nil)
	other.opts.FrontendID = NewFrontendID()
	server := httptest.NewServer(http.HandlerFunc(frontend.handleWS))
	guestServer := httptest.NewServer(http.HandlerFunc(other.handleWS))
	t.Cleanup(server.Close)
	t.Cleanup(guestServer.Close)
	dial := func(server *httptest.Server) *websocket.Conn {
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), testDialOptions())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := ws.CloseNow(); err != nil {
				t.Log(err)
			}
		})
		authenticate(t, ctx, ws, "")
		return ws
	}
	send := func(ws *websocket.Conn, m map[string]any) {
		t.Helper()
		m["game_code"] = "game"
		if err := writeTestCommand(ctx, ws, m); err != nil {
			t.Fatal(err)
		}
	}
	receive := func(ws *websocket.Conn, kind string) map[string]any {
		t.Helper()
		for {
			var msg map[string]any
			if err := readTestMessage(ctx, ws, &msg); err != nil {
				t.Fatal(err)
			}
			if msg["type"] == kind {
				return msg
			}
			if msg["type"] == "error" {
				t.Fatalf("unexpected error: %v", msg["code"])
			}
		}
	}
	// readyUp: trưởng đội bắt đầu, thành viên ready trước, trưởng đội ready sau cùng.
	used := map[any]bool{}
	readyUp := func(leader, member *websocket.Conn) {
		t.Helper()
		send(leader, map[string]any{"type": "find_team_match"})
		var id any
		for id == nil {
			if update := receive(member, "team_match_updated"); update["state"] == "ready" && !used[update["ready_id"]] {
				id = update["ready_id"]
			}
		}
		used[id] = true
		send(member, map[string]any{"type": "team_match_ready", "ready_id": id, "ready": true})
		for {
			update := receive(leader, "team_match_updated")
			if update["ready_id"] == id && update["members"].([]any)[1].(map[string]any)["ready"] == true {
				break
			}
		}
		send(leader, map[string]any{"type": "team_match_ready", "ready_id": id, "ready": true})
	}
	host, guest := dial(server), dial(guestServer)
	send(host, map[string]any{"type": "create_team_match", "mode": "party", "user_data": map[string]any{"mmr": 1200}})
	invite := receive(host, "team_match_invite")
	send(host, map[string]any{"type": "find_team_match"})
	if e := receive(host, "error")["code"]; e != "TEAM_MATCH_CONDITIONS_NOT_MET" {
		t.Fatal(e)
	}
	for _, invalid := range []string{"tkt_01ARZ3NDEKTSV4RRFFQ69G5FAV", "C001AAAA"} {
		send(guest, map[string]any{"type": "join_team_match", "invite_code": invalid})
		if code := receive(guest, "error")["code"]; code != CodeInvalidRequest {
			t.Fatalf("expected invalid invite payload, got %v", code)
		}
	}
	send(guest, map[string]any{"type": "join_team_match", "invite_code": strings.ToLower(invite["invite_code"].(string)), "user_data": map[string]any{"mmr": 1600}})
	receive(guest, "team_match_updated")
	send(guest, map[string]any{"type": "find_team_match"})
	if e := receive(guest, "error")["code"]; e != "TEAM_MATCH_LEADER_REQUIRED" {
		t.Fatal(e)
	}
	send(guest, map[string]any{"type": "rotate_team_match_code"})
	if code := receive(guest, "error")["code"]; code != "TEAM_MATCH_LEADER_REQUIRED" {
		t.Fatal(code)
	}
	send(host, map[string]any{"type": "rotate_team_match_code"})
	rotated := receive(host, "team_match_invite")["invite_code"].(string)
	send(host, map[string]any{"type": "rotate_team_match_code"})
	latest := receive(host, "team_match_invite")["invite_code"].(string)
	if latest == rotated || rotated == invite["invite_code"] {
		t.Fatal("expected different invite codes after rotating")
	}
	for {
		changed := receive(guest, "team_match_updated")
		if len(changed["members"].([]any)) == 2 {
			if _, exposed := changed["invite_code"]; exposed {
				t.Fatal("only the leader should receive the invite code")
			}
			break
		}
	}
	send(guest, map[string]any{"type": "leave_team_match"})
	receive(guest, "team_match_left")
	for _, revoked := range []any{invite["invite_code"], rotated} {
		send(guest, map[string]any{"type": "join_team_match", "invite_code": revoked})
		if code := receive(guest, "error")["code"]; code != "TEAM_MATCH_UNAVAILABLE" {
			t.Fatal(code)
		}
	}
	send(guest, map[string]any{"type": "join_team_match", "invite_code": strings.ToLower(latest), "user_data": map[string]any{"mmr": 1600}})
	receive(guest, "team_match_updated")
	readyUp(host, guest)
	a, b := receive(host, "queued"), receive(guest, "queued")
	send(host, map[string]any{"type": "rotate_team_match_code"})
	queuedInvite := receive(host, "team_match_invite")["invite_code"]
	if queuedInvite == latest {
		t.Fatal("expected code rotation during a queued search")
	}
	first, err := state.Get(ctx, a["ticket_id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	second, err := state.Get(ctx, b["ticket_id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if first.TeamEntry == "" || first.TeamEntry != second.TeamEntry || first.TeamSize != 2 || first.Mode != "five" || first.QueueSequence != second.QueueSequence || first.MMR != 1200 || second.MMR != 1600 || first.FrontendID != frontend.opts.FrontendID || second.FrontendID != other.opts.FrontendID {
		t.Fatalf("unexpected Team Match admission: %+v / %+v", first, second)
	}
	soloA, soloB := dial(server), dial(guestServer)
	for _, solo := range []*websocket.Conn{soloA, soloB} {
		send(solo, map[string]any{"type": "find_solo_match", "mode": "five", "user_data": map[string]any{"mmr": 1400}})
		receive(solo, "queued")
	}
	allocator := teamMatchTestAllocator{requests: make(chan director.AllocateRequest, 1), release: make(chan struct{})}
	worker := director.New(db, state, cache, om, allocator, director.Options{Interval: 20 * time.Millisecond}, nil)
	loopCtx, stopWorker := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() { defer close(stopped); worker.Run(loopCtx) }()
	t.Cleanup(func() { stopWorker(); <-stopped })
	var allocated director.AllocateRequest
	select {
	case allocated = <-allocator.requests:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	send(guest, map[string]any{"type": "cancel_team_match"})
	if e := receive(guest, "error")["code"]; e != "TEAM_MATCH_BUSY" {
		t.Fatal(e)
	}
	close(allocator.release)
	hostMatch, guestMatch := receive(host, "match_found"), receive(guest, "match_found")
	receive(soloA, "match_found")
	receive(soloB, "match_found")
	stopWorker()
	<-stopped
	if hostMatch["match_id"] != guestMatch["match_id"] || hostMatch["join_token"] == guestMatch["join_token"] {
		t.Fatal("expected one match with distinct individual join tokens")
	}
	var hostSide, guestSide int
	for _, player := range allocated.Players {
		if player.JoinToken == hostMatch["join_token"] {
			hostSide = player.Team
		}
		if player.JoinToken == guestMatch["join_token"] {
			guestSide = player.Team
		}
	}
	if hostSide == 0 || hostSide != guestSide {
		t.Fatal("Team Match split the roster in the server allocation")
	}

	send(host, map[string]any{"type": "find_team_match"})
	if e := receive(host, "error")["code"]; e != "TEAM_MATCH_CONDITIONS_NOT_MET" {
		t.Fatal(e)
	}
	send(host, map[string]any{"type": "team_match_return"})
	receive(host, "team_match_updated")
	send(guest, map[string]any{"type": "team_match_return"})
	for {
		members := receive(host, "team_match_updated")["members"].([]any)
		if members[0].(map[string]any)["away"] == false && members[1].(map[string]any)["away"] == false {
			break
		}
	}
	guestOM.failCreate.Store(true)
	readyUp(host, guest)
	if e := receive(host, "error")["code"]; e != CodeInternalError {
		t.Fatal(e)
	}
	// The same roster can retry after a remote frontend fails to prepare.
	readyUp(host, guest)
	receive(host, "queued")
	receive(guest, "queued")
	send(host, map[string]any{"type": "find_team_match"})
	if e := receive(host, "error")["code"]; e != "TEAM_MATCH_BUSY" {
		t.Fatal(e)
	}
	send(guest, map[string]any{"type": "cancel_team_match"})
	receive(host, "canceled")
	receive(guest, "canceled")

	readyUp(host, guest)
	hostTicket := receive(host, "queued")["ticket_id"].(string)
	guestTicket := receive(guest, "queued")["ticket_id"].(string)
	if err := host.CloseNow(); err != nil {
		t.Fatal(err)
	}
	receive(guest, "canceled")
	for _, id := range []string{hostTicket, guestTicket} {
		ticket, err := state.Get(ctx, id)
		if !errors.Is(err, tickets.ErrNotFound) && (err != nil || ticket.State != tickets.StateClosed) {
			t.Fatalf("ticket remained open after disconnect: state=%q error=%v", ticket.State, err)
		}
	}
	for {
		updated := receive(guest, "team_match_updated")
		if updated["you_index"] == float64(0) && len(updated["members"].([]any)) == 1 && updated["searching"] == false {
			if updated["invite_code"] != queuedInvite {
				t.Fatal("transferred leader did not receive the current code")
			}
			break
		}
	}

	send(guest, map[string]any{"type": "find_team_match"})
	if e := receive(guest, "error")["code"]; e != "TEAM_MATCH_CONDITIONS_NOT_MET" {
		t.Fatal(e)
	}
}

type teamMatchFailingTicketClient struct {
	TicketClient
	failCreate atomic.Bool
}

func (c *teamMatchFailingTicketClient) CreateTicket(ctx context.Context, ticket *pb.Ticket) (string, error) {
	if c.failCreate.Swap(false) {
		return "", errors.New("ticket creation failed")
	}
	return c.TicketClient.CreateTicket(ctx, ticket)
}

type teamMatchTestOpenMatch struct {
	recordingTicketClient
	service *matchfunction.Service
}

func (c *teamMatchTestOpenMatch) InvokeMatchmakingFunctions(ctx context.Context, game, mode, region string, now int64) ([]*pb.Match, error) {
	profile, err := openmatch.BuildProfile(game, mode, region, now)
	if err != nil {
		return nil, err
	}
	var roster []*pb.Ticket
	c.mu.Lock()
	for index, ticket := range c.created {
		cloned := proto.Clone(ticket).(*pb.Ticket)
		cloned.Id = fmt.Sprint(index + 1)
		roster = append(roster, cloned)
	}
	c.mu.Unlock()
	profile.Pools["all"].Participants = &pb.Roster{Tickets: roster}
	stream := &teamMatchTestStream{ctx: ctx, input: &pb.ChunkedMmfRunRequest{Profile: profile, NumChunks: 1}}
	err = c.service.Run(stream)
	return stream.matches, err
}

type teamMatchTestStream struct {
	pb.MatchMakingFunctionService_RunServer
	ctx     context.Context
	input   *pb.ChunkedMmfRunRequest
	matches []*pb.Match
}

func (s *teamMatchTestStream) Context() context.Context { return s.ctx }
func (s *teamMatchTestStream) Recv() (*pb.ChunkedMmfRunRequest, error) {
	if s.input == nil {
		return nil, io.EOF
	}
	input := s.input
	s.input = nil
	return input, nil
}
func (s *teamMatchTestStream) Send(result *pb.StreamedMmfResponse) error {
	s.matches = append(s.matches, result.GetMatch())
	return nil
}

type teamMatchTestAllocator struct {
	requests chan director.AllocateRequest
	release  chan struct{}
}

func (a teamMatchTestAllocator) Allocate(ctx context.Context, request director.AllocateRequest) (*director.Allocation, error) {
	select {
	case a.requests <- request:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case <-a.release:
		return &director.Allocation{Host: "localhost", Port: 1234}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
