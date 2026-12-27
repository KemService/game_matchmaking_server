package frontend

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/games"
	"github.com/KemNetServices/game_matchmaking_server/internal/ids"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking/lobby"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking/teammatch"
)

// Luồng phòng giống Custom Match: trưởng đội bắt đầu, mọi người ready, rồi mới
// tìm trận; sau trận mỗi người gửi team_match_return.

// teamSearchPlan là cấu hình cần để tìm trận cho đội theo mode của phòng.
type teamSearchPlan struct {
	mode   games.TeamMatchMode
	solo   games.Mode
	shape  lobby.Config
	config teammatch.Config
}

func (p teamSearchPlan) fits(members int) bool {
	return members >= p.config.MinMembers && members <= p.shape.PlayersPerTeam
}

func (t *teamMatch) searchPlan(s *Server, modeID string) (teamSearchPlan, error) {
	var plan teamSearchPlan
	game, ok := s.cache.Game(t.game)
	if !ok || game.Status != "enabled" || len(game.Modes) == 0 {
		return plan, teamMatchFailure(CodeGameDisabled)
	}
	modes, err := games.ParseTeamMatchModes(game.TeamMatchModes, game.Modes)
	if err != nil {
		return plan, err
	}
	for _, candidate := range modes {
		if candidate.ModeID == modeID && candidate.Enabled {
			plan.mode = candidate
			break
		}
	}
	solo, ok := game.FindMode(plan.mode.SoloModeID)
	if !ok || !solo.Enabled {
		return plan, teamMatchFailure(CodeInvalidMode)
	}
	plan.solo = solo
	if plan.shape, err = solo.TeamMatchShape(); err != nil {
		return plan, err
	}
	plan.config, err = teammatch.Parse(plan.mode.AlgorithmConfig, plan.shape.PlayersPerTeam)
	return plan, err
}

// resetReady hủy lượt ready đang mở.
func (r *teamMatchRoom) resetReady() {
	r.Attempt, r.Deadline = "", 0
	for i := range r.Members {
		r.Members[i].Ready = false
	}
}

func (r *teamMatchRoom) anyoneAway() bool {
	return slices.ContainsFunc(r.Members, func(m teamMatchMember) bool { return m.Away })
}

func (r *teamMatchRoom) state() string {
	switch {
	case r.Search != nil:
		return "searching"
	case r.MatchID != "":
		return "in_match"
	case r.Attempt != "":
		return "ready"
	}
	return "waiting"
}

// startReady mở lượt ready cho cả đội. Chỉ trưởng đội.
func (t *teamMatch) startReady(ctx context.Context, s *Server) error {
	if err := t.finishMatch(ctx, s); err != nil {
		return err
	}
	room, err := readTeamMatch(ctx, s.redis.Client(), teamMatchKey(t.game, t.roomID))
	if err != nil {
		return err
	}
	if room.index(t.session) != 0 {
		return teamMatchFailure("TEAM_MATCH_LEADER_REQUIRED")
	}
	plan, err := t.searchPlan(s, room.Mode)
	if err != nil {
		return err
	}
	attempt, err := ids.NewTicketID()
	if err != nil {
		return err
	}
	return t.update(ctx, s, func(current *teamMatchRoom) (bool, error) {
		if current.index(t.session) != 0 {
			return false, teamMatchFailure("TEAM_MATCH_LEADER_REQUIRED")
		}
		if current.Search != nil || current.Attempt != "" {
			return false, teamMatchFailure("TEAM_MATCH_BUSY")
		}
		if current.MatchID != "" {
			return false, teamMatchFailure("TEAM_MATCH_IN_PROGRESS")
		}
		if passed(current.ExpiresAt, time.Now().UnixMilli()) {
			return false, teamMatchFailure("TEAM_MATCH_UNAVAILABLE")
		}
		if !plan.fits(len(current.Members)) || current.anyoneAway() {
			return false, teamMatchFailure("TEAM_MATCH_CONDITIONS_NOT_MET")
		}
		current.resetReady()
		current.StartError = ""
		current.Attempt = attempt
		current.Deadline = time.Now().Add(time.Duration(plan.mode.ReadyCheckTimeoutSec) * time.Second).UnixMilli()
		return true, nil
	})
}

