package fifo

import (
	"cmp"
	"slices"

	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking"
)

func (m matcher) Match(tickets []matchmaking.Ticket, params matchmaking.Params) []matchmaking.Match {
	pool := make([]*matchmaking.Ticket, 0, len(tickets))
	// A replacement can appear in the same snapshot as the ticket it replaces.
	seen := make(map[int64]bool, len(tickets))
	for i := range tickets {
		t := &tickets[i]
		if t.QueueSequence <= 0 || seen[t.QueueSequence] || t.GameID != params.GameID ||
			t.Mode != params.Mode || t.Region != params.Region ||
			m.QueuePolicy().Expired(params.Now, t.QueuedAt) {
			continue
		}
		seen[t.QueueSequence] = true
		pool = append(pool, t)
	}
	slices.SortFunc(pool, func(a, b *matchmaking.Ticket) int {
		return cmp.Compare(a.QueueSequence, b.QueueSequence)
	})

	size := m.TeamCount * m.PlayersPerTeam
	var matches []matchmaking.Match
	for len(pool) >= size {
		matches = append(matches, m.Build(pool[:size], params))
		pool = pool[size:]
	}
	if m.AllowBotFill && len(pool) >= m.MinHumans() &&
		params.Now-pool[0].QueuedAt >= int64(m.BotFillAfterSec) {
		matches = append(matches, m.Build(pool, params))
	}
	return matches
}
