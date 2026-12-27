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

type CustomMatchAllocator interface {
	AllocateCustomMatch(context.Context, director.AllocateRequest) (*director.Allocation, error)
}

type customMatchMember struct {
	ID      string `json:"member_id"`
	Team    int    `json:"team"`
	Bot     bool   `json:"is_bot"`
	Session string `json:"session,omitempty"`
	Ready   bool   `json:"ready"`
	// Away là người chưa quay lại phòng sau trận.
	Away bool `json:"away"`
	// AccessToken dùng để đọc user_data lúc cấp trận; không gửi cho client, không ghi log.
	AccessToken string `json:"access_token,omitempty"`
	// UserData do người chơi gửi khi không xác thực; chỉ đi vào Accept.
	UserData json.RawMessage `json:"user_data,omitempty"`
}

type customMatch struct {
	ID       string              `json:"custom_match_id"`
	Mode     games.Mode          `json:"mode"`
	Region   string              `json:"region"`
	Public   bool                `json:"public"`
	Code     string              `json:"code"`
	Host     string              `json:"host_id"`
	Members  []customMatchMember `json:"members"`
	Kicked   map[string]bool     `json:"kicked"`
	State    string              `json:"state"`
	Attempt  string              `json:"ready_id,omitempty"`
	Deadline int64               `json:"ready_deadline,omitempty"`
	MatchID  string              `json:"match_id,omitempty"`
	// ExpiresAt là hạn bắt đầu trận, ReturnBy là hạn quay lại phòng (unix ms, 0 là không giới hạn).
	ExpiresAt int64 `json:"expires_at,omitempty"`
	ReturnBy  int64 `json:"return_by,omitempty"`
	// Remaining là thời hạn còn lại (ms) khi đang xác nhận hoặc cấp trận.
	Remaining int64 `json:"remaining,omitempty"`
}

type customMatchEvent struct {
	session string
	payload any
}

type customMatchChange struct {
	room    *customMatch
	events  []customMatchEvent
	claim   *customMatchMember
	release []customMatchMember
}

type customMatchError string

func (e customMatchError) Error() string { return string(e) }

const (
	customMatchWaiting  = "waiting"
	customMatchReady    = "ready"
	customMatchStarting = "starting"
	customMatchClosed   = "closed"
	customMatchInMatch  = "in_match"
)

func customMatchKey(game string) string           { return "mm:custom_rooms:" + game }
func customMatchChannel(session string) string    { return "mm:custom_room_events:" + session }
func customMatchSessionKey(session string) string { return "mm:custom_room_session:" + session }

const customMatchSessionTTL = 45 * time.Second
const releaseCustomMatchLock = `
if redis.call("GET", KEYS[1]) == ARGV[1] then
 return redis.call("DEL", KEYS[1])
end
return 0
`

func readCustomMatches(ctx context.Context, client redis.Cmdable, game string) ([]customMatch, error) {
	value, err := client.Get(ctx, customMatchKey(game)).Bytes()
	if errors.Is(err, redis.Nil) {
		return []customMatch{}, nil
	}
	if err != nil {
		return nil, err
	}
	var rooms []customMatch
	if err := json.Unmarshal(value, &rooms); err != nil {
		return nil, err
	}
	return rooms, nil
}

