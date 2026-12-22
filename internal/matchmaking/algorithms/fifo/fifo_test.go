package fifo

import (
	"reflect"
	"testing"

	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking"
)

func TestSelectionUsesAdmissionSequence(t *testing.T) {
	m, err := (Algorithm{}).ParseConfig([]byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	params := matchmaking.Params{GameID: "game", Mode: "duel", Region: "asia", Now: 100}
	first := ticket(params, "z", 1, 90)
	second := ticket(params, "m", 2, 90)
	replacement := ticket(params, "replacement", 2, 90)
	third := ticket(params, "a", 3, 90)
	expired := ticket(params, "expired", 4, 40)
	other := ticket(params, "other", 1, 90)
	other.Region = "other"
	matches := m.Match([]matchmaking.Ticket{third, other, second, replacement, expired, first}, params)
	if len(matches) != 1 {
		t.Fatalf("got %d matches, want 1", len(matches))
	}
	got := []string{matches[0].Teams[0].Members[0].TicketID, matches[0].Teams[1].Members[0].TicketID}
	if want := []string{"z", "m"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got players %v, want %v", got, want)
	}
}

func TestBotFillUsesOldestRemainingTicket(t *testing.T) {
	params := matchmaking.Params{GameID: "game", Mode: "teams", Region: "asia", Now: 100}
	pool := []matchmaking.Ticket{ticket(params, "latest", 2, 98), ticket(params, "oldest", 1, 90)}
	for _, tc := range []struct {
		name     string
		pool     []matchmaking.Ticket
		wantBots int
	}{
		{"threshold reached", pool, 2},
		{"minimum not met", pool[:1], 0},
		{"oldest not ready", []matchmaking.Ticket{ticket(params, "first", 1, 91), pool[0]}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := (Algorithm{}).ParseConfig([]byte(`{"players_per_team":2,"allow_bot_fill":true,"bot_fill_after_sec":10,"min_real_players":2,"allow_full_bot_team":false}`))
			if err != nil {
				t.Fatal(err)
			}
			matches := m.Match(tc.pool, params)
			if tc.wantBots == 0 {
				if len(matches) != 0 {
					t.Fatal("formed a match before meeting bot fill conditions")
				}
				return
			}
			if len(matches) != 1 {
				t.Fatalf("got %d matches, want 1", len(matches))
			}
			for _, team := range matches[0].Teams {
				if len(team.Members) != 2 || team.Members[0].IsBot || !team.Members[1].IsBot {
					t.Fatalf("expected one human and one bot per team, got %+v", team.Members)
				}
			}
		})
	}
}

func ticket(p matchmaking.Params, id string, sequence, queuedAt int64) matchmaking.Ticket {
	return matchmaking.Ticket{
		ID: id, UserID: id, GameID: p.GameID, Mode: p.Mode, Region: p.Region,
		QueueSequence: sequence, QueuedAt: queuedAt,
	}
}
