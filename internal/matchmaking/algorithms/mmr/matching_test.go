package mmr

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking"
)

func TestWaitAndBotThresholds(t *testing.T) {
	cfg := Config{TeamCount: 2, PlayersPerTeam: 3, TeamBalanceMethod: "round_robin", ExpandIntervalSec: 10,
		InitialMMRRange: 50, MaxMMRRange: 100, AllowBotFill: true, BotFillAfterSec: 60, MinRealPlayers: 3, MaxWaitSec: 120, BotDistribution: "balanced"}
	tickets := players(6)
	for _, tc := range []struct {
		name          string
		wait          int64
		players, want int
	}{
		{"full lobby", 1, 6, 1}, {"before fill", 59, 3, 0}, {"fill boundary", 60, 3, 1},
		{"need more humans", 90, 2, 0}, {"timeout", 120, 6, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			matches := cfg.Match(tickets[:tc.players], matchmaking.Params{GameID: "game", Mode: "mode", Region: "region", Now: tc.wait})
			if len(matches) != tc.want {
				t.Fatalf("got %d matches, want %d", len(matches), tc.want)
			}
		})
	}
	cfg.MaxWaitSec = 0
	if matches := cfg.Match(tickets[:3], matchmaking.Params{GameID: "game", Mode: "mode", Region: "region", Now: 10000}); len(matches) != 1 {
		t.Fatal("unlimited search should still match after the original TTL")
	}
}

func TestTeamAndBotCombinations(t *testing.T) {
	for _, team := range []string{"round_robin", "snake_draft", "random"} {
		for _, bots := range []string{"balanced", "random", "concentrated"} {
			t.Run(team+"/"+bots, func(t *testing.T) {
				for _, fullBots := range []bool{false, true} {
					cfg := Config{TeamCount: 3, PlayersPerTeam: 3, TeamBalanceMethod: team, ExpandIntervalSec: 10,
						InitialMMRRange: 100, MaxMMRRange: 100, AllowBotFill: true, MinRealPlayers: 1, BotDistribution: bots, AllowFullBotTeam: fullBots}
					for n := cfg.lobbyConfig().MinHumans(); n <= 9; n++ {
						matches := cfg.Match(players(n), matchmaking.Params{GameID: "game", Mode: "mode", Region: "region"})
						if len(matches) != 1 {
							t.Fatalf("got %d matches for %d players", len(matches), n)
						}
						seen := map[string]bool{}
						minBots, maxBots := 9, 0
						for _, team := range matches[0].Teams {
							if len(team.Members) != 3 {
								t.Fatalf("invalid lineup: %+v", team)
							}
							count := 0
							for _, p := range team.Members {
								if seen[p.UserID] {
									t.Fatalf("duplicate member %s", p.UserID)
								}
								seen[p.UserID] = true
								if p.IsBot {
									count++
								}
							}
							if !fullBots && count == 3 {
								t.Fatal("unexpected bot-only team")
							}
							minBots, maxBots = min(minBots, count), max(maxBots, count)
						}
						if bots == "balanced" && maxBots-minBots > 1 {
							t.Fatal("uneven bot distribution")
						}
					}
				}
			})
		}
	}
}

func TestConfigTimeValidation(t *testing.T) {
	for _, tc := range []struct {
		wait  int
		valid bool
	}{{0, true}, {30, false}, {60, false}, {61, true}} {
		input := fmt.Sprintf(`{"max_wait_sec":%d,"allow_bot_fill":true,"bot_fill_after_sec":60}`, tc.wait)
		_, err := (Algorithm{}).ParseConfig(json.RawMessage(input))
		if (err == nil) != tc.valid {
			t.Fatalf("%s: unexpected error result %v", input, err)
		}
	}
}

func players(n int) []matchmaking.Ticket {
	result := make([]matchmaking.Ticket, n)
	for i := range result {
		id := fmt.Sprint(i)
		result[i] = matchmaking.Ticket{ID: id, UserID: id, GameID: "game", Mode: "mode", Region: "region",
			Attributes: json.RawMessage(fmt.Sprintf(`{"mmr":%d}`, 1000+i))}
	}
	return result
}
