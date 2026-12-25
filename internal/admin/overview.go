package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/KemNetServices/game_matchmaking_server/internal/tickets"
)

type queueOverview struct {
	GameID        string `json:"game_id"`
	Mode          string `json:"mode"`
	Region        string `json:"region"`
	QueuedPlayers int    `json:"queued_players"`
	OldestWaitSec int64  `json:"oldest_wait_sec"`
}

type cooldownServer struct {
	ServerID      string `json:"server_id"`
	GameID        string `json:"game_id"`
	CooldownUntil string `json:"cooldown_until"`
}

type unresponsiveServer struct {
	ServerID          string  `json:"server_id"`
	GameID            string  `json:"game_id"`
	UnresponsiveSince *string `json:"unresponsive_since"`
	IsOnline          bool    `json:"is_online"`
}

type overviewResponse struct {
	GeneratedAt        string          `json:"generated_at"`
	QueuedPlayersTotal int             `json:"queued_players_total"`
	Queues             []queueOverview `json:"queues"`
	Servers            struct {
		Total          int64            `json:"total"`
		ByStatus       map[string]int64 `json:"by_status"`
		InCooldown     int              `json:"in_cooldown"`
		InUnresponsive int              `json:"in_unresponsive"`
	} `json:"servers"`
	CooldownServers     []cooldownServer     `json:"cooldown_servers"`
	UnresponsiveServers []unresponsiveServer `json:"unresponsive_servers"`
	MatchesCreatedTotal int64                `json:"matches_created_total"`
	Games               struct {
		Total    int64 `json:"total"`
		Enabled  int64 `json:"enabled"`
		Disabled int64 `json:"disabled"`
	} `json:"games"`
}

func (a *API) handleOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now().UTC()
	out := overviewResponse{
		GeneratedAt:         formatTime(now),
		Queues:              []queueOverview{},
		CooldownServers:     []cooldownServer{},
		UnresponsiveServers: []unresponsiveServer{},
	}

	waiting, err := a.redis.ListWaitingTickets(ctx)
	if err != nil {
		a.internalError(w, r, "list waiting tickets", err)
		return
	}
	type queueKey struct{ game, mode, region string }
	type queueAgg struct {
		count  int
		oldest int64
	}
	groups := map[queueKey]*queueAgg{}
	for _, wt := range waiting {
		fields, err := a.redis.GetTicketHash(ctx, wt.TicketID)
		if err != nil {
			if errors.Is(err, redisstore.ErrNotFound) {
				continue
			}
			a.internalError(w, r, "get ticket", err)
			return
		}
		if state := fields["state"]; state != "" && state != tickets.StateQueued {
			continue
		}
		queuedAt := wt.QueuedAt
		k := queueKey{fields["game_id"], fields["mode"], fields["region"]}
		agg, ok := groups[k]
		if !ok {
			agg = &queueAgg{oldest: queuedAt}
			groups[k] = agg
		}
		agg.count++
		if queuedAt < agg.oldest {
			agg.oldest = queuedAt
		}
		out.QueuedPlayersTotal++
	}
	for k, agg := range groups {
		wait := now.Unix() - agg.oldest
		if wait < 0 {
			wait = 0
		}
		out.Queues = append(out.Queues, queueOverview{
			GameID:        k.game,
			Mode:          k.mode,
			Region:        k.region,
			QueuedPlayers: agg.count,
			OldestWaitSec: wait,
		})
	}
	sort.Slice(out.Queues, func(i, j int) bool {
		a, b := out.Queues[i], out.Queues[j]
		if a.GameID != b.GameID {
			return a.GameID < b.GameID
		}
		if a.Mode != b.Mode {
			return a.Mode < b.Mode
		}
		return a.Region < b.Region
	})

	byStatus, err := a.repo.CountServersByStatus(ctx)
	if err != nil {
		a.internalError(w, r, "count servers", err)
		return
	}
	out.Servers.ByStatus = byStatus
	for _, n := range byStatus {
		out.Servers.Total += n
	}

	allServers, err := a.repo.ListAllGameServers(ctx)
	if err != nil {
		a.internalError(w, r, "list servers", err)
		return
	}
	for _, s := range allServers {
		_, remaining, active, err := a.redis.Cooldown(ctx, s.ServerID)
		if err != nil {
			a.internalError(w, r, "get cooldown", err)
			return
		}
		if active {
			out.CooldownServers = append(out.CooldownServers, cooldownServer{
				ServerID:      s.ServerID,
				GameID:        s.GameID,
				CooldownUntil: formatTime(now.Add(remaining)),
			})
		}
	}
	out.Servers.InCooldown = len(out.CooldownServers)

	flagged := make([]postgres.GameServer, 0)
	for _, s := range allServers {
		if s.Unresponsive {
			flagged = append(flagged, s)
		}
	}
	sort.Slice(flagged, func(i, j int) bool {
		a, b := flagged[i].UnresponsiveSince, flagged[j].UnresponsiveSince
		if a == nil && b == nil {
			return flagged[i].ServerID < flagged[j].ServerID
		}
		if a == nil {
			return false
		}
		if b == nil {
			return true
		}
		if a.Equal(*b) {
			return flagged[i].ServerID < flagged[j].ServerID
		}
		return a.Before(*b)
	})
	for _, s := range flagged {
		out.UnresponsiveServers = append(out.UnresponsiveServers, unresponsiveServer{
			ServerID:          s.ServerID,
			GameID:            s.GameID,
			UnresponsiveSince: formatTimePtr(s.UnresponsiveSince),
			IsOnline:          s.IsOnline,
		})
	}
	out.Servers.InUnresponsive = len(out.UnresponsiveServers)

	matches, err := a.redis.MatchesCreated(ctx)
	if err != nil {
		a.internalError(w, r, "get matches created", err)
		return
	}
	out.MatchesCreatedTotal = matches

	gameCounts, err := a.repo.CountGamesByStatus(ctx)
	if err != nil {
		a.internalError(w, r, "count games", err)
		return
	}
	out.Games.Enabled = gameCounts["enabled"]
	out.Games.Disabled = gameCounts["disabled"]
	for _, n := range gameCounts {
		out.Games.Total += n
	}
	writeJSON(w, http.StatusOK, out)
}