// The room and the queue lock are committed together. Pub/Sub messages are emitted
// in the same transaction so clients on separate frontend instances see the same order.
func (s *Server) changeCustomMatch(ctx context.Context, game, claimUser string, mutate func(*[]customMatch) (customMatchChange, error)) error {
	client := s.redis.Client()
	keys := []string{customMatchKey(game)}
	if claimUser != "" {
		keys = append(keys, redisstore.KeyUserTicket(game, claimUser))
	}
	for attempt := 0; attempt < 12; attempt++ {
		err := client.Watch(ctx, func(tx *redis.Tx) error {
			rooms, err := readCustomMatches(ctx, tx, game)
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
					return customMatchError("ALREADY_WAITING")
				}
			}
			room := change.room
			if room.State == customMatchClosed {
				closed := *room
				room = &closed
				rooms = slices.DeleteFunc(rooms, func(r customMatch) bool { return r.ID == closed.ID })
			}
			encoded, err := json.Marshal(rooms)
			if err != nil {
				return err
			}
			var events []customMatchEvent
			if room.State != customMatchClosed {
				members := slices.Clone(room.Members)
				for i := range members {
					members[i].Session = ""
					members[i].AccessToken = ""
					members[i].UserData = nil
				}
				event := map[string]any{"type": "custom_match_updated", "game_id": game, "custom_match_id": room.ID,
					"mode": room.Mode.ModeID, "region": room.Region, "public": room.Public, "host_id": room.Host,
					"state": room.State, "members": members, "ready_id": room.Attempt, "ready_deadline": room.Deadline,
					"expires_at": room.ExpiresAt, "return_by": room.ReturnBy}
				for _, member := range room.Members {
					if !member.Bot {
						events = append(events, customMatchEvent{member.Session, event})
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
						pipe.Eval(ctx, releaseCustomMatchLock, []string{redisstore.KeyUserTicket(game, member.ID)}, "room:"+room.ID)
					}
				}
				for _, event := range events {
					data, err := json.Marshal(event.payload)
					if err != nil {
						return err
					}
					pipe.Publish(ctx, customMatchChannel(event.session), data)
				}
				return nil
			})
			return err
		}, keys...)
		if !errors.Is(err, redis.TxFailedErr) {
			return err
		}
	}
	return customMatchError("CUSTOM_MATCH_BUSY")
}

func findCustomMatch(rooms []customMatch, customMatchID, code string) *customMatch {
	for i := range rooms {
		if (customMatchID != "" && rooms[i].ID == customMatchID) || (code != "" && rooms[i].Code == code) {
			return &rooms[i]
		}
	}
	return nil
}

func (r *customMatch) counts(rules games.CustomMatchRules) []int {
	counts := make([]int, rules.TeamCount)
	for _, member := range r.Members {
		counts[member.Team-1]++
	}
	return counts
}

func (r *customMatch) availableTeam(rules games.CustomMatchRules, requested int) int {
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

// pauseExpiry dừng thời hạn trong lúc xác nhận và cấp trận.
func (r *customMatch) pauseExpiry() {
	if r.ExpiresAt > 0 {
		r.Remaining = max(r.ExpiresAt-time.Now().UnixMilli(), 1)
		r.ExpiresAt = 0
	}
}

func (r *customMatch) resetReady() {
	if r.Remaining > 0 {
		r.ExpiresAt, r.Remaining = time.Now().UnixMilli()+r.Remaining, 0
	}
	r.State, r.Attempt, r.Deadline = customMatchWaiting, "", 0
	for i := range r.Members {
		r.Members[i].Ready = false
	}
}

// deadlineAfter trả về thời điểm unix ms sau timeout, hoặc 0 khi không giới hạn.
func deadlineAfter(timeout time.Duration) int64 {
	if timeout <= 0 {
		return 0
	}
	return time.Now().Add(timeout).UnixMilli()
}

func passed(deadline, now int64) bool { return deadline > 0 && deadline <= now }

func (r *customMatch) anyoneAway() bool {
	return slices.ContainsFunc(r.Members, func(m customMatchMember) bool { return m.Away })
}

// endMatch mở lại phòng khi Game Server đã báo kết thúc trận.
func (r *customMatch) endMatch(startTimeout, returnTimeout time.Duration) {
	r.resetReady()
	r.MatchID = ""
	r.ExpiresAt, r.ReturnBy = deadlineAfter(startTimeout), 0
	// Người đã quay lại trong lúc trận còn diễn ra không cần xác nhận lại.
	if r.anyoneAway() {
		r.ReturnBy = deadlineAfter(returnTimeout)
	}
}

// finishCustomMatch gọi endMatch nếu trận của phòng không còn diễn ra.
func (s *Server) finishCustomMatch(ctx context.Context, r *customMatch) error {
	if r.State != customMatchInMatch {
		return nil
	}
	active, err := s.redis.MatchActive(ctx, r.MatchID)
	if err != nil || active {
		return err
	}
	r.endMatch(s.opts.CustomMatchStartTimeout, s.opts.MatchReturnTimeout)
	return nil
}

func (r *customMatch) remove(index int, reason string) customMatchChange {
	member := r.Members[index]
	r.Members = slices.Delete(r.Members, index, index+1)
	if !r.anyoneAway() {
		r.ReturnBy = 0
	}
	if r.State == customMatchReady {
		r.resetReady()
	}
	var events []customMatchEvent
	if !member.Bot {
		events = append(events, customMatchEvent{member.Session, map[string]any{"type": "custom_match_left", "custom_match_id": r.ID, "reason": reason}})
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
			r.State = customMatchClosed
		} else {
			for _, next := range r.Members {
				if next.ID == r.Host {
					events = append(events, r.codeEvent(next.Session))
					break
				}
			}
		}
	}
	return customMatchChange{room: r, events: events, release: []customMatchMember{member}}
}