// confirmReady ghi trả lời ready. Người trả lời cuối cùng bắt đầu lượt tìm trận.
func (t *teamMatch) confirmReady(ctx context.Context, s *Server, attempt string, accepted bool) error {
	room, err := readTeamMatch(ctx, s.redis.Client(), teamMatchKey(t.game, t.roomID))
	if err != nil {
		return err
	}
	var plan teamSearchPlan
	if accepted {
		if plan, err = t.searchPlan(s, room.Mode); err != nil {
			return err
		}
	}
	entry, err := ids.NewTicketID()
	if err != nil {
		return err
	}
	started := false
	err = t.update(ctx, s, func(current *teamMatchRoom) (bool, error) {
		started = false
		i := current.index(t.session)
		if i < 0 {
			return false, teamMatchFailure("TEAM_MATCH_UNAVAILABLE")
		}
		if current.Attempt == "" || current.Attempt != attempt || passed(current.Deadline, time.Now().UnixMilli()) {
			return false, teamMatchFailure("TEAM_MATCH_READY_EXPIRED")
		}
		if !accepted {
			current.resetReady()
			return true, nil
		}
		current.Members[i].Ready = true
		if slices.ContainsFunc(current.Members, func(m teamMatchMember) bool { return !m.Ready }) {
			return true, nil
		}
		if !plan.fits(len(current.Members)) {
			return false, teamMatchFailure("TEAM_MATCH_CONDITIONS_NOT_MET")
		}
		sequence, err := s.redis.NextQueueSequence(ctx, t.game, plan.solo.ModeID, current.Region)
		if err != nil {
			return false, err
		}
		seats := make(map[string]teamMatchSeat, len(current.Members))
		for _, member := range current.Members {
			id, err := ids.NewTicketID()
			if err != nil {
				return false, err
			}
			seats[member.Session] = teamMatchSeat{TicketID: id}
		}
		current.resetReady()
		current.Search = &teamMatchSearch{ID: entry, Mode: plan.solo.ModeID, Sequence: sequence, QueuedAt: time.Now().Unix(), MaxWaitSec: plan.shape.MaxWaitSec, Seats: seats}
		started = true
		return true, nil
	})
	if err != nil || !started {
		return err
	}
	return t.runSearch(ctx, s, entry)
}

// runSearch kích hoạt lượt tìm; lỗi thì đóng lượt và báo cho cả đội qua start_error.
func (t *teamMatch) runSearch(ctx context.Context, s *Server, entry string) error {
	err := t.activate(ctx, s, entry)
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
	code := CodeInternalError
	var failure teamMatchFailure
	if errors.As(err, &failure) {
		code = string(failure)
	}
	if reportErr := t.update(rollback, s, func(room *teamMatchRoom) (bool, error) {
		if room.Search != nil || room.Attempt != "" {
			return false, nil
		}
		room.StartError = code
		return true, nil
	}); reportErr != nil {
		s.logger.Warn("report Team Match start failure failed")
	}
	return err
}

// expireReady hủy lượt ready quá hạn.
func (t *teamMatch) expireReady(ctx context.Context, s *Server, attempt string) error {
	return t.update(ctx, s, func(room *teamMatchRoom) (bool, error) {
		if room.Attempt != attempt || !passed(room.Deadline, time.Now().UnixMilli()) {
			return false, nil
		}
		room.resetReady()
		return true, nil
	})
}

// returnToTeam ghi nhận thành viên đã quay lại đội, kể cả khi trận chưa kết thúc.
func (t *teamMatch) returnToTeam(ctx context.Context, s *Server) error {
	if err := t.finishMatch(ctx, s); err != nil {
		return err
	}
	return t.update(ctx, s, func(room *teamMatchRoom) (bool, error) {
		i := room.index(t.session)
		if i < 0 {
			return false, teamMatchFailure("TEAM_MATCH_UNAVAILABLE")
		}
		if room.Search != nil {
			return false, teamMatchFailure("TEAM_MATCH_BUSY")
		}
		room.Members[i].Away = false
		return true, nil
	})
}

// kick đưa một thành viên ra khỏi đội. Chỉ trưởng đội, khi không tìm trận.
func (t *teamMatch) kick(ctx context.Context, s *Server, userID string) error {
	if err := t.finishMatch(ctx, s); err != nil {
		return err
	}
	return t.update(ctx, s, func(room *teamMatchRoom) (bool, error) {
		if room.index(t.session) != 0 {
			return false, teamMatchFailure("TEAM_MATCH_LEADER_REQUIRED")
		}
		if room.Search != nil {
			return false, teamMatchFailure("TEAM_MATCH_BUSY")
		}
		if room.MatchID != "" {
			return false, teamMatchFailure("TEAM_MATCH_IN_PROGRESS")
		}
		n := slices.IndexFunc(room.Members, func(m teamMatchMember) bool { return m.User == userID })
		if n <= 0 {
			return false, teamMatchFailure("INVALID_TEAM_MATCH_MEMBER")
		}
		if room.Kicked == nil {
			room.Kicked = map[string]bool{}
		}
		room.Kicked[room.Members[n].Session] = true
		room.Members = slices.Delete(room.Members, n, n+1)
		room.resetReady()
		return true, nil
	})
}
