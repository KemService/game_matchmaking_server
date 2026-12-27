// Package director chạy chu kỳ ghép trận, cấp phòng và trả kết quả qua Redis Pub/Sub.
package director

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/googleforgames/open-match2/v2/pkg/pb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/games"
	"github.com/KemNetServices/game_matchmaking_server/internal/ids"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchfunction"
	"github.com/KemNetServices/game_matchmaking_server/internal/openmatch"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/KemNetServices/game_matchmaking_server/internal/tickets"
)

const (
	resultExtension = "mm.result"
	sweepLockTTL    = 5 * time.Second

	CodeQueueTimeout      = tickets.CodeQueueTimeout
	CodeNoServerAvailable = tickets.CodeNoServerAvailable
	CodeGameDisabled      = tickets.CodeGameDisabled
	CodeInvalidMode       = tickets.CodeInvalidMode
)

// Matchmaker là phần Open Match mà director dùng.
type Matchmaker interface {
	InvokeMatchmakingFunctions(ctx context.Context, gameID, mode, region string, now int64) ([]*pb.Match, error)
	ActivateTickets(ctx context.Context, ticketIDs []string) error
	DeactivateTickets(ctx context.Context, ticketIDs []string) error
}

// CustomMatchAllocator cấp phòng cho một match.
type CustomMatchAllocator interface {
	Allocate(ctx context.Context, req AllocateRequest) (*Allocation, error)
}

// Options cấu hình vòng lặp director.
type Options struct {
	DirectorID       string
	Interval         time.Duration
	NoServerGraceSec int64
}

// Director điều phối chu kỳ ghép trận và quét timeout.
type Director struct {
	redis     *redisstore.Store
	tickets   *tickets.Store
	cache     *configcache.Cache
	om        Matchmaker
	allocator CustomMatchAllocator
	opts      Options
	logger    *slog.Logger
	now       func() time.Time
}

// New tạo director.
func New(redis *redisstore.Store, ticketStore *tickets.Store, cache *configcache.Cache, om Matchmaker, allocator CustomMatchAllocator, opts Options, logger *slog.Logger) *Director {
	if logger == nil {
		logger = slog.Default()
	}
	if opts.Interval <= 0 {
		opts.Interval = time.Second
	}
	if opts.DirectorID == "" {
		opts.DirectorID = "director"
	}
	return &Director{
		redis:     redis,
		tickets:   ticketStore,
		cache:     cache,
		om:        om,
		allocator: allocator,
		opts:      opts,
		logger:    logger,
		now:       time.Now,
	}
}

// Run chạy chu kỳ cho tới khi ctx bị hủy.
func (d *Director) Run(ctx context.Context) {
	ticker := time.NewTicker(d.opts.Interval)
	defer ticker.Stop()
	d.tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			d.tick(ctx)
		}
	}
}

func (d *Director) tick(ctx context.Context) {
	d.runCycle(ctx)
	if ctx.Err() != nil {
		return
	}
	d.runSweep(ctx)
}

func (d *Director) release(ctx context.Context, key string) {
	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if _, err := d.redis.ReleaseLock(releaseCtx, key, d.opts.DirectorID); err != nil {
		d.logger.Warn("release director lock failed", "key", key, "error", err.Error())
	}
}

func (d *Director) runCycle(ctx context.Context) {
	ok, err := d.redis.AcquireLock(ctx, redisstore.KeyDirectorCycleLock, d.opts.DirectorID, 2*d.opts.Interval)
	if err != nil {
		if ctx.Err() == nil {
			d.logger.Warn("acquire cycle lock failed", "error", err.Error())
		}
		return
	}
	if !ok {
		return
	}
	defer d.release(ctx, redisstore.KeyDirectorCycleLock)
	if err := d.cycle(ctx); err != nil && ctx.Err() == nil {
		d.logger.Error("matchmaking cycle failed", "error", err.Error())
	}
}

