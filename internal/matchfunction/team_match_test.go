package matchfunction

import (
	"encoding/json"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/openmatch"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/alicebob/miniredis/v2"
	"github.com/googleforgames/open-match2/v2/pkg/pb"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

type testMatchStream struct {
	pb.MatchMakingFunctionService_RunServer
	input   *pb.ChunkedMmfRunRequest
	matches []*pb.Match
}

func (s *testMatchStream) Recv() (*pb.ChunkedMmfRunRequest, error) {
	if s.input == nil {
		return nil, io.EOF
	}
	in := s.input
	s.input = nil
	return in, nil
}
func (s *testMatchStream) Send(r *pb.StreamedMmfResponse) error {
	s.matches = append(s.matches, r.GetMatch())
	return nil
}

func TestTeamAndSoloCompeteForSameTickets(t *testing.T) {
	redis := miniredis.RunT(t)
	store := redisstore.New(redisstore.Options{Addr: redis.Addr()})
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	_, err := store.SetGameConfig(t.Context(), redisstore.GameConfig{GameID: "game", Status: "enabled",
		Modes:          json.RawMessage(`[{"mode_id":"duel","display_name":"Duel","enabled":true,"algorithm":"fifo","algorithm_config":{"players_per_team":2},"ready_check_enabled":false,"ready_check_timeout_sec":15}]`),
		TeamMatchModes: json.RawMessage(`[{"mode_id":"party","display_name":"Party","enabled":true,"solo_mode_id":"duel","algorithm":"team_mmr","algorithm_config":{}}]`),
	})
	if err != nil {
		t.Fatal(err)
	}
	cache := configcache.New(store, nil, time.Second, nil)
	if err := cache.Reload(t.Context()); err != nil {
		t.Fatal(err)
	}
	service := NewService(cache, nil)
	for _, test := range []struct {
		name           string
		teamAt, soloAt int64
		teamWins       bool
	}{{"older team", 90, 95, true}, {"older solo", 95, 90, false}} {
		t.Run(test.name, func(t *testing.T) {
			profile, err := openmatch.BuildProfile("game", "duel", "test", 100)
			if err != nil {
				t.Fatal(err)
			}
			score, err := anypb.New(wrapperspb.String(`{"mmr":1000}`))
			if err != nil {
				t.Fatal(err)
			}
			var roster []*pb.Ticket
			for i := range 6 {
				id := fmt.Sprint(i)
				attr := &pb.Ticket_FilterableData{StringArgs: map[string]string{"user_id": id, "game_id": "game", "mode": "duel", "region": "test"}, CreationTime: timestamppb.New(time.Unix(test.soloAt, 0))}
				if i < 2 {
					attr.CreationTime = timestamppb.New(time.Unix(test.teamAt, 0))
					attr.StringArgs["team_entry"] = "group"
					attr.StringArgs["team_mode"] = "party"
					attr.StringArgs["team_size"] = "2"
				}
				meta, err := anypb.New(wrapperspb.String(fmt.Sprintf("{\"queue_sequence\":%d}", i+1)))
				if err != nil {
					t.Fatal(err)
				}
				roster = append(roster, &pb.Ticket{Id: id, Attributes: attr, Extensions: map[string]*anypb.Any{userDataExtension: score, metaExtension: meta}})
			}
			profile.Pools["all"].Participants = &pb.Roster{Tickets: roster}
			stream := &testMatchStream{input: &pb.ChunkedMmfRunRequest{Profile: profile, NumChunks: 1}}
			if err := service.Run(stream); err != nil {
				t.Fatal(err)
			}
			if len(stream.matches) != 1 {
				t.Fatalf("matches: %d", len(stream.matches))
			}
			var teamSide string
			count := 0
			for side, roster := range stream.matches[0].GetRosters() {
				for _, ticket := range roster.GetTickets() {
					if ticket.GetId() == "0" || ticket.GetId() == "1" {
						if teamSide != "" && teamSide != side {
							t.Fatal("team was split")
						}
						teamSide = side
						count++
					}
				}
			}
			if (test.teamWins && count != 2) || (!test.teamWins && count != 0) {
				t.Fatalf("included %d team members", count)
			}
		})
	}
}
