package frontend

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/director"
	"github.com/KemNetServices/game_matchmaking_server/internal/ids"
)

func (c *conn) updateCustomMatch(ctx context.Context, msg ClientMessage, fields map[string]json.RawMessage, user string) error {
	customMatchID := customMatchString(fields, "custom_match_id")
	if customMatchID == "" || customMatchID != c.customMatchID || msg.GameID != c.customMatchGame {
		return customMatchError("CUSTOM_MATCH_UNAVAILABLE")
	}
	target := customMatchString(fields, "member_id")
	var team int
	var err error
	if msg.Type == "change_custom_match_team" || msg.Type == "add_custom_match_bot" {
		team, err = customMatchInt(fields, "team", 0)
		if err != nil || (team == 0 && msg.Type == "change_custom_match_team") {
			return customMatchError("INVALID_REQUEST")
		}
	}
	var generated string
	switch msg.Type {
	case "start_custom_match", "add_custom_match_bot":
		generated, err = ids.NewMatchID()
	case "rotate_custom_match_code":
		generated, err = c.server.newInviteCode(ctx, msg.GameID, customInvitePrefix)
	}
	if err != nil {
		return err
	}
	var allocate *customMatch
	var readyDeadline int64
	var readyAttempt string

	err = c.server.changeCustomMatch(ctx, msg.GameID, "", func(rooms *[]customMatch) (customMatchChange, error) {
		allocate, readyDeadline = nil, 0
		r := findCustomMatch(*rooms, customMatchID, "")
		if r == nil {
			return customMatchChange{}, customMatchError("CUSTOM_MATCH_UNAVAILABLE")
		}
		index := slices.IndexFunc(r.Members, func(m customMatchMember) bool { return m.ID == user && m.Session == c.customMatchSession })
		if index < 0 {
			return customMatchChange{}, customMatchError("CUSTOM_MATCH_UNAVAILABLE")
		}
		if err := c.server.finishCustomMatch(ctx, r); err != nil {
			return customMatchChange{}, err
		}
		switch msg.Type {
		case "leave_custom_match", "change_custom_match_team", "custom_match_ready", "custom_match_return":
		default:
			if r.Host != user {
				return customMatchChange{}, customMatchError("CUSTOM_MATCH_HOST_REQUIRED")
			}
		}
		if r.State == customMatchStarting {
			return customMatchChange{}, customMatchError("CUSTOM_MATCH_BUSY")
		}
		if r.State == customMatchInMatch && msg.Type != "leave_custom_match" && msg.Type != "custom_match_return" {
			return customMatchChange{}, customMatchError("CUSTOM_MATCH_IN_PROGRESS")
		}
		if r.State == customMatchReady && time.Now().UnixMilli() >= r.Deadline {
			r.resetReady()
			if msg.Type == "custom_match_ready" {
				return customMatchChange{room: r}, nil
			}
		}
		if r.State == customMatchReady && msg.Type != "custom_match_ready" && msg.Type != "leave_custom_match" && msg.Type != "kick_custom_match_member" {
			return customMatchChange{}, customMatchError("CUSTOM_MATCH_BUSY")
		}

		change := customMatchChange{room: r}
		switch msg.Type {
		case "leave_custom_match":
			return r.remove(index, "left"), nil
		case "kick_custom_match_member", "remove_custom_match_bot":
			n := slices.IndexFunc(r.Members, func(m customMatchMember) bool {
				return m.ID == target && (m.Bot == (msg.Type == "remove_custom_match_bot"))
			})
			if n < 0 || n == index {
				return customMatchChange{}, customMatchError("INVALID_CUSTOM_MATCH_MEMBER")
			}
			if !r.Members[n].Bot {
				r.Kicked[target] = true
			}
			return r.remove(n, "kicked"), nil
		case "rotate_custom_match_code":
			if findCustomMatch(*rooms, "", generated) != nil {
				return customMatchChange{}, customMatchError("CUSTOM_MATCH_BUSY")
			}
			r.Code = generated
			change.events = append(change.events, r.codeEvent(c.customMatchSession))
		case "add_custom_match_bot", "change_custom_match_team", "start_custom_match":
			rules, err := r.Mode.CustomMatchRules()
			if err != nil {
				return customMatchChange{}, err
			}
			switch msg.Type {
			case "add_custom_match_bot":
				if !rules.AllowBots {
					return customMatchChange{}, customMatchError("CUSTOM_MATCH_BOTS_DISABLED")
				}
				selected := r.availableTeam(rules, team)
				if selected == 0 {
					return customMatchChange{}, customMatchError("CUSTOM_MATCH_TEAM_UNAVAILABLE")
				}
				r.Members = append(r.Members, customMatchMember{ID: "bot_" + generated, Bot: true, Team: selected})
			case "change_custom_match_team":
				if team == r.Members[index].Team {
					return customMatchChange{}, nil
				}
				if r.availableTeam(rules, team) == 0 {
					return customMatchChange{}, customMatchError("CUSTOM_MATCH_TEAM_UNAVAILABLE")
				}
				r.Members[index].Team = team
			case "start_custom_match":
				if c.server.opts.CustomMatchAllocator == nil {
					return customMatchChange{}, customMatchError("CUSTOM_MATCH_ALLOCATION_UNAVAILABLE")
				}
				if r.anyoneAway() || !rules.ValidateStart(r.counts(rules)) {
					return customMatchChange{}, customMatchError("CUSTOM_MATCH_START_CONDITIONS_NOT_MET")
				}
				if passed(r.ExpiresAt, time.Now().UnixMilli()) {
					return customMatchChange{}, customMatchError("CUSTOM_MATCH_UNAVAILABLE")
				}
				r.pauseExpiry()
				r.Attempt = generated
				r.State = customMatchReady
				r.Deadline = time.Now().Add(time.Duration(r.Mode.ReadyCheckTimeoutSec) * time.Second).UnixMilli()
				readyDeadline, readyAttempt = r.Deadline, r.Attempt
			}
		case "custom_match_return":
			r.Members[index].Away = false
			if !r.anyoneAway() {
				r.ReturnBy = 0
			}
		case "custom_match_ready":
			if r.State != customMatchReady || r.Attempt != customMatchString(fields, "ready_id") {
				return customMatchChange{}, customMatchError("CUSTOM_MATCH_READY_EXPIRED")
			}
			accepted, err := customMatchBool(fields, "ready", false)
			if err != nil || len(fields["ready"]) == 0 {
				return customMatchChange{}, customMatchError("INVALID_REQUEST")
			}
			if !accepted {
				r.resetReady()
				return change, nil
			}
			r.Members[index].Ready = true
			for _, member := range r.Members {
				if !member.Bot && !member.Ready {
					return change, nil
				}
			}
			r.State, r.Deadline = customMatchStarting, time.Now().Add(time.Minute).UnixMilli()
			allocate = r
		}
		return change, nil
	})
	if err != nil {
		return err
	}
	if msg.Type == "leave_custom_match" {
		c.customMatchGame, c.customMatchID = "", ""
		c.inCustomMatch.Store(false)
	}
	if readyDeadline > 0 {
		time.AfterFunc(time.Until(time.UnixMilli(readyDeadline)), func() {
			c.server.expireCustomMatchReady(msg.GameID, customMatchID, readyAttempt)
		})
	}
	if allocate != nil {
		go c.server.allocateCustomMatch(msg.GameID, *allocate)
	}
	return nil
}