func (d *Director) runSweep(ctx context.Context) {
	ok, err := d.redis.AcquireLock(ctx, redisstore.KeyDirectorSweepLock, d.opts.DirectorID, sweepLockTTL)
	if err != nil {
		if ctx.Err() == nil {
			d.logger.Warn("acquire sweep lock failed", "error", err.Error())
		}
		return
	}
	if !ok {
		return
	}
	defer d.release(ctx, redisstore.KeyDirectorSweepLock)
	if err := d.sweep(ctx); err != nil && ctx.Err() == nil {
		d.logger.Error("ticket sweep failed", "error", err.Error())
	}
}

type queueKey struct {
	gameID string
	mode   string
	region string
}

func (d *Director) waitingByQueue(ctx context.Context) (map[queueKey][]*tickets.State, []string, error) {
	waiting, err := d.redis.ListWaitingTickets(ctx)
	if err != nil {
		return nil, nil, err
	}
	groups := map[queueKey][]*tickets.State{}
	var stale []string
	for _, w := range waiting {
		st, err := d.tickets.Get(ctx, w.TicketID)
		if errors.Is(err, tickets.ErrNotFound) {
			stale = append(stale, w.TicketID)
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		if st.State != tickets.StateQueued && st.State != "" {
			continue
		}
		key := queueKey{st.GameID, st.Mode, st.Region}
		groups[key] = append(groups[key], st)
	}
	return groups, stale, nil
}

func (d *Director) cycle(ctx context.Context) error {
	groups, _, err := d.waitingByQueue(ctx)
	if err != nil {
		return err
	}
	members, err := d.redis.ListActiveQueues(ctx)
	if err != nil {
		return err
	}
	sort.Strings(members)
	// A queue can receive a ticket while another cycle removes its idle index entry.
	// Include queues with Redis waiting states even if the index entry disappeared.
	indexed := make(map[string]bool, len(members))
	for _, member := range members {
		indexed[member] = true
	}
	for key := range groups {
		member := redisstore.QueueMember(key.gameID, key.mode, key.region)
		if !indexed[member] {
			members = append(members, member)
		}
	}
	sort.Strings(members)
	now := d.now().Unix()
	for _, member := range members {
		gameID, mode, region, ok := redisstore.ParseQueueMember(member)
		if !ok {
			if err := d.redis.Client().SRem(ctx, redisstore.KeyActiveQueues, member).Err(); err != nil {
				return fmt.Errorf("remove invalid active queue: %w", err)
			}
			continue
		}
		key := queueKey{gameID, mode, region}
		if len(groups[key]) == 0 {
			if err := d.redis.RemoveActiveQueue(ctx, gameID, mode, region); err != nil {
				return err
			}
			continue
		}
		if !d.queueEnabled(gameID, mode) {
			continue
		}
		matches, err := d.om.InvokeMatchmakingFunctions(ctx, gameID, mode, region, now)
		if err != nil {
			d.logger.Error("invoke matchmaking functions failed", "game_id", gameID, "mode", mode, "region", region, "error", err.Error())
			continue
		}
		for _, m := range matches {
			if err := d.handleMatch(ctx, key, m); err != nil {
				d.logger.Error("handle match failed", "game_id", gameID, "mode", mode, "region", region, "error", err.Error())
			}
		}
	}
	return nil
}

func (d *Director) queueEnabled(gameID, modeID string) bool {
	game, ok := d.cache.Game(gameID)
	if !ok || game.Status != "enabled" {
		return false
	}
	mode, ok := game.FindMode(modeID)
	return ok && mode.Enabled
}

type matchResult struct {
	UpdatedAt time.Time            `json:"config_updated_at"`
	GameID    string               `json:"game_id"`
	Mode      string               `json:"mode"`
	Region    string               `json:"region"`
	Teams     []matchfunction.Team `json:"teams"`
}

func parseMatch(m *pb.Match, fallback queueKey) (matchResult, error) {
	var result matchResult
	if raw, ok := m.GetExtensions()[resultExtension]; ok && raw != nil {
		var sv wrapperspb.StringValue
		if err := raw.UnmarshalTo(&sv); err != nil {
			return result, fmt.Errorf("mm.result is not a StringValue: %w", err)
		}
		if err := json.Unmarshal([]byte(sv.GetValue()), &result); err != nil {
			return result, fmt.Errorf("decode mm.result: %w", err)
		}
	} else {
		names := make([]string, 0, len(m.GetRosters()))
		for name := range m.GetRosters() {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			teamNo, err := strconv.Atoi(strings.TrimPrefix(name, "team_"))
			if err != nil {
				continue
			}
			team := matchfunction.Team{Team: teamNo}
			for _, t := range m.GetRosters()[name].GetTickets() {
				team.Members = append(team.Members, matchfunction.Member{
					TicketID: t.GetId(),
					UserID:   t.GetAttributes().GetStringArgs()["user_id"],
				})
			}
			result.Teams = append(result.Teams, team)
		}
	}
	if result.GameID == "" {
		result.GameID = fallback.gameID
	}
	if result.Mode == "" {
		result.Mode = fallback.mode
	}
	if result.Region == "" {
		result.Region = fallback.region
	}
	return result, nil
}

// ticketData là user_data đính trong ticket của một người chơi.
type ticketData struct {
	raw     json.RawMessage
	version *int64
}

// rosterUserData ánh xạ id ticket Open Match sang user_data của người chơi.
func rosterUserData(m *pb.Match) map[string]ticketData {
	out := make(map[string]ticketData)
	for _, roster := range m.GetRosters() {
		for _, t := range roster.GetTickets() {
			raw, version := matchfunction.TicketUserData(t)
			out[t.GetId()] = ticketData{raw: raw, version: version}
		}
	}
	return out
}

type lobbyPlayer struct {
	member   matchfunction.Member
	team     int
	token    string
	ticketID string
	state    *tickets.State
	data     ticketData
}

// Build the roster once so all candidate servers see the same master and tokens.
func acceptPlayers(players []lobbyPlayer) ([]AllocatePlayer, error) {
	roster := make([]AllocatePlayer, 0, len(players))
	hasMaster := false
	for i := range players {
		p := &players[i]
		if strings.TrimSpace(p.member.UserID) == "" {
			return nil, errors.New("missing member ID")
		}
		token, err := ids.NewJoinToken()
		if err != nil {
			return nil, err
		}
		p.token = token
		entry := AllocatePlayer{Team: p.team, IsBot: p.member.IsBot, JoinToken: token}
		if entry.IsBot {
			entry.BotID = p.member.UserID
		} else {
			entry.PlayerID = p.member.UserID
			entry.UserData, entry.DataVersion = p.data.raw, p.data.version
			entry.IsRoomMaster = !hasMaster
			hasMaster = true
		}
		roster = append(roster, entry)
	}
	if !hasMaster {
		return nil, errors.New("no human player")
	}
	return roster, nil
}

func (d *Director) handleMatch(ctx context.Context, key queueKey, m *pb.Match) error {
	result, err := parseMatch(m, key)
	if err != nil {
		return err
	}
	game, ok := d.cache.Game(key.gameID)
	if !ok || game.Status != "enabled" || result.GameID != key.gameID || result.Mode != key.mode || result.Region != key.region {
		return nil
	}
	mode, ok := game.FindMode(key.mode)
	if !ok || !mode.Enabled {
		return nil
	}
	matcher, err := mode.Matcher()
	if err != nil {
		return err
	}
	policy := matcher.QueuePolicy()
	now := d.now().Unix()
	valid := result.UpdatedAt.Equal(game.UpdatedAt)
	var players []lobbyPlayer
	var real []*tickets.State
	var refs []redisstore.TicketRef
	var activate []string
	seen := map[string]bool{}
	userData := rosterUserData(m)
	for _, team := range result.Teams {
		for _, member := range team.Members {
			p := lobbyPlayer{member: member, team: team.Team, data: userData[member.TicketID]}
			if !member.IsBot {
				st, err := d.tickets.GetByOMTicketID(ctx, member.TicketID)
				if errors.Is(err, tickets.ErrNotFound) {
					valid = false
					continue
				}
				if err != nil {
					return err
				}
				if st.State != tickets.StateQueued || st.GameID != key.gameID || st.Mode != key.mode || st.Region != key.region || policy.Expired(now, st.QueuedAt) {
					valid = false
					continue
				}
				if seen[st.TicketID] {
					valid = false
					continue
				}
				seen[st.TicketID] = true
				p.state = st
				p.ticketID = st.TicketID
				p.member.UserID = st.UserID
				real = append(real, st)
				refs = append(refs, redisstore.TicketRef{ID: st.TicketID, OMID: st.OMTicketID})
				activate = append(activate, st.OMTicketID)
			}
			players = append(players, p)
		}
	}
	// Redis ticket state is authoritative. Reject an incomplete or split team even
	// if stale Open Match data proposes one.
	type teamRoster struct {
		side  int
		count int
		size  int
	}
	rosters := make(map[string]teamRoster)
	var teamMode string
	for _, p := range players {
		if p.state == nil || p.state.TeamEntry == "" {
			continue
		}
		st := p.state
		if teamMode == "" {
			teamMode = st.TeamMode
		}
		group, exists := rosters[st.TeamEntry]
		if !exists {
			group = teamRoster{side: p.team, size: st.TeamSize}
		}
		if group.side != p.team || group.size != st.TeamSize || teamMode != st.TeamMode || st.TeamMode == "" {
			valid = false
		}
		group.count++
		rosters[st.TeamEntry] = group
	}
	for _, roster := range rosters {
		if roster.count != roster.size {
			valid = false
		}
	}
	if teamMode != "" {
		modes, err := games.ParseTeamMatchModes(game.TeamMatchModes, game.Modes)
		if err != nil {
			return err
		}
		enabled := false
		for _, m := range modes {
			if m.ModeID == teamMode && m.Enabled && m.SoloModeID == key.mode {
				enabled = true
				break
			}
		}
		valid = valid && enabled
	}
	if !valid {
		return d.om.ActivateTickets(ctx, activate)
	}
	if len(real) == 0 {
		return nil
	}

	matchID, err := ids.NewMatchID()
	if err != nil {
		return err
	}
	req := AllocateRequest{
		MatchID: matchID,
		GameID:  result.GameID,
		Mode:    result.Mode,
		Region:  result.Region,
		// Game không khai game_code thì dùng game_id, giống lúc xác thực.
		GameCode: cmp.Or(game.GameCode, game.GameID),
	}
	req.Players, err = acceptPlayers(players)
	if err != nil {
		return err
	}

	claimed, err := d.redis.TransitionTickets(ctx, refs, tickets.StateQueued, tickets.StateAllocating)
	if err != nil {
		return err
	}
	if !claimed {
		var retry []string
		for _, st := range real {
			fresh, readErr := d.tickets.GetByOMTicketID(ctx, st.OMTicketID)
			if errors.Is(readErr, tickets.ErrNotFound) {
				continue
			}
			if readErr != nil {
				return readErr
			}
			if fresh.State == tickets.StateQueued && !policy.Expired(d.now().Unix(), fresh.QueuedAt) {
				retry = append(retry, fresh.OMTicketID)
			}
		}
		return d.om.ActivateTickets(ctx, retry)
	}
	alloc, err := d.allocator.Allocate(ctx, req)
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err != nil || alloc == nil {
		restored, restoreErr := d.redis.TransitionTickets(finishCtx, refs, tickets.StateAllocating, tickets.StateQueued)
		if !restored {
			return errors.Join(err, restoreErr)
		}
		if err != nil {
			return errors.Join(err, d.om.ActivateTickets(finishCtx, activate))
		}
		return d.noServer(finishCtx, real)
	}
	matched, err := d.redis.TransitionTickets(finishCtx, refs, tickets.StateAllocating, tickets.StateMatched)
	if err != nil {
		return err
	}
	if !matched {
		return errors.New("ticket state changed during allocation")
	}
	return d.publishMatch(finishCtx, result, matchID, alloc, players)
}

type playerView struct {
	UserID string `json:"user_id"`
	Team   int    `json:"team"`
	IsBot  bool   `json:"is_bot"`
}

type matchFound struct {
	Type       string       `json:"type"`
	TicketID   string       `json:"ticket_id"`
	MatchID    string       `json:"match_id"`
	GameID     string       `json:"game_id"`
	Mode       string       `json:"mode"`
	Region     string       `json:"region"`
	ServerID   string       `json:"server_id"`
	ServerHost string       `json:"server_host"`
	ServerPort int          `json:"server_port"`
	Team       int          `json:"team"`
	JoinToken  string       `json:"join_token"`
	ExpiresAt  *int64       `json:"expires_at"`
	Players    []playerView `json:"players"`
}

type errorResult struct {
	Type     string `json:"type"`
	TicketID string `json:"ticket_id"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

// matchNotification builds the shared fields once. Each recipient gets a copy
// with only their own ticket, team and token.
func (d *Director) matchNotification(result matchResult, matchID string, alloc *Allocation, players []lobbyPlayer) matchFound {
	views := make([]playerView, 0, len(players))
	for _, p := range players {
		views = append(views, playerView{UserID: p.member.UserID, Team: p.team, IsBot: p.member.IsBot})
	}
	var expiresAt *int64
	if alloc.TokenTTLSeconds != nil {
		base := alloc.AcceptedAt
		if base.IsZero() {
			base = d.now()
		}
		v := base.Unix() + *alloc.TokenTTLSeconds
		expiresAt = &v
	}
	return matchFound{
		Type: "match_found", MatchID: matchID, GameID: result.GameID, Mode: result.Mode, Region: result.Region,
		ServerID: alloc.Server.ServerID, ServerHost: alloc.Host, ServerPort: alloc.Port,
		ExpiresAt: expiresAt, Players: views,
	}
}

func (m matchFound) forPlayer(p lobbyPlayer) ([]byte, error) {
	m.TicketID = p.ticketID
	m.Team = p.team
	m.JoinToken = p.token
	return json.Marshal(m)
}

func (d *Director) publishMatch(ctx context.Context, result matchResult, matchID string, alloc *Allocation, players []lobbyPlayer) error {
	notification := d.matchNotification(result, matchID, alloc, players)
	var errs []error
	for _, p := range players {
		if p.member.IsBot || p.state == nil {
			continue
		}
		if p.state.State == tickets.StateClosed {
			d.logger.Info("skip match_found for closed ticket", "ticket_id", p.ticketID)
			continue
		}
		payload, err := notification.forPlayer(p)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if err := d.redis.PublishMatchResult(ctx, p.ticketID, payload); err != nil {
			errs = append(errs, err)
		}
		if err := d.tickets.ClearNoServer(ctx, p.ticketID); err != nil {
			errs = append(errs, err)
		}
		if err := d.redis.RemoveWaitingTicket(ctx, p.ticketID); err != nil {
			errs = append(errs, err)
		}
	}
	if _, err := d.redis.IncrementMatchesCreated(ctx); err != nil {
		errs = append(errs, err)
	}
	d.logger.Info("match allocated", "match_id", matchID, "server_id", alloc.Server.ServerID, "game_id", result.GameID, "mode", result.Mode)
	return errors.Join(errs...)
}

func (d *Director) noServer(ctx context.Context, real []*tickets.State) error {
	now := d.now().Unix()
	var activate []string
	var errs []error
	for _, st := range real {
		if st.State == tickets.StateClosed || st.State == tickets.StateMatched {
			continue
		}
		if err := d.tickets.MarkNoServer(ctx, st.TicketID, now); err != nil {
			errs = append(errs, err)
			continue
		}
		fresh, err := d.tickets.Get(ctx, st.TicketID)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if NoServerExpired(now, fresh.NoServerSince, d.opts.NoServerGraceSec) {
			if err := d.failTicket(ctx, fresh, CodeNoServerAvailable); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		if fresh.OMTicketID != "" {
			activate = append(activate, fresh.OMTicketID)
		}
	}
	if err := d.om.ActivateTickets(ctx, activate); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// NoServerExpired cho biết thời gian không có máy chủ đã đạt grace period.
func NoServerExpired(now int64, since *int64, graceSec int64) bool {
	if since == nil {
		return false
	}
	return now-*since >= graceSec
}

func (d *Director) failTicket(ctx context.Context, st *tickets.State, code string) error {
	message := tickets.MatchErrorMessage(code)
	if message == "" {
		return errors.New("unknown ticket failure code")
	}
	claimed, err := d.redis.TransitionTickets(ctx, []redisstore.TicketRef{{ID: st.TicketID, OMID: st.OMTicketID}}, tickets.StateQueued, tickets.StateClosed)
	if err != nil || !claimed {
		return err
	}
	var errs []error
	payload, err := json.Marshal(errorResult{Type: "error", TicketID: st.TicketID, Code: code, Message: message})
	if err != nil {
		return err
	}
	if err := d.redis.PublishMatchResult(ctx, st.TicketID, payload); err != nil {
		errs = append(errs, err)
	}
	if st.OMTicketID != "" {
		if err := d.om.DeactivateTickets(ctx, []string{st.OMTicketID}); err != nil {
			errs = append(errs, err)
		}
	}
	if err := d.redis.RemoveWaitingTicket(ctx, st.TicketID); err != nil {
		errs = append(errs, err)
	}
	if st.UserID != "" && st.GameID != "" {
		if _, err := d.redis.ReleaseUserTicket(ctx, st.GameID, st.UserID, st.TicketID); err != nil {
			errs = append(errs, err)
		}
	}
	if err := d.tickets.Delete(ctx, st.TicketID); err != nil {
		errs = append(errs, err)
	}
	d.logger.Info("ticket closed by director", "ticket_id", st.TicketID, "code", code)
	return errors.Join(errs...)
}

func (d *Director) unavailableCode(st *tickets.State) string {
	game, ok := d.cache.Game(st.GameID)
	if !ok || game.Status != "enabled" || len(game.Modes) == 0 {
		return CodeGameDisabled
	}
	mode, ok := game.FindMode(st.Mode)
	if !ok || !mode.Enabled {
		return CodeInvalidMode
	}
	if st.TeamEntry != "" {
		modes, err := games.ParseTeamMatchModes(game.TeamMatchModes, game.Modes)
		if err != nil {
			return CodeInvalidMode
		}
		for _, teamMode := range modes {
			if teamMode.ModeID == st.TeamMode && teamMode.Enabled && teamMode.SoloModeID == st.Mode {
				return ""
			}
		}
		return CodeInvalidMode
	}
	return ""
}

func (d *Director) sweep(ctx context.Context) error {
	waiting, err := d.redis.ListWaitingTickets(ctx)
	if err != nil {
		return err
	}
	now := d.now().Unix()
	var errs []error
	for _, w := range waiting {
		st, err := d.tickets.Get(ctx, w.TicketID)
		if errors.Is(err, tickets.ErrNotFound) {
			if err := d.redis.RemoveWaitingTicket(ctx, w.TicketID); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if st.State == tickets.StateAllocating {
			continue
		}
		if st.State != tickets.StateQueued && st.State != "" {
			if err := d.redis.RemoveWaitingTicket(ctx, st.TicketID); err != nil {
				errs = append(errs, err)
			}
			continue
		}

		if code := d.unavailableCode(st); code != "" {
			if err := d.failTicket(ctx, st, code); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		if NoServerExpired(now, st.NoServerSince, d.opts.NoServerGraceSec) {
			if err := d.failTicket(ctx, st, CodeNoServerAvailable); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		game, _ := d.cache.Game(st.GameID)
		mode, _ := game.FindMode(st.Mode)
		queuedAt := st.QueuedAt
		if queuedAt == 0 {
			queuedAt = w.QueuedAt
		}
		matcher, err := mode.Matcher()
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if matcher.QueuePolicy().Expired(now, queuedAt) {
			if err := d.failTicket(ctx, st, CodeQueueTimeout); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

var _ Matchmaker = (*openmatch.Client)(nil)
