package frontend

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/director"
	"github.com/KemNetServices/game_matchmaking_server/internal/games"
	"github.com/KemNetServices/game_matchmaking_server/internal/ids"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/redis/go-redis/v9"
)

type RoomAllocator interface {
	AllocateRoom(context.Context, director.AllocateRequest) (*director.Allocation, error)
}

type roomMember struct {
	ID      string `json:"member_id"`
	Team    int    `json:"team"`
	Bot     bool   `json:"is_bot"`
	Session string `json:"session,omitempty"`
	Ready   bool   `json:"ready"`
}

type customRoom struct {
	ID       string          `json:"room_id"`
	Mode     games.Mode      `json:"mode"`
	Region   string          `json:"region"`
	Public   bool            `json:"public"`
	Code     string          `json:"code"`
	Host     string          `json:"host_id"`
	Members  []roomMember    `json:"members"`
	Kicked   map[string]bool `json:"kicked"`
	State    string          `json:"state"`
	Attempt  string          `json:"ready_id,omitempty"`
	Deadline int64           `json:"ready_deadline,omitempty"`
}

type roomEvent struct {
	session string
	payload any
}

type roomChange struct {
	room    *customRoom
	events  []roomEvent
	claim   *roomMember
	release []roomMember
}

type roomError string

func (e roomError) Error() string { return string(e) }

const (
	roomWaiting  = "waiting"
	roomReady    = "ready"
	roomStarting = "starting"
	roomClosed   = "closed"
)

func roomKey(game string) string           { return "mm:custom_rooms:" + game }
func roomChannel(session string) string    { return "mm:custom_room_events:" + session }
func roomSessionKey(session string) string { return "mm:custom_room_session:" + session }

const roomSessionTTL = 45 * time.Second
const releaseRoomLock = `
if redis.call("GET", KEYS[1]) == ARGV[1] then
 return redis.call("DEL", KEYS[1])
end
return 0
`

func readRooms(ctx context.Context, client redis.Cmdable, game string) ([]customRoom, error) {
	value, err := client.Get(ctx, roomKey(game)).Bytes()
	if errors.Is(err, redis.Nil) {
		return []customRoom{}, nil
	}
	if err != nil {
		return nil, err
	}
	var rooms []customRoom
	if err := json.Unmarshal(value, &rooms); err != nil {
		return nil, err
	}
	return rooms, nil
}

// The room and the queue lock are committed together. Pub/Sub messages are emitted
// in the same transaction so clients on separate frontend instances see the same order.
func (s *Server) changeRoom(ctx context.Context, game, claimUser string, mutate func(*[]customRoom) (roomChange, error)) error {
	client := s.redis.Client()
	keys := []string{roomKey(game)}
	if claimUser != "" {
		keys = append(keys, redisstore.KeyUserTicket(game, claimUser))
	}
	for attempt := 0; attempt < 12; attempt++ {
		err := client.Watch(ctx, func(tx *redis.Tx) error {
			rooms, err := readRooms(ctx, tx, game)
			if err != nil {
				return err
			}
			change, err := mutate(&rooms)
			if err != nil || change.room == nil {
				return err
			}
			if change.claim != nil {
				if change.claim.ID != claimUser {
					return errors.New("room claim mismatch")
				}
				count, err := tx.Exists(ctx, keys[1]).Result()
				if err != nil {
					return err
				}
				if count != 0 {
					return roomError("ALREADY_WAITING")
				}
			}
			room := change.room
			if room.State == roomClosed {
				closed := *room
				room = &closed
				rooms = slices.DeleteFunc(rooms, func(r customRoom) bool { return r.ID == closed.ID })
			}
			encoded, err := json.Marshal(rooms)
			if err != nil {
				return err
			}
			var events []roomEvent
			if room.State != roomClosed {
				members := slices.Clone(room.Members)
				for i := range members {
					members[i].Session = ""
				}
				event := map[string]any{"type": "room_updated", "game_id": game, "room_id": room.ID,
					"mode": room.Mode.ModeID, "region": room.Region, "public": room.Public, "host_id": room.Host,
					"state": room.State, "members": members, "ready_id": room.Attempt, "ready_deadline": room.Deadline}
				for _, member := range room.Members {
					if !member.Bot {
						events = append(events, roomEvent{member.Session, event})
					}
				}
			}
			events = append(events, change.events...)
			_, err = tx.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
				pipe.Set(ctx, keys[0], encoded, 0)
				if change.claim != nil {
					pipe.Set(ctx, keys[1], "room:"+room.ID, 0)
				}
				for _, member := range change.release {
					if !member.Bot {
						pipe.Eval(ctx, releaseRoomLock, []string{redisstore.KeyUserTicket(game, member.ID)}, "room:"+room.ID)
					}
				}
				for _, event := range events {
					data, err := json.Marshal(event.payload)
					if err != nil {
						return err
					}
					pipe.Publish(ctx, roomChannel(event.session), data)
				}
				return nil
			})
			return err
		}, keys...)
		if !errors.Is(err, redis.TxFailedErr) {
			return err
		}
	}
	return roomError("ROOM_BUSY")
}

