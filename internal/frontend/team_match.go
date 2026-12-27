package frontend

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/games"
	"github.com/KemNetServices/game_matchmaking_server/internal/ids"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/redis/go-redis/v9"
)

// teamMatch is the connection-local membership. Credentials stay with the
// frontend that authenticated the member.
type teamMatch struct {
	roomID, game, session, user string
	// token đổi khi client gửi token mới, được goroutine tìm trận đọc.
	token                              atomic.Pointer[string]
	data                               json.RawMessage
	mu                                 sync.Mutex
	observed                           uint64
	active                             *activeTicket
	started                            bool
}

type teamMatchMember struct {
	Session string
	User    string
	// Ready là đã đồng ý trong lượt ready đang mở.
	Ready bool
	// Away là chưa quay lại đội sau trận.
	Away bool
}

type teamMatchSeat struct {
	TicketID string
	OMID     string
	Done     bool
}

type teamMatchSearch struct {
	ID         string
	Mode       string
	Sequence   int64
	QueuedAt   int64
	MaxWaitSec int
	Started    bool
	Failure    string
	Seats      map[string]teamMatchSeat
}

type teamMatchRoom struct {
	Mode, Region string
	Invite       string
	Revision     uint64
	Members      []teamMatchMember
	Search       *teamMatchSearch
	// MatchID là trận đội đang chơi, rỗng khi đội ở phòng chờ.
	MatchID string
	// ExpiresAt là hạn tìm trận, ReturnBy là hạn quay lại đội (unix ms, 0 là không giới hạn).
	ExpiresAt int64
	ReturnBy  int64
	// Remaining là thời hạn còn lại (ms) trong lúc ready hoặc tìm trận.
	Remaining int64
	// Attempt là ready_id của lượt ready đang mở, Deadline là hạn trả lời (unix ms).
	Attempt  string
	Deadline int64
	// StartError là lý do lượt tìm gần nhất không bắt đầu được.
	StartError string
	// Kicked giữ session bị đưa ra khỏi đội để kết nối đó được báo.
	Kicked map[string]bool
}

const teamMatchPollInterval = 100 * time.Millisecond
const teamMatchRoomTTL = time.Hour

func teamMatchKey(game, roomID string) string {
	return "mm:team_match:" + strconv.Itoa(len(game)) + ":" + game + ":" + roomID
}

func teamMatchInviteKey(game, code string) string {
	return "mm:team_match_invite:" + strconv.Itoa(len(game)) + ":" + game + ":" + code
}

// Existing rooms were created with their first invite as the room ID.
func (t *teamMatch) inviteCode(room *teamMatchRoom) string {
	if room.Invite == "" {
		return t.roomID
	}
	return room.Invite
}

func readTeamMatch(ctx context.Context, client redis.Cmdable, key string) (*teamMatchRoom, error) {
	data, err := client.Get(ctx, key).Bytes()
	if errors.Is(err, redis.Nil) {
		return &teamMatchRoom{}, nil
	}
	if err != nil {
		return nil, err
	}
	var room teamMatchRoom
	return &room, json.Unmarshal(data, &room)
}

// refreshDeadlines giữ hạn phòng khớp với trạng thái sau mỗi thay đổi.
func (r *teamMatchRoom) refreshDeadlines(searchTimeout time.Duration) {
	switch {
	case r.MatchID != "":
		// Đã vào trận: lần mở lại sau sẽ tính thời hạn mới.
		r.ExpiresAt, r.ReturnBy, r.Remaining = 0, 0, 0
		return
	case r.Search != nil || r.Attempt != "":
		if r.ExpiresAt > 0 {
			r.Remaining = max(r.ExpiresAt-time.Now().UnixMilli(), 1)
		}
		r.ExpiresAt, r.ReturnBy = 0, 0
		return
	case r.Remaining > 0:
		r.ExpiresAt, r.Remaining = time.Now().UnixMilli()+r.Remaining, 0
	case r.ExpiresAt == 0:
		r.ExpiresAt = deadlineAfter(searchTimeout)
	}
	if !r.anyoneAway() {
		r.ReturnBy = 0
	}
}

