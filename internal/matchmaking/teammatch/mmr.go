package teammatch

import (
	"encoding/json"
	"math"
	"sort"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking/lobby"
)

func bound(n float64) *float64 { return &n }

var Schema = matchmaking.Schema{ID: "team_mmr", Name: "Team Match MMR", Fields: []matchmaking.Field{
	{Key: "min_members", Label: "Minimum team members", Group: "Team Match", Type: "integer", Default: 2, Min: bound(1), Max: bound(100)},
	{Key: "premade_balance_mmr_tolerance", Label: "Additional MMR difference for balancing premade players", Group: "Team Match", Type: "number", Default: 0, Min: bound(0)},
	{Key: "initial_mmr_range", Label: "Initial MMR range", Group: "MMR", Type: "number", Default: 100, Min: bound(0)},
	{Key: "expand_step", Label: "MMR expansion step", Group: "MMR", Type: "number", Default: 50, Min: bound(0)},
	{Key: "expand_interval_sec", Label: "MMR expansion interval", Group: "MMR", Type: "integer", Default: 10, Min: bound(1), Max: bound(math.MaxInt32)},
	{Key: "max_mmr_range", Label: "Maximum MMR range", Group: "MMR", Type: "number", Default: 600, Min: bound(0)},
}}

type Config struct {
	MinMembers int     `json:"min_members"`
	Tolerance  float64 `json:"premade_balance_mmr_tolerance"`
	Initial    float64 `json:"initial_mmr_range"`
	Step       float64 `json:"expand_step"`
	Interval   int64   `json:"expand_interval_sec"`
	Maximum    float64 `json:"max_mmr_range"`
}

func Parse(raw json.RawMessage, capacity int) (Config, error) {
	var c Config
	err := lobby.ParseConfig(raw, Schema.Fields, &c)
	if err == nil && c.MinMembers > capacity {
		err = &matchmaking.ConfigError{Field: "min_members", Message: "must fit one side of the linked Solo Match mode"}
	}
	if err == nil && c.Maximum < c.Initial {
		err = &matchmaking.ConfigError{Field: "max_mmr_range", Message: "must be at least initial_mmr_range"}
	}
	return c, err
}

type entry struct {
	players []*matchmaking.Ticket
	score   float64
}

func (c Config) accepts(a, b entry, now int64) bool {
	radius := func(e entry) float64 {
		wait := max(0, now-e.players[0].QueuedAt)
		return min(c.Maximum, c.Initial+c.Step*float64(wait/c.Interval))
	}
	return math.Abs(a.score-b.score) <= min(radius(a), radius(b))
}

// Candidate returns the oldest complete eligible match for this Team Match mode.
func (c Config) Candidate(tickets []matchmaking.Ticket, mode string, shape lobby.Config, p matchmaking.Params) (matchmaking.Match, bool) {
	var entries []entry
	groups := make(map[string][]*matchmaking.Ticket)
	policy := matchmaking.QueuePolicy{MaxWaitSec: shape.MaxWaitSec}
	for i := range tickets {
		t := &tickets[i]
		if t.UserID == "" || t.GameID != p.GameID || t.Mode != p.Mode || t.Region != p.Region || policy.Expired(p.Now, t.QueuedAt) {
			continue
		}
		if t.TeamEntry == "" {
			entries = append(entries, entry{[]*matchmaking.Ticket{t}, auth.MMRFromUserData(t.Attributes)})
		} else if t.TeamMode == mode {
			groups[t.TeamEntry] = append(groups[t.TeamEntry], t)
		}
	}
	haveTeam := false
	for _, members := range groups {
		first := members[0]
		if len(members) != first.TeamSize || len(members) < c.MinMembers || len(members) > shape.PlayersPerTeam {
			continue
		}
		seen := make(map[string]bool)
		sum := 0.0
		for _, t := range members {
			if t.TeamSize != len(members) || seen[t.UserID] {
				break
			}
			seen[t.UserID] = true
			sum += auth.MMRFromUserData(t.Attributes) / float64(len(members))
		}
		if len(seen) == len(members) {
			entries = append(entries, entry{members, sum})
			haveTeam = true
		}
	}
	if !haveTeam {
		return matchmaking.Match{}, false
	}
	sort.Slice(entries, func(i, j int) bool { return matchmaking.Older(entries[i].players[0], entries[j].players[0]) })
	capacity := shape.PlayersPerTeam * shape.TeamCount
	remainingPlayers := 0
	budget := 30000
	for _, e := range entries {
		remainingPlayers += len(e.players)
	}
	for index, anchor := range entries {
		if remainingPlayers < capacity || budget <= 0 {
			break
		}
		remainingPlayers -= len(anchor.players)
		selected := []entry{anchor}
		visitedUsers := make(map[string]bool)
		for _, t := range anchor.players {
			visitedUsers[t.UserID] = true
		}
		var find func(int, int, bool) (matchmaking.Match, bool)
		find = func(next, count int, hasTeam bool) (matchmaking.Match, bool) {
			budget--
			if budget < 0 {
				return matchmaking.Match{}, false
			}
			if count == capacity {
				if hasTeam {
					return c.place(selected, shape, p, &budget)
				}
				return matchmaking.Match{}, false
			}
			for i := next; i < len(entries) && budget > 0; i++ {
				e := entries[i]
				if count+len(e.players) > capacity {
					continue
				}
				compatible := true
				for _, t := range e.players {
					if visitedUsers[t.UserID] {
						compatible = false
						break
					}
				}
				if !compatible {
					continue
				}
				for _, existing := range selected {
					if !c.accepts(e, existing, p.Now) {
						compatible = false
						break
					}
				}
				if !compatible {
					continue
				}
				selected = append(selected, e)
				for _, t := range e.players {
					visitedUsers[t.UserID] = true
				}
				result, ok := find(i+1, count+len(e.players), hasTeam || e.players[0].TeamEntry != "")
				selected = selected[:len(selected)-1]
				for _, t := range e.players {
					delete(visitedUsers, t.UserID)
				}
				if ok {
					return result, true
				}
			}
			return matchmaking.Match{}, false
		}
		if match, ok := find(index+1, len(anchor.players), anchor.players[0].TeamEntry != ""); ok {
			return match, true
		}
	}
	return matchmaking.Match{}, false
}

