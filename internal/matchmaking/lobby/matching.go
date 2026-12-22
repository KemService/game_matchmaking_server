package lobby

import (
	"fmt"
	"math/rand/v2"

	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking"
)

func (mode Config) MinHumans() int {
	if !mode.AllowFullBotTeam {
		return max(mode.MinRealPlayers, mode.TeamCount)
	}
	return mode.MinRealPlayers
}

// Build assigns real players in the supplied order, subject to the team method.
func (mode Config) Build(real []*matchmaking.Ticket, params matchmaking.Params) matchmaking.Match {
	bots := mode.TeamCount*mode.PlayersPerTeam - len(real)
	if mode.TeamBalanceMethod == "random" {
		rand.Shuffle(len(real), func(i, j int) { real[i], real[j] = real[j], real[i] })
	}
	botCounts := mode.distributeBots(bots, len(real))
	match := matchmaking.Match{GameID: params.GameID, Mode: params.Mode, Region: params.Region, Teams: make([]matchmaking.Team, mode.TeamCount), Tickets: make([][]*matchmaking.Ticket, mode.TeamCount)}
	for i := range match.Teams {
		match.Teams[i] = matchmaking.Team{Team: i + 1, Members: make([]matchmaking.Member, 0, mode.PlayersPerTeam)}
	}
	index := 0
	for round := 0; round < mode.PlayersPerTeam; round++ {
		for i := range match.Teams {
			team := i
			if mode.TeamBalanceMethod == "snake_draft" && round%2 == 1 {
				team = mode.TeamCount - 1 - i
			}
			if len(match.Teams[team].Members) >= mode.PlayersPerTeam-botCounts[team] {
				continue
			}
			t := real[index]
			match.Teams[team].Members = append(match.Teams[team].Members, matchmaking.Member{TicketID: t.ID, UserID: t.UserID})
			match.Tickets[team] = append(match.Tickets[team], t)
			index++
		}
	}
	botID := 1
	for team, count := range botCounts {
		for i := 0; i < count; i++ {
			match.Teams[team].Members = append(match.Teams[team].Members, matchmaking.Member{UserID: fmt.Sprintf("bot_%d", botID), IsBot: true})
			botID++
		}
	}
	return match
}

func (mode Config) distributeBots(bots, real int) []int {
	counts := make([]int, mode.TeamCount)
	capacity := mode.PlayersPerTeam
	if !mode.AllowFullBotTeam {
		capacity--
	}
	switch mode.BotDistribution {
	case "concentrated":
		for i := len(counts) - 1; i >= 0 && bots > 0; i-- {
			counts[i] = min(bots, capacity)
			bots -= counts[i]
		}
	case "random":
		slots := make([]int, 0, capacity*len(counts))
		for i := range counts {
			for j := 0; j < capacity; j++ {
				slots = append(slots, i)
			}
		}
		rand.Shuffle(len(slots), func(i, j int) { slots[i], slots[j] = slots[j], slots[i] })
		for _, team := range slots[:bots] {
			counts[team]++
		}
	default:
		for i := 0; i < bots; i++ {
			counts[(real+i)%len(counts)]++
		}
	}
	return counts
}
