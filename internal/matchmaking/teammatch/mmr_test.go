package teammatch

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking/lobby"
)

func TestTeamMatchKeepsPremadeMembersTogether(t *testing.T) {
	shape := lobby.Config{TeamCount: 2, PlayersPerTeam: 5, MaxWaitSec: 60}
	cfg, err := Parse(json.RawMessage("{}"), 5)
	if err != nil {
		t.Fatal(err)
	}
	var tickets []matchmaking.Ticket
	add := func(group, mode string, count, mmr int) {
		for range count {
			id := fmt.Sprint(len(tickets) + 1)
			tickets = append(tickets, matchmaking.Ticket{ID: id, UserID: id, TeamEntry: group, TeamMode: mode, TeamSize: count, QueuedAt: 100, QueueSequence: int64(len(tickets) + 1), Attributes: json.RawMessage(fmt.Sprintf("{\"mmr\":%d}", mmr))})
		}
	}
	add("a", "party", 3, 1000)
	add("b", "party", 2, 1000)
	add("other", "other_mode", 2, 1000)
	for range 5 {
		add("", "", 1, 1000)
	}
	got, ok := cfg.Candidate(tickets, "party", shape, matchmaking.Params{Now: 101})
	if !ok {
		t.Fatal("expected match")
	}
	groupSide := map[string]int{}
	for i, side := range got.Tickets {
		if len(side) != 5 {
			t.Fatal("side capacity mismatch")
		}
		for _, ticket := range side {
			if ticket.TeamEntry == "" {
				continue
			}
			if ticket.TeamMode != "party" {
				t.Fatal("mixed Team Match modes")
			}
			if sideIndex, ok := groupSide[ticket.TeamEntry]; ok && sideIndex != i {
				t.Fatal("premade split")
			}
			groupSide[ticket.TeamEntry] = i
		}
	}
	if len(groupSide) != 2 || groupSide["a"] == groupSide["b"] {
		t.Fatal("expected equal-MMR split to balance premade players")
	}
	if _, ok := cfg.Candidate(tickets[1:], "party", shape, matchmaking.Params{Now: 101}); ok {
		t.Fatal("incomplete team admitted")
	}
}