// expiry trả về lý do thành viên index phải rời đội, hoặc rỗng.
func (r *teamMatchRoom) expiry(index int, now int64) string {
	switch {
	case r.Search != nil || r.Attempt != "" || r.MatchID != "":
		return ""
	case passed(r.ExpiresAt, now):
		return "expired"
	case passed(r.ReturnBy, now) && r.Members[index].Away:
		return "not_returned"
	}
	return ""
}

// finishMatch mở lại đội khi Game Server đã báo kết thúc trận.
func (t *teamMatch) finishMatch(ctx context.Context, s *Server) error {
	room, err := readTeamMatch(ctx, s.redis.Client(), teamMatchKey(t.game, t.roomID))
	if err != nil || room.MatchID == "" || room.Search != nil {
		return err
	}
	matchID := room.MatchID
	active, err := s.redis.MatchActive(ctx, matchID)
	if err != nil || active {
		return err
	}
	return t.update(ctx, s, func(current *teamMatchRoom) (bool, error) {
		if current.MatchID != matchID || current.Search != nil {
			return false, nil
		}
		current.MatchID = ""
		current.ReturnBy = deadlineAfter(s.opts.MatchReturnTimeout)
		return true, nil
	})
}

func (t *teamMatch) update(ctx context.Context, s *Server, change func(*teamMatchRoom) (bool, error)) error {
	key := teamMatchKey(t.game, t.roomID)
	for {
		err := s.redis.Client().Watch(ctx, func(tx *redis.Tx) error {
			room, err := readTeamMatch(ctx, tx, key)
			if err != nil {
				return err
			}
			previousInvite := room.Invite
			changed, err := change(room)
			if err != nil || !changed {
				return err
			}
			room.refreshDeadlines(s.opts.TeamMatchSearchTimeout)
			room.Revision++
			_, err = tx.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
				remove := len(room.Members) == 0 && room.Search == nil
				if previousInvite != "" && (remove || previousInvite != room.Invite) {
					pipe.Del(ctx, teamMatchInviteKey(t.game, previousInvite))
				}
				if remove {
					pipe.Del(ctx, key)
					pipe.Publish(ctx, key, "updated")
					return nil
				}
				data, err := json.Marshal(room)
				if err != nil {
					return err
				}
				pipe.Set(ctx, key, data, teamMatchRoomTTL)
				if room.Invite != "" {
					pipe.Set(ctx, teamMatchInviteKey(t.game, room.Invite), t.roomID, teamMatchRoomTTL)
				}
				pipe.Publish(ctx, key, "updated")
				return nil
			})
			return err
		}, key)
		if !errors.Is(err, redis.TxFailedErr) {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
	}
}

func (r *teamMatchRoom) index(session string) int {
	return slices.IndexFunc(r.Members, func(m teamMatchMember) bool { return m.Session == session })
}

type teamMatchFailure string

func (e teamMatchFailure) Error() string { return string(e) }

func (c *conn) teamMatchError(err error) {
	var failure teamMatchFailure
	if errors.As(err, &failure) {
		c.sendError(string(failure), "Team Match request rejected")
		return
	}
	c.server.logger.Warn("team match operation failed")
	c.sendError(CodeInternalError, "internal server error")
}