func (r *customMatch) codeEvent(session string) customMatchEvent {
	return customMatchEvent{session, map[string]any{"type": "custom_match_invite", "custom_match_id": r.ID, "invite_code": r.Code}}
}

// customMatchReply trả dữ liệu trong response của lệnh hiện tại.
func (c *conn) customMatchReply(data any) {
	if err := c.respond(responseMessage{Success: true, Data: data}); err != nil {
		c.cancel()
	}
}

func (c *conn) customMatchFailure(err error) {
	var rejected customMatchError
	if errors.As(err, &rejected) {
		c.sendError(string(rejected), strings.ToLower(strings.ReplaceAll(string(rejected), "_", " ")))
		return
	}
	c.server.logger.Warn("room operation failed")
	c.sendError(CodeInternalError, "internal server error")
}

func (c *conn) subscribeCustomMatches(ctx context.Context) error {
	if c.customMatchSub != nil {
		return nil
	}
	session, err := ids.NewTicketID()
	if err != nil {
		return err
	}
	sub := c.server.redis.Client().Subscribe(ctx, customMatchChannel(session))
	if _, err := sub.Receive(ctx); err != nil {
		if closeErr := sub.Close(); closeErr != nil {
			c.server.logger.Warn("close room subscription failed")
		}
		return err
	}
	if err := c.server.redis.Client().Set(ctx, customMatchSessionKey(session), "1", customMatchSessionTTL).Err(); err != nil {
		if closeErr := sub.Close(); closeErr != nil {
			c.server.logger.Warn("close room subscription failed")
		}
		return err
	}
	c.customMatchSession, c.customMatchSub = session, sub
	go func() {
		defer func() {
			if err := sub.Close(); err != nil {
				c.server.logger.Debug("close room subscription failed")
			}
		}()
		ch := sub.Channel()
		ticker := time.NewTicker(customMatchSessionTTL / 3)
		defer ticker.Stop()
		for {
			select {
			case <-c.ctx.Done():
				return
			case <-ticker.C:
				leaseCtx, cancel := context.WithTimeout(c.ctx, 5*time.Second)
				renewed, err := c.server.redis.Client().Expire(leaseCtx, customMatchSessionKey(session), customMatchSessionTTL).Result()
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
					Code string `json:"error_code"`
				}
				if err := json.Unmarshal([]byte(msg.Payload), &event); err != nil {
					c.server.logger.Warn("invalid room event")
					continue
				}
				if event.Type == "custom_match_left" || (event.Type == "custom_match_start_failed" && event.Code == "CUSTOM_MATCH_ALLOCATION_UNKNOWN") {
					c.inCustomMatch.Store(false)
					c.touchActivity()
				}
				if err := c.writeEvent([]byte(msg.Payload)); err != nil {
					c.cancel()
					return
				}
			}
		}
	}()
	return nil
}

