package frontend

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/games"
	"github.com/KemNetServices/game_matchmaking_server/internal/ids"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking/teammatch"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/KemNetServices/game_matchmaking_server/internal/tickets"
)

type teamMatchMember struct {
	conn  *conn
	user  string
	token string
	data  json.RawMessage
	ready bool
}

type teamMatch struct {
	mu         sync.Mutex
	invite     string
	game       string
	mode       string
	region     string
	members    []*teamMatchMember
	waiting    map[*conn]*activeTicket
	cancelling bool
}

type teamMatchFailure string

func (e teamMatchFailure) Error() string { return string(e) }

func (c *conn) teamMatchError(err error) {
	var failure teamMatchFailure
	if errors.As(err, &failure) {
		c.sendError(string(failure), "Team Match request rejected", nil)
		return
	}
	c.server.logger.Warn("team match operation failed")
	c.sendError(CodeInternalError, "internal server error", nil)
}

func (c *conn) handleTeamMatch(msg ClientMessage, fields map[string]json.RawMessage) {
	if !fieldsAreStrings(fields, "game_id", "token", "mode", "region", "invite_code") || msg.GameID == "" || len(msg.GameID) > 128 {
		c.teamMatchError(teamMatchFailure(CodeInvalidPayload))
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
		team.mu.Lock()
		switch msg.Type {
		case "leave_team_match":
			actionErr = team.leave(c)
		case "team_match_ready":
			if team.waiting[c] != nil {
				actionErr = teamMatchFailure("TEAM_MATCH_BUSY")
				break
			}
			for _, member := range team.members {
				if member.conn == c {
					member.ready = true
					break
				}
			}
			team.broadcast()
		case "find_team_match":
			if len(team.members) == 0 || team.members[0].conn != c {
				actionErr = teamMatchFailure("TEAM_MATCH_LEADER_REQUIRED")
				break
			}
			actionErr = team.enqueue(ctx, c)
		case "cancel_team_match":
			var cancelled bool
			cancelled, actionErr = team.cancel(ctx, c.server)
			if actionErr == nil && !cancelled {
				actionErr = teamMatchFailure("TEAM_MATCH_BUSY")
			}
		}
		team.mu.Unlock()
	}
	if actionErr != nil {
		c.teamMatchError(actionErr)
	}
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
	var team *teamMatch
	if msg.Type == "create_team_match" {
		id, err := ids.NewTicketID()
		if err != nil {
			return err
		}
		team = &teamMatch{invite: id, game: msg.GameID, mode: msg.Mode, region: msg.Region}
		if team.region == "" {
			team.region = c.server.opts.DefaultRegion
		}
	} else {
		invite, _, _ := stringField(fields, "invite_code")
		if len(invite) > 64 {
			return teamMatchFailure(CodeInvalidPayload)
		}
		existing, ok := c.server.teamMatches.Load(invite)
		if !ok {
			return teamMatchFailure("TEAM_MATCH_UNAVAILABLE")
		}
		team = existing.(*teamMatch)
		if team.game != msg.GameID {
			return teamMatchFailure("TEAM_MATCH_UNAVAILABLE")
		}
	}
	if !regionPattern.MatchString(team.region) {
		return teamMatchFailure(CodeInvalidPayload)
	}
	var mode games.TeamMatchMode
	for _, m := range modes {
		if m.ModeID == team.mode && m.Enabled {
			mode = m
			break
		}
	}
	solo, ok := game.FindMode(mode.SoloModeID)
	if !ok || !solo.Enabled || game.SoloMatchDisabled {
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
		verified, err := c.server.auth.VerifyPlayer(ctx, token, game.GameCode)
		if err != nil {
			c.sendAuthError(err)
			return nil
		}
		info.UserID, info.UserData = verified.UserID, verified.UserData
	} else if msg.hasUserData {
		if _, ok := userDataObject(msg.UserData); !ok {
			return teamMatchFailure(CodeInvalidPayload)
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
	team.mu.Lock()
	defer team.mu.Unlock()
	if msg.Type == "join_team_match" && len(team.members) == 0 {
		return teamMatchFailure("TEAM_MATCH_UNAVAILABLE")
	}
	if len(team.waiting) > 0 {
		return teamMatchFailure("TEAM_MATCH_BUSY")
	}
	if len(team.members) >= shape.PlayersPerTeam {
		return teamMatchFailure("TEAM_MATCH_FULL")
	}
	for _, member := range team.members {
		if member.user == info.UserID {
			return teamMatchFailure("TEAM_MATCH_ALREADY_JOINED")
		}
	}
	if msg.Type == "create_team_match" {
		c.server.teamMatches.Store(team.invite, team)
	}
	team.members = append(team.members, &teamMatchMember{conn: c, user: info.UserID, token: token, data: info.UserData, ready: true})
	c.accessToken, c.userID = token, info.UserID
	c.authenticated.Store(true)
	c.teamMatch.Store(team)
	team.broadcast()
	if msg.Type == "create_team_match" {
		return c.writeJSON(map[string]any{"type": "team_match_invite", "invite_code": team.invite})
	}
	return nil
}

func (t *teamMatch) broadcast() {
	members := make([]map[string]any, 0, len(t.members))
	for _, m := range t.members {
		members = append(members, map[string]any{"ready": m.ready})
	}
	for i, m := range t.members {
		state := map[string]any{"type": "team_match_updated", "game_id": t.game, "mode": t.mode, "region": t.region, "members": members, "you_index": i, "leader_index": 0, "searching": len(t.waiting) > 0}
		if i == 0 {
			state["invite_code"] = t.invite
		}
		err := m.conn.writeJSON(state)
		if err != nil {
			m.conn.server.logger.Debug("write Team Match state failed")
		}
	}
}

func (t *teamMatch) leave(c *conn) error {
	ctx, cancel := opContext()
	defer cancel()
	cancelled, err := t.cancel(ctx, c.server)
	if len(t.waiting) > 0 && !cancelled && !t.cancelling {
		t.cancelling = true
		go t.retryCancellation(c.server)
	}
	for i, m := range t.members {
		if m.conn != c {
			continue
		}
		t.members = append(t.members[:i], t.members[i+1:]...)
		c.teamMatch.Store(nil)
		break
	}
	if len(t.members) == 0 {
		c.server.teamMatches.Delete(t.invite)
	}
	t.broadcast()
	if err != nil {
		return err
	}
	return c.writeJSON(map[string]any{"type": "team_match_left"})
}

func (c *conn) disconnectTeamMatch() {
	t := c.teamMatch.Load()
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.leave(c); err != nil {
		c.server.logger.Debug("leave disconnected Team Match failed")
	}
}

func (t *teamMatch) enqueue(ctx context.Context, leader *conn) error {
	s := leader.server
	if len(t.waiting) > 0 {
		return teamMatchFailure("TEAM_MATCH_BUSY")
	}
	game, ok := s.cache.Game(t.game)
	if !ok || game.Status != "enabled" || game.SoloMatchDisabled {
		return teamMatchFailure(CodeGameDisabled)
	}
	modes, err := games.ParseTeamMatchModes(game.TeamMatchModes, game.Modes)
	if err != nil {
		return err
	}
	var mode games.TeamMatchMode
	for _, m := range modes {
		if m.ModeID == t.mode && m.Enabled {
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
	config, err := teammatch.Parse(mode.AlgorithmConfig, shape.PlayersPerTeam)
	if err != nil {
		return err
	}
	if len(t.members) < config.MinMembers || len(t.members) > shape.PlayersPerTeam {
		return teamMatchFailure("TEAM_MATCH_CONDITIONS_NOT_MET")
	}
	for _, m := range t.members {
		if !m.ready || m.conn.ctx.Err() != nil || m.conn.closing.Load() || m.conn.inCustomMatch.Load() || m.conn.hasQueuedTicket() {
			return teamMatchFailure("TEAM_MATCH_CONDITIONS_NOT_MET")
		}
		if s.opts.AuthEnabled {
			info, err := s.auth.VerifyPlayer(ctx, m.token, game.GameCode)
			if err != nil || info.UserID != m.user {
				return teamMatchFailure("TEAM_MATCH_CONDITIONS_NOT_MET")
			}
			m.data = info.UserData
		}
	}
	entry, err := ids.NewTicketID()
	if err != nil {
		return err
	}
	sequence, err := s.redis.NextQueueSequence(ctx, t.game, solo.ModeID, t.region)
	if err != nil {
		return err
	}
	queuedAt := time.Now().Unix()
	prepared := make(map[*conn]*activeTicket, len(t.members))
	var omIDs []string
	cleanup := func() {
		for conn, active := range prepared {
			conn.stopSubscription(active)
			conn.cleanupTicket(active, true)
		}
	}
	for _, member := range t.members {
		conn := member.conn
		id, err := ids.NewTicketID()
		if err != nil {
			cleanup()
			return err
		}
		acquired, err := s.redis.AcquireUserTicket(ctx, t.game, member.user, id, s.opts.TicketStateTTL)
		if err != nil || !acquired {
			cleanup()
			if err != nil {
				return err
			}
			return teamMatchFailure(CodeAlreadyInQueue)
		}
		mmr := auth.MMRFromUserData(member.data)
		active := &activeTicket{ticketID: id, userID: member.user, gameID: t.game, mode: solo.ModeID, region: t.region, userData: member.data, queuedAt: queuedAt, mmr: mmr, team: t, teamEntry: entry, teamMode: t.mode, teamSize: len(t.members)}
		prepared[conn] = active
		pbTicket, err := buildOMTicket(member.user, t.game, solo.ModeID, t.region, mmr, member.data, queuedAt, sequence, s.opts.TicketStateTTL)
		if err != nil {
			cleanup()
			return err
		}
		active.tagTeam(pbTicket.GetAttributes().GetStringArgs())
		omID, err := s.om.CreateTicket(ctx, pbTicket)
		if err != nil {
			cleanup()
			return err
		}
		omIDs = append(omIDs, omID)
		if err = s.tickets.Save(ctx, tickets.State{TicketID: id, OMTicketID: omID, UserID: member.user, GameID: t.game, Mode: solo.ModeID, Region: t.region, MMR: mmr, QueuedAt: queuedAt, QueueSequence: sequence, FrontendID: s.opts.FrontendID, State: tickets.StateQueued, TeamEntry: entry, TeamMode: t.mode, TeamSize: len(t.members)}); err != nil {
			if deactivateErr := s.om.DeactivateTickets(ctx, []string{omID}); deactivateErr != nil {
				s.logger.Warn("rollback Team Match ticket failed")
			}
			cleanup()
			return err
		}
		if err = s.redis.AddWaitingTicket(ctx, id, queuedAt); err != nil {
			cleanup()
			return err
		}
		active.sub, err = s.redis.SubscribeMatchResult(ctx, id)
		if err != nil {
			cleanup()
			return err
		}
	}
	if err = s.redis.AddActiveQueue(ctx, t.game, solo.ModeID, t.region); err != nil {
		cleanup()
		return err
	}
	if err = s.om.ActivateTickets(ctx, omIDs); err != nil {
		rollbackCtx, cancel := opContext()
		closed, closeErr := s.redis.CloseQueuedTeamMatch(rollbackCtx, teamTicketIDs(prepared), entry)
		cancel()
		if closed {
			cleanup()
			return err
		}
		// An activation response can fail after Open Match accepted the batch.
		// Keep the subscriptions if the Director already reserved the roster.
		s.logger.Warn("Team Match activation outcome uncertain")
		if closeErr != nil {
			t.cancelling = true
			go t.retryCancellation(s)
		}
	}

	t.waiting = prepared
	for conn, active := range prepared {
		ctx, cancel := context.WithCancel(conn.ctx)
		active.subCancel = cancel
		conn.mu.Lock()
		conn.ticket = active
		conn.mu.Unlock()
		if err := conn.writeJSON(QueuedMessage{Type: "queued", TicketID: active.ticketID, GameID: t.game, Mode: solo.ModeID, Region: t.region, MaxWaitSec: shape.MaxWaitSec, QueuedAt: queuedAt}); err != nil {
			s.logger.Debug("write Team Match queue event failed")
		}
		go conn.listenResults(ctx, active)
		go conn.maintainTicket(ctx, active)
	}
	t.broadcast()
	return nil
}

func (a *activeTicket) tagTeam(args map[string]string) {
	if a.teamEntry == "" {
		return
	}
	args["team_entry"], args["team_mode"], args["team_size"] = a.teamEntry, a.teamMode, strconv.Itoa(a.teamSize)
}

func teamTicketIDs(waiting map[*conn]*activeTicket) []string {
	ids := make([]string, 0, len(waiting))
	for _, active := range waiting {
		ids = append(ids, active.ticketID)
	}
	return ids
}

func (t *teamMatch) cancel(ctx context.Context, s *Server) (bool, error) {
	if len(t.waiting) == 0 {
		return true, nil
	}
	var entry string
	for _, active := range t.waiting {
		entry = active.teamEntry
		break
	}
	closed, err := s.redis.CloseQueuedTeamMatch(ctx, teamTicketIDs(t.waiting), entry)
	if err != nil || !closed {
		return false, err
	}

	for c, a := range t.waiting {
		c.mu.Lock()
		a.ended = true
		if c.ticket == a {
			c.ticket = nil
		}
		c.mu.Unlock()
		c.stopSubscription(a)
		c.cleanupTicket(a, true)
		if c.ctx.Err() == nil {
			if err := c.writeJSON(CanceledMessage{Type: "canceled", TicketID: a.ticketID, Reason: "team_match_canceled"}); err != nil {
				s.logger.Debug("write Team Match cancellation failed")
			}
		}
	}
	t.waiting = nil
	t.cancelling = false
	t.broadcast()
	return true, nil
}

func (t *teamMatch) result(c *conn, a *activeTicket, matched bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.waiting[c] != a {
		return
	}
	delete(t.waiting, c)
	if matched {
		for _, m := range t.members {
			if m.conn == c {
				m.ready = false
				break
			}
		}
	}
	if len(t.waiting) == 0 {
		t.cancelling = false
	}
	t.broadcast()
}

func (t *teamMatch) retryCancellation(s *Server) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(s.opts.TicketStateTTL)
	defer deadline.Stop()
	for {
		select {
		case <-deadline.C:
			return
		case <-ticker.C:
			t.mu.Lock()
			if !t.cancelling {
				t.mu.Unlock()
				return
			}
			ctx, cancel := opContext()
			done, err := t.cancel(ctx, s)
			if !done && err == nil {
				// An allocation that won the race can still finish. A disconnected
				// member cannot receive its result, so release its local subscription.
				for c, active := range t.waiting {
					if c.ctx.Err() == nil {
						continue
					}
					st, readErr := s.tickets.Get(ctx, active.ticketID)
					if errors.Is(readErr, tickets.ErrNotFound) || readErr == nil && st.State == tickets.StateMatched {
						delete(t.waiting, c)
						c.finishResultTicket(active)
					} else if readErr != nil {
						s.logger.Warn("read disconnected Team Match ticket failed")
					}
				}
				done = len(t.waiting) == 0
				if done {
					t.cancelling = false
					t.broadcast()
				}
			}
			cancel()
			t.mu.Unlock()
			if err != nil {
				s.logger.Warn("retry Team Match cancellation failed")
			}
			if done {
				return
			}
		}
	}
}