func (c *conn) handleTeamMatch(msg ClientMessage, fields map[string]json.RawMessage) {
	if !fieldsAreStrings(fields, "game_id", "token", "mode", "region", "invite_code", "ready_id", "member_id") || msg.GameID == "" || len(msg.GameID) > 128 {
		c.teamMatchError(teamMatchFailure(CodeInvalidRequest))
		return
	}
	c.touchActivity()
	ctx, cancel := opContext()
	defer cancel()
	s := c.server
	_, allowed, err := s.redis.RateLimit(ctx, redisstore.KeyRateLimitWSIP(c.ip, time.Now().Unix()), s.opts.RateLimitIPPerMin)
	if err != nil {
		c.teamMatchError(err)
		return
	}
	if !allowed {
		c.teamMatchError(teamMatchFailure(CodeRateLimited))
		return
	}
	var actionErr error
	switch msg.Type {
	case "create_team_match", "join_team_match":
		actionErr = c.enterTeamMatch(ctx, msg, fields)
	default:
		team := c.teamMatch.Load()
		if team == nil || team.game != msg.GameID {
			actionErr = teamMatchFailure("TEAM_MATCH_UNAVAILABLE")
			break
		}
		switch msg.Type {
		case "leave_team_match":
			actionErr = team.leave(c, true)
		case "team_match_ready":
			accepted, err := customMatchBool(fields, "ready", false)
			attempt, _, _ := stringField(fields, "ready_id")
			if err != nil || len(fields["ready"]) == 0 {
				actionErr = teamMatchFailure(CodeInvalidRequest)
				break
			}
			actionErr = team.confirmReady(ctx, s, attempt, accepted)
		case "team_match_return":
			actionErr = team.returnToTeam(ctx, s)
		case "kick_team_match_member":
			target, _, _ := stringField(fields, "member_id")
			actionErr = team.kick(ctx, s, target)
		case "find_team_match":
			actionErr = team.startReady(ctx, s)
		case "cancel_team_match":
			actionErr = team.cancel(ctx, s)
		case "rotate_team_match_code":
			actionErr = team.rotateInvite(ctx, c)
		}

	}
	if actionErr != nil {
		c.teamMatchError(actionErr)
	}
}

func (t *teamMatch) rotateInvite(ctx context.Context, c *conn) error {
	s := c.server
	room, err := readTeamMatch(ctx, s.redis.Client(), teamMatchKey(t.game, t.roomID))
	if err != nil {
		return err
	}
	if room.index(t.session) != 0 {
		return teamMatchFailure("TEAM_MATCH_LEADER_REQUIRED")
	}
	code, err := s.newInviteCode(ctx, t.game, teamInvitePrefix)
	if err != nil {
		return err
	}
	err = t.update(ctx, s, func(room *teamMatchRoom) (bool, error) {
		if room.index(t.session) != 0 {
			return false, teamMatchFailure("TEAM_MATCH_LEADER_REQUIRED")
		}
		room.Invite = code
		return true, nil
	})
	if err != nil {
		return err
	}
	return c.writeJSON(map[string]any{"type": "team_match_invite", "invite_code": code})
}

