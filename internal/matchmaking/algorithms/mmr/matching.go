package mmr

import (
	"fmt"
	"math"
	"math/rand/v2"
	"sort"

	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking"
)

type candidate struct {
	ticket  *matchmaking.Ticket
	mmr     float64
	allowed float64
	wait    float64
}

func (mode Config) Match(tickets []matchmaking.Ticket, params matchmaking.Params) []matchmaking.Match {
	size := mode.TeamCount * mode.PlayersPerTeam
	var pool []candidate
	seen := make(map[string]bool, len(tickets))
	for i := range tickets {
		t := &tickets[i]
		if seen[t.ID] || t.GameID != params.GameID || t.Mode != params.Mode || t.Region != params.Region || mode.QueuePolicy().Expired(params.Now, t.QueuedAt) {
			continue
		}
		seen[t.ID] = true
		wait := math.Max(0, float64(params.Now-t.QueuedAt))
		pool = append(pool, candidate{ticket: t, mmr: score(t.Attributes), wait: wait, allowed: allowedRange(mode, wait)})
	}
	return matchGroup(pool, mode, size, params)
}

func allowedRange(mode Config, wait float64) float64 {
	steps := 0.0
	if mode.ExpandIntervalSec > 0 {
		steps = math.Floor(wait / float64(mode.ExpandIntervalSec))
	}
	return math.Min(mode.MaxMMRRange, mode.InitialMMRRange+mode.ExpandStep*steps)
}

func compatible(a, b candidate) bool {
	return math.Abs(a.mmr-b.mmr) <= math.Min(a.allowed, b.allowed)
}

func matchGroup(pool []candidate, mode Config, size int, params matchmaking.Params) []matchmaking.Match {
	sort.Slice(pool, func(i, j int) bool {
		if pool[i].ticket.QueuedAt != pool[j].ticket.QueuedAt {
			return pool[i].ticket.QueuedAt < pool[j].ticket.QueuedAt
		}
		return pool[i].ticket.ID < pool[j].ticket.ID
	})

	matched := make([]bool, len(pool))
	var matches []matchmaking.Match
	for ai := range pool {
		if matched[ai] {
			continue
		}
		anchor := pool[ai]
		group := []int{ai}

		var candidates []int
		for ci := range pool {
			if ci == ai || matched[ci] {
				continue
			}
			if compatible(anchor, pool[ci]) {
				candidates = append(candidates, ci)
			}
		}
		sort.Slice(candidates, func(i, j int) bool {
			a, b := pool[candidates[i]], pool[candidates[j]]
			da := math.Abs(a.mmr - anchor.mmr)
			db := math.Abs(b.mmr - anchor.mmr)
			if da != db {
				return da < db
			}
			if a.ticket.QueuedAt != b.ticket.QueuedAt {
				return a.ticket.QueuedAt < b.ticket.QueuedAt
			}
			return a.ticket.ID < b.ticket.ID
		})

		for _, ci := range candidates {
			if len(group) == size {
				break
			}
			ok := true
			for _, gi := range group {
				if !compatible(pool[ci], pool[gi]) {
					ok = false
					break
				}
			}
			if ok {
				group = append(group, ci)
			}
		}

		botFill := len(group) < size && mode.AllowBotFill && anchor.wait >= float64(mode.BotFillAfterSec) && len(group) >= mode.minRealPlayers()
		if len(group) < size && !botFill {
			continue
		}

		members := make([]candidate, 0, len(group))
		for _, gi := range group {
			matched[gi] = true
			members = append(members, pool[gi])
		}
		matches = append(matches, buildMatch(members, size-len(group), mode, params))
	}
	return matches
}

func (mode Config) minRealPlayers() int {
	if !mode.AllowFullBotTeam {
		return max(mode.MinRealPlayers, mode.TeamCount)
	}
	return mode.MinRealPlayers
}

func buildMatch(real []candidate, bots int, mode Config, params matchmaking.Params) matchmaking.Match {
	sort.SliceStable(real, func(i, j int) bool {
		if real[i].mmr != real[j].mmr {
			return real[i].mmr > real[j].mmr
		}
		return real[i].ticket.ID < real[j].ticket.ID
	})
	if mode.TeamBalanceMethod == "random" {
		rand.Shuffle(len(real), func(i, j int) { real[i], real[j] = real[j], real[i] })
	}
	botCounts := distributeBots(bots, len(real), mode)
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
			t := real[index].ticket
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

func distributeBots(bots, real int, mode Config) []int {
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
