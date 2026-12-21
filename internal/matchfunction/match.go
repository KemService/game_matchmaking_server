// Package matchfunction triển khai thuật toán ghép trận và gRPC MatchMakingFunctionService của Open Match 2.
package matchfunction

import (
	"fmt"
	"math"
	"sort"

	"github.com/KemNetServices/game_matchmaking_server/internal/games"
)

// Ticket là dữ liệu ticket đã được tách khỏi protobuf để thuật toán không phụ thuộc mạng.
type Ticket struct {
	ID       string
	UserID   string
	GameID   string
	Mode     string
	Region   string
	MMR      float64
	QueuedAt int64
}

// Member là một thành viên trong đội của kết quả ghép.
type Member struct {
	TicketID string `json:"ticket_id"`
	UserID   string `json:"user_id"`
	IsBot    bool   `json:"is_bot"`
}

// Team là một đội trong kết quả ghép.
type Team struct {
	Team    int      `json:"team"`
	Members []Member `json:"members"`
}

// Match là một lobby đã ghép.
type Match struct {
	GameID string `json:"game_id"`
	Mode   string `json:"mode"`
	Region string `json:"region"`
	Teams  []Team `json:"teams"`

	// Tickets giữ ticket gốc của người thật theo từng đội, cùng thứ tự với Teams.
	Tickets [][]*Ticket `json:"-"`
}

// Params xác định hàng đợi và thời điểm dùng để tính thời gian chờ.
type Params struct {
	GameID string
	Mode   string
	Region string
	Now    int64
}

type candidate struct {
	ticket  *Ticket
	allowed float64
	wait    float64
}

// MatchTickets ghép các ticket theo cấu hình mode.
// gameEnabled=false, mode không bật hoặc kích thước lobby không hợp lệ thì không trả match.
// Chỉ ghép ticket cùng game_id, mode và region với params.
func MatchTickets(tickets []Ticket, mode games.Mode, gameEnabled bool, params Params) []Match {
	if !gameEnabled || !mode.Enabled || mode.ModeID != params.Mode {
		return nil
	}
	size := mode.TeamCount * mode.PlayersPerTeam
	if mode.TeamCount < 1 || mode.PlayersPerTeam < 1 || size < 1 {
		return nil
	}

	groups := map[string][]candidate{}
	var order []string
	seen := make(map[string]struct{}, len(tickets))
	for i := range tickets {
		t := &tickets[i]
		if _, dup := seen[t.ID]; dup {
			continue
		}
		seen[t.ID] = struct{}{}
		if t.GameID != params.GameID || t.Mode != params.Mode || t.Region != params.Region {
			continue
		}
		wait := math.Max(0, float64(params.Now-t.QueuedAt))
		c := candidate{ticket: t, wait: wait, allowed: allowedRange(mode, wait)}
		key := t.GameID + "\x00" + t.Mode + "\x00" + t.Region
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], c)
	}
	sort.Strings(order)

	var matches []Match
	for _, key := range order {
		matches = append(matches, matchGroup(groups[key], mode, size, params)...)
	}
	return matches
}

func allowedRange(mode games.Mode, wait float64) float64 {
	steps := 0.0
	if mode.ExpandIntervalSec > 0 {
		steps = math.Floor(wait / float64(mode.ExpandIntervalSec))
	}
	return math.Min(mode.MaxMMRRange, mode.InitialMMRRange+mode.ExpandStep*steps)
}

func compatible(a, b candidate) bool {
	return math.Abs(a.ticket.MMR-b.ticket.MMR) <= math.Min(a.allowed, b.allowed)
}

func matchGroup(pool []candidate, mode games.Mode, size int, params Params) []Match {
	sort.Slice(pool, func(i, j int) bool {
		if pool[i].ticket.QueuedAt != pool[j].ticket.QueuedAt {
			return pool[i].ticket.QueuedAt < pool[j].ticket.QueuedAt
		}
		return pool[i].ticket.ID < pool[j].ticket.ID
	})

	matched := make([]bool, len(pool))
	var matches []Match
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
			da := math.Abs(a.ticket.MMR - anchor.ticket.MMR)
			db := math.Abs(b.ticket.MMR - anchor.ticket.MMR)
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

		botFill := len(group) < size && mode.AllowBotFill && anchor.wait >= float64(mode.MaxWaitSec)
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

type slot struct {
	ticket *Ticket
	member Member
	mmr    float64
	bot    bool
}

func buildMatch(real []candidate, bots int, mode games.Mode, params Params) Match {
	slots := make([]slot, 0, len(real)+bots)
	sum := 0.0
	for _, c := range real {
		sum += c.ticket.MMR
		slots = append(slots, slot{
			ticket: c.ticket,
			mmr:    c.ticket.MMR,
			member: Member{TicketID: c.ticket.ID, UserID: c.ticket.UserID, IsBot: false},
		})
	}
	botMMR := 0.0
	if len(real) > 0 {
		botMMR = sum / float64(len(real))
	}
	for n := 1; n <= bots; n++ {
		slots = append(slots, slot{
			mmr:    botMMR,
			bot:    true,
			member: Member{TicketID: "", UserID: fmt.Sprintf("bot_%d", n), IsBot: true},
		})
	}

	// Người thật trước bot; trong mỗi nhóm sắp theo MMR giảm dần.
	sort.SliceStable(slots, func(i, j int) bool {
		if slots[i].bot != slots[j].bot {
			return !slots[i].bot
		}
		if slots[i].mmr != slots[j].mmr {
			return slots[i].mmr > slots[j].mmr
		}
		return slots[i].member.TicketID < slots[j].member.TicketID
	})

	match := Match{
		GameID:  params.GameID,
		Mode:    params.Mode,
		Region:  params.Region,
		Teams:   make([]Team, mode.TeamCount),
		Tickets: make([][]*Ticket, mode.TeamCount),
	}
	for i := 0; i < mode.TeamCount; i++ {
		match.Teams[i] = Team{Team: i + 1, Members: []Member{}}
	}
	for i, s := range slots {
		team := i % mode.TeamCount
		match.Teams[team].Members = append(match.Teams[team].Members, s.member)
		if !s.bot && s.ticket != nil {
			match.Tickets[team] = append(match.Tickets[team], s.ticket)
		}
	}
	return match
}