func findRoom(rooms []customRoom, roomID, code string) *customRoom {
	for i := range rooms {
		if (roomID != "" && rooms[i].ID == roomID) || (code != "" && rooms[i].Code == code) {
			return &rooms[i]
		}
	}
	return nil
}

func (r *customRoom) counts(rules games.RoomRules) []int {
	counts := make([]int, rules.TeamCount)
	for _, member := range r.Members {
		counts[member.Team-1]++
	}
	return counts
}

func (r *customRoom) availableTeam(rules games.RoomRules, requested int) int {
	counts := r.counts(rules)
	if requested > 0 {
		if requested <= len(counts) && counts[requested-1] < rules.PlayersPerTeam {
			return requested
		}
		return 0
	}
	team := 0
	smallest := rules.PlayersPerTeam
	for i, count := range counts {
		if count < smallest {
			team, smallest = i+1, count
		}
	}
	return team
}

func (r *customRoom) resetReady() {
	r.State, r.Attempt, r.Deadline = roomWaiting, "", 0
	for i := range r.Members {
		r.Members[i].Ready = false
	}
}

func (r *customRoom) remove(index int, reason string) roomChange {
	member := r.Members[index]
	r.Members = slices.Delete(r.Members, index, index+1)
	if r.State == roomReady {
		r.resetReady()
	}
	var events []roomEvent
	if !member.Bot {
		events = append(events, roomEvent{member.Session, map[string]any{"type": "room_left", "room_id": r.ID, "reason": reason}})
	}
	if r.Host == member.ID {
		r.Host = ""
		for _, next := range r.Members {
			if !next.Bot {
				r.Host = next.ID
				break
			}
		}
		if r.Host == "" {
			r.State = roomClosed
		} else {
			for _, next := range r.Members {
				if next.ID == r.Host {
					events = append(events, r.codeEvent(next.Session))
					break
				}
			}
		}
	}
	return roomChange{room: r, events: events, release: []roomMember{member}}
}

func (r *customRoom) codeEvent(session string) roomEvent {
	return roomEvent{session, map[string]any{"type": "room_invite", "room_id": r.ID, "invite_code": r.Code}}
}

func (c *conn) roomReply(v any) {
	if err := c.writeJSON(v); err != nil {
		c.cancel()
	}
}

func (c *conn) roomFailure(err error) {
	var rejected roomError
	if errors.As(err, &rejected) {
		c.sendError(string(rejected), strings.ToLower(strings.ReplaceAll(string(rejected), "_", " ")), nil)
		return
	}
	c.server.logger.Warn("room operation failed")
	c.sendError(CodeInternalError, "internal server error", nil)
}

func (c *conn) subscribeRooms(ctx context.Context) error {
	if c.roomSub != nil {
		return nil
	}
	session, err := ids.NewTicketID()
	if err != nil {
		return err
	}
	sub := c.server.redis.Client().Subscribe(ctx, roomChannel(session))
	if _, err := sub.Receive(ctx); err != nil {
		if closeErr := sub.Close(); closeErr != nil {
			c.server.logger.Warn("close room subscription failed")
		}
		return err
	}
	if err := c.server.redis.Client().Set(ctx, roomSessionKey(session), "1", roomSessionTTL).Err(); err != nil {
		if closeErr := sub.Close(); closeErr != nil {
			c.server.logger.Warn("close room subscription failed")
		}
		return err
	}
	c.roomSession, c.roomSub = session, sub
	go func() {
		defer func() {
			if err := sub.Close(); err != nil {
				c.server.logger.Debug("close room subscription failed")
			}
		}()
		ch := sub.Channel()
		ticker := time.NewTicker(roomSessionTTL / 3)
		defer ticker.Stop()
		for {
			select {
			case <-c.ctx.Done():
				return
			case <-ticker.C:
				leaseCtx, cancel := context.WithTimeout(c.ctx, 5*time.Second)
				renewed, err := c.server.redis.Client().Expire(leaseCtx, roomSessionKey(session), roomSessionTTL).Result()
				cancel()
				if err != nil || !renewed {
					c.cancel()
					return
				}
			case msg, ok := <-ch:
				if !ok {
					c.cancel()
					return
				}
				var event struct {
					Type string `json:"type"`
					Code string `json:"code"`
				}
				if err := json.Unmarshal([]byte(msg.Payload), &event); err != nil {
					c.server.logger.Warn("invalid room event")
					continue
				}
				if event.Type == "room_left" || event.Type == "match_found" || (event.Type == "room_start_failed" && event.Code == "ROOM_ALLOCATION_UNKNOWN") {
					c.inRoom.Store(false)
					c.touchActivity()
				}
				if err := c.writeRaw([]byte(msg.Payload)); err != nil {
					c.cancel()
					return
				}
			}
		}
	}()
	return nil
}

