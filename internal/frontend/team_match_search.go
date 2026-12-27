package frontend

import (
	"cmp"
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/tickets"
)

func (a *activeTicket) tagTeam(args map[string]string) {
	if a.teamEntry != "" {
		args["team_entry"], args["team_mode"], args["team_size"] = a.teamEntry, a.teamMode, strconv.Itoa(a.teamSize)
	}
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
	var dataVersion *int64
	if s.opts.AuthEnabled {
		game, ok := s.cache.Game(t.game)
		if !ok || game.Status != "enabled" || s.auth == nil {
			return teamMatchFailure("TEAM_MATCH_CONDITIONS_NOT_MET")
		}
		verified, err := s.auth.CheckStatus(ctx, c.identity(), cmp.Or(game.GameCode, game.GameID))
		if err != nil {
			s.logger.Warn("check Team Match player failed", "user_id", t.user, "error_code", auth.ErrorCode(err))
			return err
		}
		data, dataVersion = verified.UserData, verified.DataVersion
	}
	search := room.Search
	mmr := auth.MMRFromUserData(data)
	a := &activeTicket{ticketID: seat.TicketID, userID: t.user, gameID: t.game, mode: search.Mode, region: room.Region, userData: data, dataVersion: dataVersion, queuedAt: search.QueuedAt, mmr: mmr, team: t, teamEntry: search.ID, teamMode: room.Mode, teamSize: len(search.Seats)}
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
	pbTicket, err := buildOMTicket(t.user, t.game, search.Mode, room.Region, mmr, data, dataVersion, search.QueuedAt, search.Sequence, s.opts.TicketStateTTL)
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

// cancel hủy lượt ready đang mở, không thì hủy lượt tìm.
func (t *teamMatch) cancel(ctx context.Context, s *Server) error {
	declined := false
	err := t.update(ctx, s, func(room *teamMatchRoom) (bool, error) {
		declined = room.Attempt != ""
		if declined {
			room.resetReady()
		}
		return declined, nil
	})
	if err != nil || declined {
		return err
	}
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
			room.Members[i].Away = true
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
