package frontend

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/games"
	"github.com/KemNetServices/game_matchmaking_server/internal/ids"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking/teammatch"
	"github.com/KemNetServices/game_matchmaking_server/internal/tickets"
)

func (a *activeTicket) tagTeam(args map[string]string) {
	if a.teamEntry != "" {
		args["team_entry"], args["team_mode"], args["team_size"] = a.teamEntry, a.teamMode, strconv.Itoa(a.teamSize)
	}
}

func (t *teamMatch) enqueue(ctx context.Context, leader *conn) error {
	s := leader.server
	if err := t.finishMatch(ctx, s); err != nil {
		return err
	}
	game, ok := s.cache.Game(t.game)
	if !ok || game.Status != "enabled" || len(game.Modes) == 0 {
		return teamMatchFailure(CodeGameDisabled)
	}
	modes, err := games.ParseTeamMatchModes(game.TeamMatchModes, game.Modes)
	if err != nil {
		return err
	}
	room, err := readTeamMatch(ctx, s.redis.Client(), teamMatchKey(t.game, t.roomID))
	if err != nil {
		return err
	}
	if room.index(t.session) != 0 {
		return teamMatchFailure("TEAM_MATCH_LEADER_REQUIRED")
	}
	var mode games.TeamMatchMode
	for _, candidate := range modes {
		if candidate.ModeID == room.Mode && candidate.Enabled {
			mode = candidate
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
	entry, err := ids.NewTicketID()
	if err != nil {
		return err
	}
	sequence, err := s.redis.NextQueueSequence(ctx, t.game, solo.ModeID, room.Region)
	if err != nil {
		return err
	}
	err = t.update(ctx, s, func(current *teamMatchRoom) (bool, error) {
		if current.index(t.session) != 0 {
			return false, teamMatchFailure("TEAM_MATCH_LEADER_REQUIRED")
		}
		if current.Search != nil {
			return false, teamMatchFailure("TEAM_MATCH_BUSY")
		}
		if current.MatchID != "" {
			return false, teamMatchFailure("TEAM_MATCH_IN_PROGRESS")
		}
		if passed(current.ExpiresAt, time.Now().UnixMilli()) {
			return false, teamMatchFailure("TEAM_MATCH_UNAVAILABLE")
		}
		if len(current.Members) < config.MinMembers || len(current.Members) > shape.PlayersPerTeam {
			return false, teamMatchFailure("TEAM_MATCH_CONDITIONS_NOT_MET")
		}
		seats := make(map[string]teamMatchSeat, len(current.Members))
		for _, member := range current.Members {
			if !member.Ready {
				return false, teamMatchFailure("TEAM_MATCH_CONDITIONS_NOT_MET")
			}
			id, err := ids.NewTicketID()
			if err != nil {
				return false, err
			}
			seats[member.Session] = teamMatchSeat{TicketID: id}
		}
		current.Search = &teamMatchSearch{ID: entry, Mode: solo.ModeID, Sequence: sequence, QueuedAt: time.Now().Unix(), MaxWaitSec: shape.MaxWaitSec, Seats: seats}
		return true, nil
	})
	if err != nil {
		return err
	}
	err = t.activate(ctx, s, entry)
	if err == nil {
		return nil
	}
	rollback, cancel := opContext()
	defer cancel()
	if closeErr := t.closeSearch(rollback, s, entry); closeErr != nil {
		var failure teamMatchFailure
		if errors.As(closeErr, &failure) && failure == "TEAM_MATCH_BUSY" {
			// Activation can succeed even if the response is lost. The Director
			// already reserved the complete roster, so release result delivery.
			return t.markStarted(rollback, s, entry)
		}
		s.logger.Warn("rollback Team Match search failed")
	}
	return err
}

func (t *teamMatch) activate(ctx context.Context, s *Server, entry string) error {
	ticker := time.NewTicker(teamMatchPollInterval)
	defer ticker.Stop()
	for {
		room, err := readTeamMatch(ctx, s.redis.Client(), teamMatchKey(t.game, t.roomID))
		if err != nil {
			return err
		}
		search := room.Search
		if search == nil || search.ID != entry {
			return teamMatchFailure("TEAM_MATCH_CONDITIONS_NOT_MET")
		}
		if search.Failure != "" {
			return teamMatchFailure(search.Failure)
		}
		omIDs := make([]string, 0, len(search.Seats))
		for _, seat := range search.Seats {
			if seat.OMID != "" {
				omIDs = append(omIDs, seat.OMID)
			}
		}
		if len(omIDs) == len(search.Seats) {
			if err := s.redis.AddActiveQueue(ctx, t.game, search.Mode, room.Region); err != nil {
				return err
			}
			if err := s.om.ActivateTickets(ctx, omIDs); err != nil {
				return err
			}
			if err := t.markStarted(ctx, s, entry); err != nil {
				// Cancellation can close the tickets while ActivateTickets is in flight.
				cleanup, cancel := opContext()
				defer cancel()
				current, readErr := readTeamMatch(cleanup, s.redis.Client(), teamMatchKey(t.game, t.roomID))
				if readErr == nil && (current.Search == nil || current.Search.ID != entry) {
					return errors.Join(err, s.om.DeactivateTickets(cleanup, omIDs))
				}
				return errors.Join(err, readErr)
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (t *teamMatch) markStarted(ctx context.Context, s *Server, entry string) error {
	return t.update(ctx, s, func(room *teamMatchRoom) (bool, error) {
		if room.Search == nil || room.Search.ID != entry {
			return false, teamMatchFailure("TEAM_MATCH_CONDITIONS_NOT_MET")
		}
		room.Search.Started = true
		return true, nil
	})
}

func (t *teamMatch) prepare(ctx context.Context, c *conn, room *teamMatchRoom, seat teamMatchSeat) error {
	s := c.server
	if c.ctx.Err() != nil || c.closing.Load() || c.inCustomMatch.Load() || c.hasQueuedTicket() {
		return teamMatchFailure("TEAM_MATCH_CONDITIONS_NOT_MET")
	}
	data := t.data
	var dataToken auth.DataToken
	if s.opts.AuthEnabled {
		game, ok := s.cache.Game(t.game)
		if !ok || game.Status != "enabled" || s.auth == nil {
			return teamMatchFailure("TEAM_MATCH_CONDITIONS_NOT_MET")
		}
		verified, err := s.auth.VerifyPlayer(ctx, *t.token.Load(), game.GameCode, true)
		if err != nil || verified.UserID != t.user {
			return teamMatchFailure("TEAM_MATCH_CONDITIONS_NOT_MET")
		}
		data, dataToken = verified.UserData, verified.DataToken
	}
	search := room.Search
	mmr := auth.MMRFromUserData(data)
	a := &activeTicket{ticketID: seat.TicketID, userID: t.user, gameID: t.game, mode: search.Mode, region: room.Region, userData: data, dataToken: dataToken, queuedAt: search.QueuedAt, mmr: mmr, team: t, teamEntry: search.ID, teamMode: room.Mode, teamSize: len(search.Seats)}
	acquired, err := s.redis.AcquireUserTicket(ctx, t.game, t.user, a.ticketID, s.opts.TicketStateTTL)
	if err != nil {
		return err
	}
	if !acquired {
		return teamMatchFailure(CodeAlreadyInQueue)
	}
	prepared := false
	defer func() {
		if !prepared {
			c.stopSubscription(a)
			c.cleanupTicket(a, true)
		}
	}()
	pbTicket, err := buildOMTicket(t.user, t.game, search.Mode, room.Region, mmr, data, dataToken, search.QueuedAt, search.Sequence, s.opts.TicketStateTTL)
	if err != nil {
		return err
	}
	a.tagTeam(pbTicket.GetAttributes().GetStringArgs())
	omID, err := s.om.CreateTicket(ctx, pbTicket)
	if err != nil {
		return err
	}
	if err := s.tickets.Save(ctx, tickets.State{TicketID: a.ticketID, OMTicketID: omID, UserID: t.user, GameID: t.game, Mode: search.Mode, Region: room.Region, MMR: mmr, QueuedAt: search.QueuedAt, QueueSequence: search.Sequence, FrontendID: s.opts.FrontendID, State: tickets.StateQueued, TeamEntry: search.ID, TeamMode: room.Mode, TeamSize: len(search.Seats)}); err != nil {
		cleanup, cancel := opContext()
		defer cancel()
		return errors.Join(err, s.om.DeactivateTickets(cleanup, []string{omID}))
	}
	if err := s.redis.AddWaitingTicket(ctx, a.ticketID, a.queuedAt); err != nil {
		return err
	}
	a.sub, err = s.redis.SubscribeMatchResult(ctx, a.ticketID)
	if err != nil {
		return err
	}
	err = t.update(ctx, s, func(current *teamMatchRoom) (bool, error) {
		if current.Search == nil || current.Search.ID != search.ID || current.Search.Failure != "" || current.index(t.session) < 0 {
			return false, teamMatchFailure("TEAM_MATCH_CONDITIONS_NOT_MET")
		}
		seat.OMID = omID
		current.Search.Seats[t.session] = seat
		return true, nil
	})
	if err != nil {
		return err
	}
	t.active = a
	prepared = true
	return nil
}

func (t *teamMatch) startLocal(c *conn, maxWait int) {
	a := t.active
	ctx, cancel := context.WithCancel(c.ctx)
	a.subCancel = cancel
	c.mu.Lock()
	c.ticket = a
	c.mu.Unlock()
	t.started = true
	if err := c.writeJSON(QueuedMessage{Type: "queued", TicketID: a.ticketID, GameID: a.gameID, Mode: a.mode, Region: a.region, MaxWaitSec: maxWait, QueuedAt: a.queuedAt}); err != nil {
		c.server.logger.Debug("write Team Match queue event failed")
	}
	go c.listenResults(ctx, a)
	go c.maintainTicket(ctx, a)
}

// stopLocal runs with the membership lock held.
func (t *teamMatch) stopLocal(c *conn, cancelled bool) {
	a := t.active
	if a == nil {
		return
	}
	started := t.started
	t.active, t.started = nil, false
	c.mu.Lock()
	alreadyEnded := a.ended
	a.ended = true
	if c.ticket == a {
		c.ticket = nil
	}
	c.mu.Unlock()
	if alreadyEnded {
		return
	}
	c.stopSubscription(a)
	if cancelled {
		c.cleanupTicket(a, true)
	}
	if cancelled && started && c.ctx.Err() == nil && !c.closing.Load() {
		if err := c.writeJSON(CanceledMessage{Type: "canceled", TicketID: a.ticketID, Reason: "team_match_canceled"}); err != nil {
			c.server.logger.Debug("write Team Match cancellation failed")
		}
	}
}

func (t *teamMatch) cancel(ctx context.Context, s *Server) error {
	return t.closeSearch(ctx, s, "")
}

func (t *teamMatch) closeSearch(ctx context.Context, s *Server, entry string) error {
	return t.update(ctx, s, func(room *teamMatchRoom) (bool, error) {
		search := room.Search
		if search == nil || (entry != "" && search.ID != entry) {
			return false, nil
		}
		ids := make([]string, 0, len(search.Seats))
		for _, seat := range search.Seats {
			if seat.Done {
				return false, teamMatchFailure("TEAM_MATCH_BUSY")
			}
			ids = append(ids, seat.TicketID)
		}
		closed, err := s.redis.CloseQueuedTeamMatch(ctx, ids, search.ID)
		if err != nil {
			return false, err
		}
		if !closed {
			return false, teamMatchFailure("TEAM_MATCH_BUSY")
		}
		room.Search = nil
		return true, nil
	})
}

func (t *teamMatch) finishLeaving(c *conn, a *activeTicket, entry string) {
	ctx, cancel := context.WithTimeout(context.Background(), c.server.opts.TicketStateTTL)
	defer cancel()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		attempt, stop := context.WithTimeout(ctx, 3*time.Second)
		err := t.closeSearch(attempt, c.server, entry)
		if err == nil {
			stop()
			t.mu.Lock()
			t.stopLocal(c, true)
			t.mu.Unlock()
			return
		}
		if a != nil && c.ctx.Err() != nil {
			state, readErr := c.server.tickets.Get(attempt, a.ticketID)
			if errors.Is(readErr, tickets.ErrNotFound) || (readErr == nil && state.State == tickets.StateMatched) {
				stop()
				t.mu.Lock()
				t.stopLocal(c, false)
				t.mu.Unlock()
				c.cleanupTicket(a, false)
				t.result(c, a, readErr == nil, "")
				return
			}
		}
		stop()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (t *teamMatch) result(c *conn, a *activeTicket, matched bool, matchID string) {
	ctx, cancel := opContext()
	defer cancel()
	err := t.update(ctx, c.server, func(room *teamMatchRoom) (bool, error) {
		search := room.Search
		if search == nil || search.ID != a.teamEntry {
			return false, nil
		}
		seat := search.Seats[t.session]
		seat.Done = true
		search.Seats[t.session] = seat
		if matched && matchID != "" {
			room.MatchID = matchID
		}
		if i := room.index(t.session); matched && i >= 0 {
			room.Members[i].Ready = false
		}
		for _, member := range search.Seats {
			if !member.Done {
				return true, nil
			}
		}
		room.Search = nil
		return true, nil
	})
	if err != nil {
		c.server.logger.Warn("record Team Match result failed")
	}
}