func (c *conn) handleRoom(msg ClientMessage, fields map[string]json.RawMessage) {
	if !fieldsAreStrings(fields, "game_id", "token", "mode", "region", "room_id", "invite_code", "member_id", "ready_id") ||
		strings.TrimSpace(msg.GameID) == "" || len(msg.GameID) > 128 {
		c.roomFailure(roomError("INVALID_PAYLOAD"))
		return
	}
	c.touchActivity()
	ctx, cancel := opContext()
	defer cancel()
	s := c.server
	_, allowed, err := s.redis.RateLimit(ctx, redisstore.KeyRateLimitWSIP(c.ip, time.Now().Unix()), s.opts.RateLimitIPPerMin)
	if err != nil {
		c.roomFailure(err)
		return
	}
	if !allowed {
		c.roomFailure(roomError("RATE_LIMITED"))
		return
	}
	game, ok := s.cache.Game(msg.GameID)
	if !ok {
		c.roomFailure(roomError("GAME_NOT_FOUND"))
		return
	}
	entry := msg.Type == "list_rooms" || msg.Type == "create_room" || msg.Type == "join_room"
	if (entry || msg.Type == "start_room" || msg.Type == "room_ready") && (game.Status != "enabled" || !game.RoomsEnabled) {
		c.roomFailure(roomError("ROOMS_DISABLED"))
		return
	}
	user := c.userID
	if s.opts.AuthEnabled {
		token := c.accessToken
		if token == "" {
			token = msg.Token
		}
		if token == "" || s.auth == nil {
			c.roomFailure(roomError("INVALID_TOKEN"))
			return
		}
		info, err := s.auth.VerifyPlayer(ctx, token, game.GameCode)
		if err != nil {
			c.sendAuthError(err)
			return
		}
		if info.UserID == "" {
			c.roomFailure(errors.New("missing verified room identity"))
			return
		}
		user = info.UserID
		c.accessToken, c.userID = token, user
		c.authenticated.Store(true)
	}
	_, allowed, err = s.redis.RateLimit(ctx, redisstore.KeyRateLimitWSUser(user, time.Now().Unix()), s.opts.RateLimitUserPerMin)
	if err != nil {
		c.roomFailure(err)
		return
	}
	if !allowed {
		c.roomFailure(roomError("RATE_LIMITED"))
		return
	}

	switch msg.Type {
	case "list_rooms":
		err = c.listRooms(ctx, msg.GameID, fields)
	case "create_room", "join_room":
		err = c.enterRoom(ctx, msg, fields, game.RoomModes, user)
	default:
		err = c.updateRoom(ctx, msg, fields, user)
	}
	if err != nil {
		c.roomFailure(err)
	}
}

func roomString(fields map[string]json.RawMessage, name string) string {
	value, _, _ := stringField(fields, name)
	return value
}

func roomInt(fields map[string]json.RawMessage, name string, fallback int) (int, error) {
	raw, present := fields[name]
	if !present {
		return fallback, nil
	}
	n, err := strconv.Atoi(string(raw))
	if err != nil || n < 1 {
		return 0, roomError("INVALID_PAYLOAD")
	}
	return n, nil
}

func roomBool(fields map[string]json.RawMessage, name string, fallback bool) (bool, error) {
	switch string(fields[name]) {
	case "":
		return fallback, nil
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, roomError("INVALID_PAYLOAD")
	}
}