func (c *conn) handleCustomMatch(msg ClientMessage, fields map[string]json.RawMessage) {
	if !fieldsAreStrings(fields, "game_id", "token", "mode", "region", "custom_match_id", "invite_code", "member_id", "ready_id") ||
		strings.TrimSpace(msg.GameID) == "" || len(msg.GameID) > 128 {
		c.customMatchFailure(customMatchError("INVALID_REQUEST"))
		return
	}
	c.touchActivity()
	ctx, cancel := opContext()
	defer cancel()
	s := c.server
	_, allowed, err := s.redis.RateLimit(ctx, redisstore.KeyRateLimitWSIP(c.ip, time.Now().Unix()), s.opts.RateLimitIPPerMin)
	if err != nil {
		c.customMatchFailure(err)
		return
	}
	if !allowed {
		c.customMatchFailure(customMatchError("RATE_LIMITED"))
		return
	}
	game, ok := s.cache.Game(msg.GameID)
	if !ok {
		c.customMatchFailure(customMatchError("GAME_NOT_FOUND"))
		return
	}
	entry := msg.Type == "list_custom_matches" || msg.Type == "create_custom_match" || msg.Type == "join_custom_match"
	var modes []games.Mode
	if entry || msg.Type == "start_custom_match" || msg.Type == "custom_match_ready" {
		modes, err = games.ParseCustomMatchModes(game.CustomMatchModes)
		if game.Status != "enabled" || err != nil || len(modes) == 0 {
			c.customMatchFailure(customMatchError("CUSTOM_MATCH_DISABLED"))
			return
		}
	}
	user := c.userID
	// custom_match_ready và custom_match_return dùng danh tính đã xác thực của kết nối.
	if s.opts.AuthEnabled && msg.Type != "custom_match_ready" && msg.Type != "custom_match_return" {
		token := c.accessToken
		if token == "" {
			token = msg.Token
		}
		if token == "" || s.auth == nil {
			c.customMatchFailure(customMatchError("INVALID_TOKEN"))
			return
		}
		info, err := s.auth.VerifyPlayer(ctx, token, game.GameCode, false)
		if err != nil {
			c.sendAuthError(err)
			return
		}
		if info.UserID == "" {
			c.customMatchFailure(errors.New("missing verified room identity"))
			return
		}
		user = info.UserID
		c.accessToken, c.userID = token, user
		c.authenticated.Store(true)
	}
	_, allowed, err = s.redis.RateLimit(ctx, redisstore.KeyRateLimitWSUser(user, time.Now().Unix()), s.opts.RateLimitUserPerMin)
	if err != nil {
		c.customMatchFailure(err)
		return
	}
	if !allowed {
		c.customMatchFailure(customMatchError("RATE_LIMITED"))
		return
	}

	switch msg.Type {
	case "list_custom_matches":
		err = c.listCustomMatches(ctx, msg.GameID, fields)
	case "create_custom_match", "join_custom_match":
		err = c.enterCustomMatch(ctx, msg, fields, modes, user)
	default:
		err = c.updateCustomMatch(ctx, msg, fields, user)
	}
	if err != nil {
		c.customMatchFailure(err)
	}
}

func customMatchString(fields map[string]json.RawMessage, name string) string {
	value, _, _ := stringField(fields, name)
	return value
}

func customMatchInt(fields map[string]json.RawMessage, name string, fallback int) (int, error) {
	raw, present := fields[name]
	if !present {
		return fallback, nil
	}
	n, err := strconv.Atoi(string(raw))
	if err != nil || n < 1 {
		return 0, customMatchError("INVALID_REQUEST")
	}
	return n, nil
}

func customMatchBool(fields map[string]json.RawMessage, name string, fallback bool) (bool, error) {
	switch string(fields[name]) {
	case "":
		return fallback, nil
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, customMatchError("INVALID_REQUEST")
	}
}

func (c *conn) listCustomMatches(ctx context.Context, game string, fields map[string]json.RawMessage) error {
	page, err := customMatchInt(fields, "page", 1)
	if err != nil {
		return err
	}
	size, err := customMatchInt(fields, "page_size", 20)
	if err != nil || size > 100 || page > 1000000 {
		return customMatchError("INVALID_REQUEST")
	}
	rooms, err := readCustomMatches(ctx, c.server.redis.Client(), game)
	if err != nil {
		return err
	}
	items := make([]map[string]any, 0, size)
	total := 0
	for _, room := range rooms {
		if !room.Public || room.State != customMatchWaiting {
			continue
		}
		if total >= (page-1)*size && len(items) < size {
			rules, err := room.Mode.CustomMatchRules()
			if err != nil {
				return err
			}
			items = append(items, map[string]any{"custom_match_id": room.ID, "mode": room.Mode.ModeID, "region": room.Region,
				"member_count": len(room.Members), "capacity": rules.TeamCount * rules.PlayersPerTeam})
		}
		total++
	}
	c.customMatchReply(map[string]any{"game_id": game, "page": page, "page_size": size, "total": total, "items": items})
	return nil
}