func (c *conn) enterTeamMatch(ctx context.Context, msg ClientMessage, fields map[string]json.RawMessage) error {
	if c.teamMatch.Load() != nil || c.inCustomMatch.Load() || c.hasQueuedTicket() {
		return teamMatchFailure("ALREADY_WAITING")
	}
	game, ok := c.server.cache.Game(msg.GameID)
	if !ok || game.Status != "enabled" {
		return teamMatchFailure(CodeGameDisabled)
	}
	modes, err := games.ParseTeamMatchModes(game.TeamMatchModes, game.Modes)
	if err != nil {
		return err
	}
	creating := msg.Type == "create_team_match"
	session, err := ids.NewTicketID()
	if err != nil {
		return err
	}
	team := &teamMatch{game: msg.GameID, session: session}
	room := &teamMatchRoom{Mode: msg.Mode, Region: msg.Region}
	var invite string
	if creating {
		if room.Region == "" {
			room.Region = c.server.opts.DefaultRegion
		}
	} else {
		rawInvite, _, _ := stringField(fields, "invite_code")
		var valid bool
		invite, valid = normalizeInviteCode(rawInvite, teamInvitePrefix)
		if !valid {
			return teamMatchFailure(CodeInvalidRequest)
		}
		client := c.server.redis.Client()
		team.roomID, err = client.Get(ctx, teamMatchInviteKey(team.game, invite)).Result()
		if errors.Is(err, redis.Nil) {
			team.roomID = invite
		} else if err != nil {
			return err
		}
		room, err = readTeamMatch(ctx, client, teamMatchKey(team.game, team.roomID))
		if err != nil {
			return err
		}
		if len(room.Members) == 0 || team.inviteCode(room) != invite {
			return teamMatchFailure("TEAM_MATCH_UNAVAILABLE")
		}
	}
	if !regionPattern.MatchString(room.Region) {
		return teamMatchFailure(CodeInvalidRequest)
	}

	var mode games.TeamMatchMode
	for _, m := range modes {
		if m.ModeID == room.Mode && m.Enabled {
			mode = m
			break
		}
	}
	solo, ok := game.FindMode(mode.SoloModeID)
	if !ok || !solo.Enabled {
		return teamMatchFailure(CodeInvalidMode)
	}
	shape, err := solo.TeamMatchShape()
	if err != nil {
		return err
	}
	token := c.accessToken
	if token == "" {
		token = msg.Token
	}
	info := auth.PlayerInfo{UserID: c.userID, UserData: msg.UserData}
	if c.server.opts.AuthEnabled {
		if c.server.auth == nil || token == "" {
			return teamMatchFailure(CodeInvalidToken)
		}
		verified, err := c.server.auth.VerifyPlayer(ctx, token, game.GameCode, false)
		if err != nil {
			c.sendAuthError(err)
			return nil
		}
		// user_data chỉ được đọc khi bắt đầu tìm trận.
		info.UserID, info.UserData = verified.UserID, nil
	} else if msg.hasUserData {
		if _, ok := userDataObject(msg.UserData); !ok {
			return teamMatchFailure(CodeInvalidRequest)
		}
	}
	if info.UserID == "" {
		return teamMatchFailure(CodeInvalidToken)
	}
	_, allowed, err := c.server.redis.RateLimit(ctx, redisstore.KeyRateLimitWSUser(info.UserID, time.Now().Unix()), c.server.opts.RateLimitUserPerMin)
	if err != nil {
		return err
	}
	if !allowed {
		return teamMatchFailure(CodeRateLimited)
	}
	if creating {
		team.roomID, err = c.server.newInviteCode(ctx, msg.GameID, teamInvitePrefix)
		if err != nil {
			return err
		}
	}
	err = team.update(ctx, c.server, func(current *teamMatchRoom) (bool, error) {
		if creating {
			if len(current.Members) != 0 || current.Search != nil {
				return false, teamMatchFailure("TEAM_MATCH_UNAVAILABLE")
			}
			current.Mode, current.Region = room.Mode, room.Region
		} else if len(current.Members) == 0 || team.inviteCode(current) != invite {
			return false, teamMatchFailure("TEAM_MATCH_UNAVAILABLE")
		}
		if current.Search != nil || current.Attempt != "" {
			return false, teamMatchFailure("TEAM_MATCH_BUSY")
		}
		if current.MatchID != "" {
			return false, teamMatchFailure("TEAM_MATCH_IN_PROGRESS")
		}
		if !creating && passed(current.ExpiresAt, time.Now().UnixMilli()) {
			return false, teamMatchFailure("TEAM_MATCH_UNAVAILABLE")
		}
		if len(current.Members) >= shape.PlayersPerTeam {
			return false, teamMatchFailure("TEAM_MATCH_FULL")
		}
		for _, member := range current.Members {
			if member.User == info.UserID {
				return false, teamMatchFailure("TEAM_MATCH_ALREADY_JOINED")
			}
		}
		current.Members = append(current.Members, teamMatchMember{Session: session, User: info.UserID})
		return true, nil
	})
	if err != nil {
		return err
	}
	team.token.Store(&token)
	team.user, team.data = info.UserID, info.UserData
	c.accessToken, c.userID = token, info.UserID
	c.authenticated.Store(true)
	c.teamMatch.Store(team)
	go team.watch(c)
	if creating {
		return c.writeJSON(map[string]any{"type": "team_match_invite", "invite_code": team.roomID})
	}
	return nil
}

