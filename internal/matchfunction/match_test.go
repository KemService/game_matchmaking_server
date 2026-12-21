package matchfunction

import (
	"testing"

	"github.com/KemNetServices/game_matchmaking_server/internal/games"
)

const (
	testGame   = "game_demo_1v1"
	testRegion = "ap-southeast"
	testNow    = int64(1_800_000_000)
)

func duelMode() games.Mode {
	return games.Mode{
		ModeID:            "duel",
		DisplayName:       "Duel 1v1",
		Enabled:           true,
		TeamCount:         2,
		PlayersPerTeam:    1,
		InitialMMRRange:   100,
		ExpandStep:        50,
		ExpandIntervalSec: 10,
		MaxMMRRange:       600,
		MaxWaitSec:        60,
	}
}

func squadMode() games.Mode {
	m := duelMode()
	m.ModeID = "squad"
	m.PlayersPerTeam = 2
	m.InitialMMRRange = 1000
	m.MaxMMRRange = 1000
	return m
}

func ticket(id, user string, mmr float64, waited int64, mode, region string) Ticket {
	return Ticket{
		ID:       id,
		UserID:   user,
		GameID:   testGame,
		Mode:     mode,
		Region:   region,
		MMR:      mmr,
		QueuedAt: testNow - waited,
	}
}

func params(mode string) Params {
	return Params{GameID: testGame, Mode: mode, Region: testRegion, Now: testNow}
}

func realIDs(m Match) map[string]int {
	ids := map[string]int{}
	for _, team := range m.Teams {
		for _, member := range team.Members {
			if !member.IsBot {
				ids[member.TicketID]++
			}
		}
	}
	return ids
}

func TestDuelMatchesPlayersWithinMMRRange(t *testing.T) {
	tickets := []Ticket{
		ticket("t1", "u_101", 1000, 0, "duel", testRegion),
		ticket("t2", "u_204", 1080, 0, "duel", testRegion),
	}
	matches := MatchTickets(tickets, duelMode(), true, params("duel"))
	if len(matches) != 1 {
		t.Fatalf("got %d matches, want 1", len(matches))
	}
	m := matches[0]
	if m.GameID != testGame || m.Mode != "duel" || m.Region != testRegion {
		t.Fatalf("unexpected match identity: %+v", m)
	}
	if len(m.Teams) != 2 {
		t.Fatalf("got %d teams, want 2", len(m.Teams))
	}
	ids := realIDs(m)
	if ids["t1"] != 1 || ids["t2"] != 1 {
		t.Fatalf("unexpected members: %+v", m.Teams)
	}
	for i, team := range m.Teams {
		if team.Team != i+1 || len(team.Members) != 1 {
			t.Fatalf("unexpected team: %+v", team)
		}
		if len(m.Tickets[i]) != 1 {
			t.Fatalf("roster of team %d has %d tickets, want 1", i+1, len(m.Tickets[i]))
		}
	}
}

func TestNotEnoughPlayersCreatesNoMatch(t *testing.T) {
	tickets := []Ticket{ticket("t1", "u_101", 1000, 0, "duel", testRegion)}
	if matches := MatchTickets(tickets, duelMode(), true, params("duel")); len(matches) != 0 {
		t.Fatalf("got %d matches, want 0", len(matches))
	}
}

func TestMMRRangeExpandsWithWaitTime(t *testing.T) {
	fresh := []Ticket{
		ticket("t1", "u_101", 1000, 0, "duel", testRegion),
		ticket("t2", "u_204", 1180, 0, "duel", testRegion),
	}
	if matches := MatchTickets(fresh, duelMode(), true, params("duel")); len(matches) != 0 {
		t.Fatalf("fresh tickets: got %d matches, want 0", len(matches))
	}

	waited := []Ticket{
		ticket("t1", "u_101", 1000, 20, "duel", testRegion),
		ticket("t2", "u_204", 1180, 20, "duel", testRegion),
	}
	if matches := MatchTickets(waited, duelMode(), true, params("duel")); len(matches) != 1 {
		t.Fatalf("after 20s: got %d matches, want 1", len(matches))
	}
}

