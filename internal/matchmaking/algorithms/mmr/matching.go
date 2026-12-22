package mmr

import (
	"math"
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

		botFill := len(group) < size && mode.AllowBotFill && anchor.wait >= float64(mode.BotFillAfterSec) && len(group) >= mode.lobbyConfig().MinHumans()
		if len(group) < size && !botFill {
			continue
		}

		members := make([]candidate, 0, len(group))
		for _, gi := range group {
			matched[gi] = true
			members = append(members, pool[gi])
		}
		matches = append(matches, buildMatch(members, mode, params))
	}
	return matches
}

func buildMatch(real []candidate, mode Config, params matchmaking.Params) matchmaking.Match {
	sort.SliceStable(real, func(i, j int) bool {
		if real[i].mmr != real[j].mmr {
			return real[i].mmr > real[j].mmr
		}
		return real[i].ticket.ID < real[j].ticket.ID
	})
	tickets := make([]*matchmaking.Ticket, 0, len(real))
	for _, member := range real {
		tickets = append(tickets, member.ticket)
	}
	return mode.lobbyConfig().Build(tickets, params)
}