func (c *conn) disconnectTeamMatch() {
	if t := c.teamMatch.Load(); t != nil {
		if err := t.leave(c, false); err != nil {
			c.server.logger.Warn("leave disconnected Team Match failed")
		}
	}
}

func (t *teamMatch) watch(c *conn) {
	key := teamMatchKey(t.game, t.roomID)
	ctx, cancel := context.WithTimeout(c.ctx, 3*time.Second)
	sub := c.server.redis.Client().Subscribe(ctx, key)
	_, subscribeErr := sub.Receive(ctx)
	cancel()
	defer func() {
		if err := sub.Close(); err != nil && !errors.Is(err, redis.ErrClosed) {
			c.server.logger.Debug("close Team Match room subscription failed")
		}
	}()
	var changes <-chan *redis.Message
	if subscribeErr == nil {
		changes = sub.Channel()
	}
	// A periodic read recovers from dropped notifications and Redis reconnects.
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	renew := time.NewTicker(teamMatchRoomTTL / 3)
	defer renew.Stop()
	for c.teamMatch.Load() == t {
		ctx, cancel := context.WithTimeout(c.ctx, 5*time.Second)
		err := t.sync(ctx, c)
		cancel()
		if err != nil && c.ctx.Err() == nil {
			c.server.logger.Debug("synchronize Team Match failed")
		}
		select {
		case _, ok := <-changes:
			if !ok {
				changes = nil
			}
		case <-ticker.C:
		case <-renew.C:
			ctx, cancel := context.WithTimeout(c.ctx, 3*time.Second)
			client := c.server.redis.Client()
			room, err := readTeamMatch(ctx, client, key)
			if err == nil && room.index(t.session) >= 0 {
				_, err = client.TxPipelined(ctx, func(pipe redis.Pipeliner) error {
					pipe.Expire(ctx, key, teamMatchRoomTTL)
					if room.Invite != "" {
						pipe.Expire(ctx, teamMatchInviteKey(t.game, room.Invite), teamMatchRoomTTL)
					}
					return nil
				})
			}
			cancel()
			if err != nil && c.ctx.Err() == nil {
				c.server.logger.Debug("renew Team Match room failed")
			}
		case <-c.ctx.Done():
			return
		}
	}
}

func (t *teamMatch) sync(ctx context.Context, c *conn) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if c.teamMatch.Load() != t {
		return nil
	}
	if err := t.finishMatch(ctx, c.server); err != nil {
		return err
	}
	room, err := readTeamMatch(ctx, c.server.redis.Client(), teamMatchKey(t.game, t.roomID))
	if err != nil {
		return err
	}
	search := room.Search
	if a := t.active; a != nil {
		if search == nil || search.ID != a.teamEntry {
			t.stopLocal(c, true)
		} else if search.Started && !t.started {
			t.startLocal(c, search.MaxWaitSec)
		}
	}
	i := room.index(t.session)
	if i < 0 {
		if c.teamMatch.CompareAndSwap(t, nil) && room.Kicked[t.session] {
			c.matchDelivered.Store(false)
			c.touchActivity()
			return c.writeJSON(map[string]any{"type": "team_match_left", "reason": "kicked"})
		}
		return nil
	}
	if room.Attempt != "" && passed(room.Deadline, time.Now().UnixMilli()) {
		return t.expireReady(ctx, c.server, room.Attempt)
	}
	if reason := room.expiry(i, time.Now().UnixMilli()); reason != "" {
		return t.expire(ctx, c, reason)
	}
	if search != nil && !search.Started && search.Failure == "" && t.active == nil {
		if seat, ok := search.Seats[t.session]; ok && seat.OMID == "" {
			if err := t.prepare(ctx, c, room, seat); err != nil {
				code := CodeInternalError
				var failure teamMatchFailure
				if errors.As(err, &failure) {
					code = string(failure)
				}
				reportCtx, cancel := opContext()
				defer cancel()
				return t.update(reportCtx, c.server, func(current *teamMatchRoom) (bool, error) {
					if current.Search == nil || current.Search.ID != search.ID || current.Search.Failure != "" {
						return false, nil
					}
					current.Search.Failure = code
					return true, nil
				})
			}
		}
	}
	if t.observed != room.Revision {
		members := make([]map[string]any, len(room.Members))
		for j, member := range room.Members {
			members[j] = map[string]any{"member_id": member.User, "ready": member.Ready, "away": member.Away}
		}
		state := map[string]any{"type": "team_match_updated", "game_id": t.game, "mode": room.Mode, "region": room.Region, "members": members, "you_index": i, "leader_index": 0, "searching": search != nil,
			"in_match": room.MatchID != "", "expires_at": room.ExpiresAt, "return_by": room.ReturnBy,
			"state": room.state(), "ready_id": room.Attempt, "ready_deadline": room.Deadline}
		if room.StartError != "" {
			state["start_error"] = room.StartError
		}
		if i == 0 {
			state["invite_code"] = t.inviteCode(room)
		}
		if err := c.writeJSON(state); err != nil {
			return err
		}
		t.observed = room.Revision
	}
	return nil
}