func TestSquadSplitsFourPlayersRoundRobin(t *testing.T) {
	tickets := []Ticket{
		ticket("t1", "u1", 1000, 4, "squad", testRegion),
		ticket("t2", "u2", 1100, 3, "squad", testRegion),
		ticket("t3", "u3", 1200, 2, "squad", testRegion),
		ticket("t4", "u4", 1300, 1, "squad", testRegion),
	}
	matches := MatchTickets(tickets, squadMode(), true, params("squad"))
	if len(matches) != 1 {
		t.Fatalf("got %d matches, want 1", len(matches))
	}
	m := matches[0]
	if len(m.Teams) != 2 {
		t.Fatalf("got %d teams, want 2", len(m.Teams))
	}
	// MMR giảm dần: 1300, 1200, 1100, 1000 -> đội 1, 2, 1, 2.
	want := [][]string{{"t4", "t2"}, {"t3", "t1"}}
	for i, team := range m.Teams {
		if len(team.Members) != 2 {
			t.Fatalf("team %d has %d members, want 2", i+1, len(team.Members))
		}
		for j, member := range team.Members {
			if member.TicketID != want[i][j] {
				t.Fatalf("team %d member %d = %s, want %s", i+1, j, member.TicketID, want[i][j])
			}
		}
		if len(m.Tickets[i]) != 2 {
			t.Fatalf("roster team %d has %d tickets, want 2", i+1, len(m.Tickets[i]))
		}
	}
}

func TestBotFillAfterMaxWait(t *testing.T) {
	mode := duelMode()
	mode.AllowBotFill = true

	early := []Ticket{ticket("t1", "u_101", 1000, 10, "duel", testRegion)}
	if matches := MatchTickets(early, mode, true, params("duel")); len(matches) != 0 {
		t.Fatalf("before max_wait_sec: got %d matches, want 0", len(matches))
	}

	late := []Ticket{ticket("t1", "u_101", 1000, 60, "duel", testRegion)}
	matches := MatchTickets(late, mode, true, params("duel"))
	if len(matches) != 1 {
		t.Fatalf("got %d matches, want 1", len(matches))
	}
	bots := 0
	humans := 0
	for _, team := range matches[0].Teams {
		for _, member := range team.Members {
			if member.IsBot {
				bots++
				if member.TicketID != "" || member.UserID != "bot_1" {
					t.Fatalf("unexpected bot: %+v", member)
				}
			} else {
				humans++
			}
		}
	}
	if bots != 1 || humans != 1 {
		t.Fatalf("got %d humans and %d bots, want 1 and 1", humans, bots)
	}
	rosterTickets := 0
	for _, tickets := range matches[0].Tickets {
		rosterTickets += len(tickets)
	}
	if rosterTickets != 1 {
		t.Fatalf("rosters contain %d tickets, want only the real ticket", rosterTickets)
	}

	mode.AllowBotFill = false
	if matches := MatchTickets(late, mode, true, params("duel")); len(matches) != 0 {
		t.Fatalf("bot fill disabled: got %d matches, want 0", len(matches))
	}
}

func TestDifferentRegionsAreNotMatchedTogether(t *testing.T) {
	tickets := []Ticket{
		ticket("t1", "u_101", 1000, 0, "duel", testRegion),
		ticket("t2", "u_204", 1000, 0, "duel", "eu-west"),
	}
	if matches := MatchTickets(tickets, duelMode(), true, params("duel")); len(matches) != 0 {
		t.Fatalf("got %d matches, want 0", len(matches))
	}

	other := []Ticket{
		ticket("t1", "u_101", 1000, 0, "duel", "eu-west"),
		ticket("t2", "u_204", 1000, 0, "duel", "eu-west"),
	}
	p := params("duel")
	p.Region = "eu-west"
	if matches := MatchTickets(other, duelMode(), true, p); len(matches) != 1 {
		t.Fatalf("same other region: got %d matches, want 1", len(matches))
	}
}

func TestDisabledModeOrGameCreatesNoMatch(t *testing.T) {
	tickets := []Ticket{
		ticket("t1", "u_101", 1000, 0, "duel", testRegion),
		ticket("t2", "u_204", 1000, 0, "duel", testRegion),
	}
	mode := duelMode()
	mode.Enabled = false
	if matches := MatchTickets(tickets, mode, true, params("duel")); len(matches) != 0 {
		t.Fatalf("disabled mode: got %d matches, want 0", len(matches))
	}
	if matches := MatchTickets(tickets, duelMode(), false, params("duel")); len(matches) != 0 {
		t.Fatalf("disabled game: got %d matches, want 0", len(matches))
	}
}

func TestTicketAppearsInAtMostOneMatch(t *testing.T) {
	var tickets []Ticket
	for i := 0; i < 5; i++ {
		id := string(rune('a' + i))
		tickets = append(tickets, ticket(id, "u_"+id, 1000, int64(5-i), "duel", testRegion))
	}
	matches := MatchTickets(tickets, duelMode(), true, params("duel"))
	if len(matches) != 2 {
		t.Fatalf("got %d matches, want 2", len(matches))
	}
	seen := map[string]int{}
	for _, m := range matches {
		for id, n := range realIDs(m) {
			seen[id] += n
		}
	}
	for id, n := range seen {
		if n > 1 {
			t.Fatalf("ticket %s appears in %d matches", id, n)
		}
	}
	if len(seen) != 4 {
		t.Fatalf("matched %d tickets, want 4", len(seen))
	}
}
