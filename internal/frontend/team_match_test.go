package frontend

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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
	"github.com/coder/websocket/wsjson"
	"github.com/googleforgames/open-match2/v2/pkg/pb"
	"google.golang.org/protobuf/proto"
)

func TestTeamMatchAdmissionAndCancellation(t *testing.T) {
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
	server := httptest.NewServer(http.HandlerFunc(frontend.handleWS))
	t.Cleanup(server.Close)
	dial := func() *websocket.Conn {
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := ws.CloseNow(); err != nil {
				t.Log(err)
			}
		})
		return ws
	}
	send := func(ws *websocket.Conn, m map[string]any) {
		t.Helper()
		m["game_id"] = "game"
		if err := wsjson.Write(ctx, ws, m); err != nil {
			t.Fatal(err)
		}
	}
	receive := func(ws *websocket.Conn, kind string) map[string]any {
		t.Helper()
		for {
			var msg map[string]any
			if err := wsjson.Read(ctx, ws, &msg); err != nil {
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
	host, guest := dial(), dial()
	send(host, map[string]any{"type": "create_team_match", "mode": "party", "user_data": map[string]any{"mmr": 1200}})
	invite := receive(host, "team_match_invite")
	send(host, map[string]any{"type": "find_team_match"})
	if e := receive(host, "error")["code"]; e != "TEAM_MATCH_CONDITIONS_NOT_MET" {
		t.Fatal(e)
	}
	send(guest, map[string]any{"type": "join_team_match", "invite_code": invite["invite_code"], "user_data": map[string]any{"mmr": 1600}})
	receive(guest, "team_match_updated")
	send(guest, map[string]any{"type": "find_team_match"})
	if e := receive(guest, "error")["code"]; e != "TEAM_MATCH_LEADER_REQUIRED" {
		t.Fatal(e)
	}
	send(host, map[string]any{"type": "find_team_match"})
	a, b := receive(host, "queued"), receive(guest, "queued")
	first, err := state.Get(ctx, a["ticket_id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	second, err := state.Get(ctx, b["ticket_id"].(string))
	if err != nil {
		t.Fatal(err)
	}
	if first.TeamEntry == "" || first.TeamEntry != second.TeamEntry || first.TeamSize != 2 || first.Mode != "five" || first.QueueSequence != second.QueueSequence || first.MMR != 1200 || second.MMR != 1600 {
		t.Fatalf("unexpected Team Match admission: %+v / %+v", first, second)
	}
	soloA, soloB := dial(), dial()
	for _, solo := range []*websocket.Conn{soloA, soloB} {
		send(solo, map[string]any{"type": "find_solo_match", "mode": "five", "user_data": map[string]any{"mmr": 1400}})
		receive(solo, "queued")
	}
	allocator := teamMatchTestAllocator{make(chan director.AllocateRequest, 1)}
	worker := director.New(db, state, cache, om, allocator, director.Options{Interval: 20 * time.Millisecond}, nil)
	loopCtx, stopWorker := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() { defer close(stopped); worker.Run(loopCtx) }()
	t.Cleanup(func() { stopWorker(); <-stopped })
	hostMatch, guestMatch := receive(host, "match_found"), receive(guest, "match_found")
	receive(soloA, "match_found")
	receive(soloB, "match_found")
	stopWorker()
	<-stopped
	if hostMatch["match_id"] != guestMatch["match_id"] || hostMatch["join_token"] == guestMatch["join_token"] {
		t.Fatal("expected one match with distinct individual join tokens")
	}
	select {
	case allocated := <-allocator.requests:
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
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}

	send(host, map[string]any{"type": "find_team_match"})
	if e := receive(host, "error")["code"]; e != "TEAM_MATCH_CONDITIONS_NOT_MET" {
		t.Fatal(e)
	}
	send(host, map[string]any{"type": "team_match_ready"})
	receive(host, "team_match_updated")
	send(guest, map[string]any{"type": "team_match_ready"})
	for {
		update := receive(guest, "team_match_updated")
		members := update["members"].([]any)
		if members[0].(map[string]any)["ready"] == true && members[1].(map[string]any)["ready"] == true {
			break
		}
	}
	send(host, map[string]any{"type": "find_team_match"})
	receive(host, "queued")
	receive(guest, "queued")
	send(guest, map[string]any{"type": "cancel_team_match"})
	receive(host, "canceled")
	receive(guest, "canceled")

	send(host, map[string]any{"type": "find_team_match"})
	receive(host, "queued")
	receive(guest, "queued")
	send(host, map[string]any{"type": "leave_team_match"})
	receive(host, "canceled")
	receive(guest, "canceled")
	receive(host, "team_match_left")
	updated := receive(guest, "team_match_updated")
	if updated["you_index"] != float64(0) {
		updated = receive(guest, "team_match_updated")
	}
	if updated["you_index"] != float64(0) {
		t.Fatal("leadership was not transferred")
	}
	send(guest, map[string]any{"type": "find_team_match"})
	if e := receive(guest, "error")["code"]; e != "TEAM_MATCH_CONDITIONS_NOT_MET" {
		t.Fatal(e)
	}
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

type teamMatchTestAllocator struct{ requests chan director.AllocateRequest }

func (a teamMatchTestAllocator) Allocate(ctx context.Context, request director.AllocateRequest) (*director.Allocation, error) {
	select {
	case a.requests <- request:
		return &director.Allocation{Host: "localhost", Port: 1234}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