type auditLogResponse struct {
	ID         int64           `json:"id"`
	ActorType  string          `json:"actor_type"`
	AdminID    *string         `json:"admin_id"`
	ActorName  string          `json:"actor_name"`
	Action     string          `json:"action"`
	TargetType string          `json:"target_type"`
	TargetID   string          `json:"target_id"`
	Diff       json.RawMessage `json:"diff"`
	IPAddress  *string         `json:"ip_address"`
	CreatedAt  string          `json:"created_at"`
}

func parseTimeParam(w http.ResponseWriter, r *http.Request, name string) (*time.Time, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return nil, true
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		validationError(w, name, name+" must be an RFC 3339 timestamp")
		return nil, false
	}
	return &t, true
}

func (a *API) handleAuditLogs(w http.ResponseWriter, r *http.Request) {
	page, pageNum, pageSize, ok := parsePage(w, r)
	if !ok {
		return
	}
	from, ok := parseTimeParam(w, r, "from")
	if !ok {
		return
	}
	to, ok := parseTimeParam(w, r, "to")
	if !ok {
		return
	}
	q := r.URL.Query()
	items, total, err := a.repo.ListAuditLogs(r.Context(), postgres.AuditFilter{
		ActorType:  q.Get("actor_type"),
		Action:     q.Get("action"),
		TargetType: q.Get("target_type"),
		TargetID:   q.Get("target_id"),
		From:       from,
		To:         to,
		Page:       page,
	})
	if err != nil {
		a.internalError(w, r, "list audit logs", err)
		return
	}
	out := make([]auditLogResponse, 0, len(items))
	for _, item := range items {
		diff := item.Diff
		if len(diff) == 0 {
			diff = json.RawMessage(`{}`)
		}
		out = append(out, auditLogResponse{
			ID:         item.ID,
			ActorType:  item.ActorType,
			AdminID:    item.AdminID,
			ActorName:  item.ActorName,
			Action:     item.Action,
			TargetType: item.TargetType,
			TargetID:   item.TargetID,
			Diff:       diff,
			IPAddress:  item.IPAddress,
			CreatedAt:  formatTime(item.CreatedAt),
		})
	}
	writeJSON(w, http.StatusOK, listResponse{Items: out, Page: pageNum, PageSize: pageSize, Total: total})
}