func (c *conn) listRooms(ctx context.Context, game string, fields map[string]json.RawMessage) error {
	page, err := roomInt(fields, "page", 1)
	if err != nil {
		return err
	}
	size, err := roomInt(fields, "page_size", 20)
	if err != nil || size > 100 || page > 1000000 {
		return roomError("INVALID_PAYLOAD")
	}
	rooms, err := readRooms(ctx, c.server.redis.Client(), game)
	if err != nil {
		return err
	}
	items := make([]map[string]any, 0, size)
	total := 0
	for _, room := range rooms {
		if !room.Public || room.State != roomWaiting {
			continue
		}
		if total >= (page-1)*size && len(items) < size {
			rules, err := room.Mode.RoomRules()
			if err != nil {
				return err
			}
			items = append(items, map[string]any{"room_id": room.ID, "mode": room.Mode.ModeID, "region": room.Region,
				"member_count": len(room.Members), "capacity": rules.TeamCount * rules.PlayersPerTeam})
		}
		total++
	}
	c.roomReply(map[string]any{"type": "room_list", "game_id": game, "page": page, "page_size": size, "total": total, "items": items})
	return nil
}

func (c *conn) enterRoom(ctx context.Context, msg ClientMessage, fields map[string]json.RawMessage, rawModes json.RawMessage, user string) error {
	if err := c.subscribeRooms(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	busy := c.ticket != nil && !c.ticket.ended
	c.mu.Unlock()
	if busy {
		return roomError("ALREADY_WAITING")
	}
	if c.roomGame != "" {
		previous, err := readRooms(ctx, c.server.redis.Client(), c.roomGame)
		if err != nil {
			return err
		}
		if r := findRoom(previous, c.roomID, ""); r != nil {
			for _, m := range r.Members {
				if m.Session == c.roomSession {
					return roomError("ALREADY_WAITING")
				}
			}
		}
	}
	var roomID, code string
	var mode games.Mode
	var public bool
	var err error
	create := msg.Type == "create_room"
	region := msg.Region
	if create {
		if region == "" {
			region = c.server.opts.DefaultRegion
		}
		if !regionPattern.MatchString(region) {
			return roomError("INVALID_PAYLOAD")
		}
		modes, err := games.ParseRoomModes(rawModes)
		if err != nil {
			return err
		}
		for _, candidate := range modes {
			if candidate.ModeID == msg.Mode && candidate.Enabled {
				mode = candidate
				break
			}
		}
		if mode.ModeID == "" {
			return roomError("INVALID_MODE")
		}
		if roomID, err = ids.NewMatchID(); err != nil {
			return err
		}
		if code, err = ids.NewJoinToken(); err != nil {
			return err
		}
		if public, err = roomBool(fields, "public", false); err != nil {
			return err
		}
	} else {
		roomID, code = roomString(fields, "room_id"), roomString(fields, "invite_code")
		if (roomID == "") == (code == "") || len(code) > 128 || len(roomID) > 128 {
			return roomError("INVALID_PAYLOAD")
		}
	}
	var joinedID string
	err = c.server.changeRoom(ctx, msg.GameID, user, func(rooms *[]customRoom) (roomChange, error) {
		r := findRoom(*rooms, roomID, code)
		if create {
			if r != nil {
				return roomChange{}, roomError("ROOM_BUSY")
			}
			*rooms = append(*rooms, customRoom{ID: roomID, Mode: mode, Region: region, Public: public, Code: code,
				Host: user, Kicked: map[string]bool{}, State: roomWaiting})
			r = &(*rooms)[len(*rooms)-1]
		} else if r == nil || (code == "" && (!r.Public || r.Kicked[user])) {
			return roomChange{}, roomError("ROOM_UNAVAILABLE")
		}
		if r.State != roomWaiting {
			return roomChange{}, roomError("ROOM_BUSY")
		}
		rules, err := r.Mode.RoomRules()
		if err != nil {
			return roomChange{}, err
		}
		team := r.availableTeam(rules, 0)
		if team == 0 {
			return roomChange{}, roomError("ROOM_FULL")
		}
		member := roomMember{ID: user, Team: team, Session: c.roomSession}
		r.Members = append(r.Members, member)
		joinedID = r.ID
		change := roomChange{room: r, claim: &member}
		if create {
			change.events = append(change.events, r.codeEvent(member.Session))
		}
		return change, nil
	})
	if err == nil {
		c.roomGame, c.roomID = msg.GameID, joinedID
		c.inRoom.Store(true)
	}
	return err
}