func (c Config) place(entries []entry, shape lobby.Config, p matchmaking.Params, remaining *int) (matchmaking.Match, bool) {
	ordered := append([]entry(nil), entries...)
	sort.SliceStable(ordered, func(i, j int) bool { return len(ordered[i].players) > len(ordered[j].players) })
	type side struct {
		size, premade int
		sum           float64
	}
	sides := make([]side, shape.TeamCount)
	working := make([]int, len(ordered))
	var best []int
	bestMMR := math.Inf(1)
	bestPremade := math.MaxInt
	bestChosenMMR := math.Inf(1)
	spread := func() (float64, int) {
		lo, hi := math.Inf(1), math.Inf(-1)
		minP, maxP := math.MaxInt, 0
		for _, s := range sides {
			mean := s.sum
			lo, hi = min(lo, mean), max(hi, mean)
			minP, maxP = min(minP, s.premade), max(maxP, s.premade)
		}
		return hi - lo, maxP - minP
	}
	var search func(int, *int, func())
	search = func(index int, budget *int, evaluate func()) {
		*budget = *budget - 1
		if *budget < 0 {
			return
		}
		if index == len(ordered) {
			evaluate()
			return
		}
		e := ordered[index]
		n := len(e.players)
		seen := make(map[side]bool)
		for i, prior := range sides {
			if *budget < 0 {
				return
			}
			if prior.size+n > shape.PlayersPerTeam || seen[prior] {
				continue
			}
			seen[prior] = true
			sides[i].size += n
			sides[i].sum += e.score * (float64(n) / float64(shape.PlayersPerTeam))
			if e.players[0].TeamEntry != "" {
				sides[i].premade += n
			}
			working[index] = i
			search(index+1, budget, evaluate)
			sides[i] = prior
		}
	}
	limit := min(6000, *remaining/2)
	budget := limit
	search(0, &budget, func() { m, _ := spread(); bestMMR = min(bestMMR, m) })
	*remaining -= limit - budget
	if math.IsInf(bestMMR, 1) {
		return matchmaking.Match{}, false
	}
	budget = limit
	search(0, &budget, func() {
		m, pm := spread()
		if m <= bestMMR+c.Tolerance && (pm < bestPremade || pm == bestPremade && m < bestChosenMMR) {
			bestPremade, bestChosenMMR = pm, m
			best = append(best[:0], working...)
		}
	})
	*remaining -= limit - budget
	if best == nil {
		return matchmaking.Match{}, false
	}
	result := matchmaking.Match{GameID: p.GameID, Mode: p.Mode, Region: p.Region, Teams: make([]matchmaking.Team, shape.TeamCount), Tickets: make([][]*matchmaking.Ticket, shape.TeamCount)}
	for i := range result.Teams {
		result.Teams[i].Team = i + 1
	}
	for i, e := range ordered {
		side := best[i]
		for _, t := range e.players {
			result.Teams[side].Members = append(result.Teams[side].Members, matchmaking.Member{TicketID: t.ID, UserID: t.UserID})
			result.Tickets[side] = append(result.Tickets[side], t)
		}
	}
	return result, true
}