func (c *conn) enterCustomMatch(ctx context.Context, msg ClientMessage, fields map[string]json.RawMessage, modes []games.Mode, user string) error {
	if err := c.subscribeCustomMatches(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	busy := c.ticket != nil && !c.ticket.ended
	c.mu.Unlock()
	if busy {
		return customMatchError("ALREADY_WAITING")
	}
	if c.customMatchGame != "" {
		previous, err := readCustomMatches(ctx, c.server.redis.Client(), c.customMatchGame)
		if err != nil {
			return err
		}
		if r := findCustomMatch(previous, c.customMatchID, ""); r != nil {
			for _, m := range r.Members {
				if m.Session == c.customMatchSession {
					return customMatchError("ALREADY_WAITING")
				}
			}
		}
	}
	// Khi xác thực, user_data chỉ lấy từ user_service nên bỏ qua dữ liệu client gửi.
	var userData json.RawMessage
	if msg.hasUserData && !c.server.opts.AuthEnabled {
		var valid bool
		if userData, valid = userDataObject(msg.UserData); !valid {
			return customMatchError("INVALID_REQUEST")
		}
	}
	var customMatchID, code string
	var mode games.Mode
	var public bool
	var err error
	create := msg.Type == "create_custom_match"
	region := msg.Region
	if create {
		if region == "" {
			region = c.server.opts.DefaultRegion
		}
		if !regionPattern.MatchString(region) {
			return customMatchError("INVALID_REQUEST")
		}
		for _, candidate := range modes {
			if candidate.ModeID == msg.Mode && candidate.Enabled {
				mode = candidate
				break
			}
		}
		if mode.ModeID == "" {
			return customMatchError("INVALID_MODE")
		}
		if customMatchID, err = ids.NewMatchID(); err != nil {
			return err
		}
		if code, err = c.server.newInviteCode(ctx, msg.GameID, customInvitePrefix); err != nil {
			return err
		}
		if public, err = customMatchBool(fields, "public", false); err != nil {
			return err
		}
	} else {
		customMatchID, code = customMatchString(fields, "custom_match_id"), customMatchString(fields, "invite_code")
		if (customMatchID == "") == (code == "") || len(customMatchID) > 128 {
			return customMatchError("INVALID_REQUEST")
		}
		if code != "" {
			var valid bool
			code, valid = normalizeInviteCode(code, customInvitePrefix)
			if !valid {
				return customMatchError("INVALID_REQUEST")
			}
		}
	}
	var joinedID string
	err = c.server.changeCustomMatch(ctx, msg.GameID, user, func(rooms *[]customMatch) (customMatchChange, error) {
		r := findCustomMatch(*rooms, customMatchID, code)
		if create {
			if r != nil {
				return customMatchChange{}, customMatchError("CUSTOM_MATCH_BUSY")
			}
			*rooms = append(*rooms, customMatch{ID: customMatchID, Mode: mode, Region: region, Public: public, Code: code,
				Host: user, Kicked: map[string]bool{}, State: customMatchWaiting,
				ExpiresAt: deadlineAfter(c.server.opts.CustomMatchStartTimeout)})
			r = &(*rooms)[len(*rooms)-1]
		} else if r == nil || (code == "" && (!r.Public || r.Kicked[user])) {
			return customMatchChange{}, customMatchError("CUSTOM_MATCH_UNAVAILABLE")
		}
		if r.State != customMatchWaiting {
			return customMatchChange{}, customMatchError("CUSTOM_MATCH_BUSY")
		}
		rules, err := r.Mode.CustomMatchRules()
		if err != nil {
			return customMatchChange{}, err
		}
		team := r.availableTeam(rules, 0)
		if team == 0 {
			return customMatchChange{}, customMatchError("CUSTOM_MATCH_FULL")
		}
		member := customMatchMember{ID: user, Team: team, Session: c.customMatchSession, AccessToken: c.accessToken, UserData: userData}
		r.Members = append(r.Members, member)
		joinedID = r.ID
		change := customMatchChange{room: r, claim: &member}
		if create {
			change.events = append(change.events, r.codeEvent(member.Session))
		}
		return change, nil
	})
	if err == nil {
		c.customMatchGame, c.customMatchID = msg.GameID, joinedID
		c.inCustomMatch.Store(true)
	}
	return err
}