func (s *Server) expireCustomMatchReady(game, customMatchID, attempt string) {
	ctx, cancel := opContext()
	defer cancel()
	err := s.changeCustomMatch(ctx, game, "", func(rooms *[]customMatch) (customMatchChange, error) {
		room := findCustomMatch(*rooms, customMatchID, "")
		if room == nil || room.State != customMatchReady || room.Attempt != attempt {
			return customMatchChange{}, nil
		}
		room.resetReady()
		return customMatchChange{room: room}, nil
	})
	if err != nil {
		s.logger.Warn("expire room ready failed")
	}
}

func (c *conn) disconnectCustomMatch() {
	game, customMatchID, session := c.customMatchGame, c.customMatchID, c.customMatchSession
	if game == "" {
		return
	}
	ctx, cancel := opContext()
	defer cancel()
	err := c.server.changeCustomMatch(ctx, game, "", func(rooms *[]customMatch) (customMatchChange, error) {
		room := findCustomMatch(*rooms, customMatchID, "")
		if room == nil {
			return customMatchChange{}, nil
		}
		index := slices.IndexFunc(room.Members, func(member customMatchMember) bool { return member.Session == session })
		if index < 0 {
			return customMatchChange{}, nil
		}
		return room.remove(index, "disconnected"), nil
	})
	if err != nil {
		c.server.logger.Warn("disconnect room member failed")
	}
}

const customMatchStartFailedMessage = "custom match could not be started"

// loadPlayerData kiểm tra trạng thái mọi người chơi thật và gắn user_data; players cùng
// thứ tự với members. rejected là mã lỗi của những người phải bị ngắt kết nối.
func (s *Server) loadPlayerData(ctx context.Context, gameCode string, members []customMatchMember, players []director.AllocatePlayer) (rejected map[string]string, err error) {
	if s.auth == nil {
		return nil, errors.New("player verification is not available")
	}
	var identities []auth.Identity
	var humans []int
	for i, member := range members {
		if !member.Bot {
			identities = append(identities, auth.Identity{UserID: member.ID, SessionID: member.AuthSession})
			humans = append(humans, i)
		}
	}
	rejected = map[string]string{}
	var errs []error
	for k, result := range s.auth.CheckStatuses(ctx, identities, gameCode) {
		member := members[humans[k]]
		if result.Err != nil {
			s.logger.Warn("check custom match player failed", "user_id", member.ID, "error_code", auth.ErrorCode(result.Err))
			if code, _ := rejectionCode(result.Err); disconnects(code) {
				rejected[member.ID] = code
			}
			errs = append(errs, result.Err)
			continue
		}
		players[humans[k]].UserData, players[humans[k]].DataVersion = result.UserData, result.DataVersion
	}
	return rejected, errors.Join(errs...)
}

