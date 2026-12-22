package frontend

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/director"
	"github.com/KemNetServices/game_matchmaking_server/internal/ids"
)

func (c *conn) updateRoom(ctx context.Context, msg ClientMessage, fields map[string]json.RawMessage, user string) error {
	roomID := roomString(fields, "room_id")
	if roomID == "" || roomID != c.roomID || msg.GameID != c.roomGame {
		return roomError("ROOM_UNAVAILABLE")
	}
	target := roomString(fields, "member_id")
	var team int
	var err error
	if msg.Type == "change_room_team" || msg.Type == "add_room_bot" {
		team, err = roomInt(fields, "team", 0)
		if err != nil || (team == 0 && msg.Type == "change_room_team") {
			return roomError("INVALID_PAYLOAD")
		}
	}
	var generated string
	switch msg.Type {
	case "start_room", "add_room_bot":
		generated, err = ids.NewMatchID()
	case "rotate_room_code":
		generated, err = ids.NewJoinToken()
	}
	if err != nil {
		return err
	}
	var allocate *customRoom
	var readyDeadline int64
	var readyAttempt string

	err = c.server.changeRoom(ctx, msg.GameID, "", func(rooms *[]customRoom) (roomChange, error) {
		allocate, readyDeadline = nil, 0
		r := findRoom(*rooms, roomID, "")
		if r == nil {
			return roomChange{}, roomError("ROOM_UNAVAILABLE")
		}
		index := slices.IndexFunc(r.Members, func(m roomMember) bool { return m.ID == user && m.Session == c.roomSession })
		if index < 0 {
			return roomChange{}, roomError("ROOM_UNAVAILABLE")
		}
		switch msg.Type {
		case "leave_room", "change_room_team", "room_ready":
		default:
			if r.Host != user {
				return roomChange{}, roomError("ROOM_HOST_REQUIRED")
			}
		}
		if r.State == roomStarting {
			return roomChange{}, roomError("ROOM_BUSY")
		}
		if r.State == roomReady && time.Now().UnixMilli() >= r.Deadline {
			r.resetReady()
			if msg.Type == "room_ready" {
				return roomChange{room: r}, nil
			}
		}
		if r.State == roomReady && msg.Type != "room_ready" && msg.Type != "leave_room" && msg.Type != "kick_room_member" {
			return roomChange{}, roomError("ROOM_BUSY")
		}

		change := roomChange{room: r}
		switch msg.Type {
		case "leave_room":
			return r.remove(index, "left"), nil
		case "kick_room_member", "remove_room_bot":
			n := slices.IndexFunc(r.Members, func(m roomMember) bool {
				return m.ID == target && (m.Bot == (msg.Type == "remove_room_bot"))
			})
			if n < 0 || n == index {
				return roomChange{}, roomError("INVALID_ROOM_MEMBER")
			}
			if !r.Members[n].Bot {
				r.Kicked[target] = true
			}
			return r.remove(n, "kicked"), nil
		case "rotate_room_code":
			if findRoom(*rooms, "", generated) != nil {
				return roomChange{}, roomError("ROOM_BUSY")
			}
			r.Code = generated
			change.events = append(change.events, r.codeEvent(c.roomSession))
		case "add_room_bot", "change_room_team", "start_room":
			rules, err := r.Mode.RoomRules()
			if err != nil {
				return roomChange{}, err
			}
			switch msg.Type {
			case "add_room_bot":
				if !rules.AllowBots {
					return roomChange{}, roomError("ROOM_BOTS_DISABLED")
				}
				selected := r.availableTeam(rules, team)
				if selected == 0 {
					return roomChange{}, roomError("ROOM_TEAM_UNAVAILABLE")
				}
				r.Members = append(r.Members, roomMember{ID: "bot_" + generated, Bot: true, Team: selected})
			case "change_room_team":
				if team == r.Members[index].Team {
					return roomChange{}, nil
				}
				if r.availableTeam(rules, team) == 0 {
					return roomChange{}, roomError("ROOM_TEAM_UNAVAILABLE")
				}
				r.Members[index].Team = team
			case "start_room":
				if c.server.opts.RoomAllocator == nil {
					return roomChange{}, roomError("ROOM_ALLOCATION_UNAVAILABLE")
				}
				if !rules.ValidateStart(r.counts(rules)) {
					return roomChange{}, roomError("ROOM_START_CONDITIONS_NOT_MET")
				}
				r.Attempt = generated
				if r.Mode.ReadyCheckEnabled {
					r.State = roomReady
					r.Deadline = time.Now().Add(time.Duration(r.Mode.ReadyCheckTimeoutSec) * time.Second).UnixMilli()
					readyDeadline, readyAttempt = r.Deadline, r.Attempt
				} else {
					r.State, r.Deadline = roomStarting, time.Now().Add(time.Minute).UnixMilli()
					allocate = r
				}
			}
		case "room_ready":
			if r.State != roomReady || r.Attempt != roomString(fields, "ready_id") {
				return roomChange{}, roomError("ROOM_READY_EXPIRED")
			}
			accepted, err := roomBool(fields, "ready", false)
			if err != nil || len(fields["ready"]) == 0 {
				return roomChange{}, roomError("INVALID_PAYLOAD")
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
			r.State, r.Deadline = roomStarting, time.Now().Add(time.Minute).UnixMilli()
			allocate = r
		}
		return change, nil
	})
	if err != nil {
		return err
	}
	if msg.Type == "leave_room" {
		c.roomGame, c.roomID = "", ""
		c.inRoom.Store(false)
	}
	if readyDeadline > 0 {
		time.AfterFunc(time.Until(time.UnixMilli(readyDeadline)), func() {
			c.server.expireRoomReady(msg.GameID, roomID, readyAttempt)
		})
	}
	if allocate != nil {
		go c.server.allocateRoom(msg.GameID, *allocate)
	}
	return nil
}

func (s *Server) expireRoomReady(game, roomID, attempt string) {
	ctx, cancel := opContext()
	defer cancel()
	err := s.changeRoom(ctx, game, "", func(rooms *[]customRoom) (roomChange, error) {
		room := findRoom(*rooms, roomID, "")
		if room == nil || room.State != roomReady || room.Attempt != attempt {
			return roomChange{}, nil
		}
		room.resetReady()
		return roomChange{room: room}, nil
	})
	if err != nil {
		s.logger.Warn("expire room ready failed")
	}
}

func (c *conn) disconnectRoom() {
	game, roomID, session := c.roomGame, c.roomID, c.roomSession
	if game == "" {
		return
	}
	ctx, cancel := opContext()
	defer cancel()
	err := c.server.changeRoom(ctx, game, "", func(rooms *[]customRoom) (roomChange, error) {
		room := findRoom(*rooms, roomID, "")
		if room == nil {
			return roomChange{}, nil
		}
		index := slices.IndexFunc(room.Members, func(member roomMember) bool { return member.Session == session })
		if index < 0 {
			return roomChange{}, nil
		}
		return room.remove(index, "disconnected"), nil
	})
	if err != nil {
		c.server.logger.Warn("disconnect room member failed")
	}
}

func (s *Server) allocateRoom(game string, room customRoom) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	players := make([]director.AllocatePlayer, 0, len(room.Members))
	tokens := make(map[string]string, len(room.Members))
	var allocation *director.Allocation
	var allocationErr error
	for _, member := range room.Members {
		token, err := ids.NewJoinToken()
		if err != nil {
			allocationErr = err
			break
		}
		player := director.AllocatePlayer{Team: member.Team, JoinToken: token, IsBot: member.Bot, IsRoomMaster: member.ID == room.Host}
		if member.Bot {
			player.BotID = member.ID
		} else {
			player.PlayerID = member.ID
			tokens[member.ID] = token
		}
		players = append(players, player)
	}
	if allocationErr == nil {
		allocation, allocationErr = s.opts.RoomAllocator.AllocateRoom(ctx, director.AllocateRequest{
			MatchID: room.Attempt, GameID: game, Mode: room.Mode.ModeID, Region: room.Region, Players: players,
		})
	}
	finalizeCtx, stop := opContext()
	defer stop()
	err := s.changeRoom(finalizeCtx, game, "", func(rooms *[]customRoom) (roomChange, error) {
		current := findRoom(*rooms, room.ID, "")
		if current == nil || current.Attempt != room.Attempt || current.State != roomStarting {
			return roomChange{}, nil
		}
		change := roomChange{room: current}
		if allocation == nil {
			reason := "ROOM_ALLOCATION_FAILED"
			if errors.Is(allocationErr, director.ErrRoomAllocationUnknown) {
				reason = "ROOM_ALLOCATION_UNKNOWN"
				current.State = roomClosed
				change.release = current.Members
			} else {
				current.resetReady()
			}
			for _, m := range current.Members {
				if !m.Bot {
					change.events = append(change.events, roomEvent{m.Session, map[string]any{"type": "room_start_failed", "room_id": room.ID, "code": reason}})
				}
			}
			return change, nil
		}
		current.State = roomClosed
		change.release = current.Members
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
			change.events = append(change.events, roomEvent{m.Session, map[string]any{
				"type": "match_found", "room_id": room.ID, "match_id": room.Attempt, "game_id": game, "mode": room.Mode.ModeID,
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