// expire đưa thành viên quá hạn ra khỏi đội. Chạy khi đang giữ t.mu.
func (t *teamMatch) expire(ctx context.Context, c *conn, reason string) error {
	removed := false
	err := t.update(ctx, c.server, func(room *teamMatchRoom) (bool, error) {
		i := room.index(t.session)
		removed = i >= 0 && room.expiry(i, time.Now().UnixMilli()) == reason
		if removed {
			room.Members = slices.Delete(room.Members, i, i+1)
		}
		return removed, nil
	})
	if err != nil || !removed {
		return err
	}
	c.teamMatch.CompareAndSwap(t, nil)
	c.matchDelivered.Store(false)
	c.touchActivity()
	return c.writeJSON(map[string]any{"type": "team_match_left", "reason": reason})
}

func (t *teamMatch) leave(c *conn, notify bool) error {
	ctx, cancel := opContext()
	defer cancel()
	entry, err := t.removeMember(ctx, c.server)
	if err != nil {
		if !notify {
			go t.retryLeave(c)
		}
		return err
	}
	t.completeLeave(ctx, c, entry)
	if notify {
		return c.writeJSON(map[string]any{"type": "team_match_left"})
	}
	return nil
}

func (t *teamMatch) removeMember(ctx context.Context, s *Server) (string, error) {
	var entry string
	err := t.update(ctx, s, func(room *teamMatchRoom) (bool, error) {
		entry = ""
		if room.Search != nil {
			if _, enrolled := room.Search.Seats[t.session]; enrolled {
				entry = room.Search.ID
			}
		}
		index := room.index(t.session)
		if index < 0 {
			return false, nil
		}
		room.Members = slices.Delete(room.Members, index, index+1)
		room.resetReady()
		return true, nil
	})
	return entry, err
}

func (t *teamMatch) completeLeave(ctx context.Context, c *conn, entry string) {
	var err error
	if entry != "" {
		err = t.closeSearch(ctx, c.server, entry)
	}
	t.mu.Lock()
	c.teamMatch.CompareAndSwap(t, nil)
	a := t.active
	if err == nil {
		t.stopLocal(c, true)
	}
	t.mu.Unlock()
	if err != nil {
		// A reserved ticket still belongs to the Director.
		go t.finishLeaving(c, a, entry)
	}
}

func (t *teamMatch) retryLeave(c *conn) {
	ctx, cancel := context.WithTimeout(context.Background(), c.server.opts.TicketStateTTL)
	defer cancel()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			attempt, stop := context.WithTimeout(ctx, 3*time.Second)
			entry, err := t.removeMember(attempt, c.server)
			if err == nil {
				t.completeLeave(attempt, c, entry)
				stop()
				return
			}
			stop()
		}
	}
}