func (s *Server) allocateCustomMatch(game string, room customMatch) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	players := make([]director.AllocatePlayer, 0, len(room.Members))
	tokens := make(map[string]string, len(room.Members))
	var allocation *director.Allocation
	var allocationErr error
	hasRoomMaster := false
	for _, member := range room.Members {
		token, err := ids.NewJoinToken()
		if err != nil {
			allocationErr = err
			break
		}
		player := director.AllocatePlayer{Team: member.Team, JoinToken: token, IsBot: member.Bot, IsRoomMaster: !member.Bot && member.ID == room.Host}
		if member.Bot {
			player.BotID = member.ID
		} else {
			player.PlayerID = member.ID
			player.UserData = member.UserData
			tokens[member.ID] = token
		}
		hasRoomMaster = hasRoomMaster || player.IsRoomMaster
		players = append(players, player)
	}
	if allocationErr == nil && !hasRoomMaster {
		allocationErr = errors.New("custom match roster has no human host")
	}
	var gameCode string
	var rejected map[string]string
	if allocationErr == nil && s.opts.AuthEnabled {
		if current, ok := s.cache.Game(game); ok {
			// Game không khai game_code thì dùng game_id, giống lúc xác thực.
			gameCode = cmp.Or(current.GameCode, current.GameID)
			rejected, allocationErr = s.loadPlayerData(ctx, gameCode, room.Members, players)
		} else {
			allocationErr = errors.New("game is not available")
		}
		if allocationErr != nil {
			s.logger.Warn("check custom match players failed", "custom_match_id", room.ID, "error", allocationErr.Error())
		}
	}
	if allocationErr == nil {
		allocation, allocationErr = s.opts.CustomMatchAllocator.AllocateCustomMatch(ctx, director.AllocateRequest{
			MatchID: room.Attempt, GameID: game, GameCode: gameCode, Mode: room.Mode.ModeID, Region: room.Region, Players: players,
		})
	}
	finalizeCtx, stop := opContext()
	defer stop()
	err := s.changeCustomMatch(finalizeCtx, game, "", func(rooms *[]customMatch) (customMatchChange, error) {
		current := findCustomMatch(*rooms, room.ID, "")
		if current == nil || current.Attempt != room.Attempt || current.State != customMatchStarting {
			return customMatchChange{}, nil
		}
		change := customMatchChange{room: current}
		if allocation == nil {
			reason := "CUSTOM_MATCH_ALLOCATION_FAILED"
			if errors.Is(allocationErr, director.ErrCustomMatchAllocationUnknown) {
				reason = "CUSTOM_MATCH_ALLOCATION_UNKNOWN"
				current.State = customMatchClosed
				change.release = current.Members
			} else {
				current.resetReady()
				for i := len(current.Members) - 1; i >= 0; i-- {
					if code := rejected[current.Members[i].ID]; code != "" {
						removed := current.remove(i, strings.ToLower(code))
						change.events = append(change.events, removed.events...)
						change.release = append(change.release, removed.release...)
					}
				}
			}
			for _, m := range current.Members {
				if !m.Bot {
					change.events = append(change.events, customMatchEvent{m.Session, map[string]any{"type": "custom_match_start_failed", "custom_match_id": room.ID, "error_code": reason, "error_message": customMatchStartFailedMessage}})
				}
			}
			return change, nil
		}
		// Phòng được giữ tới khi Game Server báo kết thúc trận.
		current.resetReady()
		current.State, current.MatchID = customMatchInMatch, room.Attempt
		current.ExpiresAt, current.ReturnBy = 0, 0
		for i := range current.Members {
			current.Members[i].Away = !current.Members[i].Bot
		}
		var expiresAt *int64
		if allocation.TokenTTLSeconds != nil {
			expires := allocation.AcceptedAt.Unix() + *allocation.TokenTTLSeconds
			expiresAt = &expires
		}
		roster := make([]map[string]any, 0, len(room.Members))
		for _, member := range room.Members {
			roster = append(roster, map[string]any{"user_id": member.ID, "team": member.Team, "is_bot": member.Bot})
		}
		for _, m := range current.Members {
			if m.Bot {
				continue
			}
			change.events = append(change.events, customMatchEvent{m.Session, map[string]any{
				"type": "match_found", "custom_match_id": room.ID, "match_id": room.Attempt, "game_id": game, "mode": room.Mode.ModeID,
				"region": room.Region, "server_id": allocation.Server.ServerID, "server_host": allocation.Host,
				"server_port": allocation.Port, "join_token": tokens[m.ID], "team": m.Team, "expires_at": expiresAt, "players": roster,
			}})
		}
		return change, nil
	})
	if err != nil {
		s.logger.Warn("finalize room allocation failed")
	}
}
