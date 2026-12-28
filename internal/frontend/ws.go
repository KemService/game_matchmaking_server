package frontend

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/googleforgames/open-match2/v2/pkg/pb"
	"github.com/redis/go-redis/v9"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/httpx"
	"github.com/KemNetServices/game_matchmaking_server/internal/ids"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking/registry"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/KemNetServices/game_matchmaking_server/internal/tickets"
)

const (
	metaExtension        = "mm.meta"
	userDataExtension    = "mm.user_data"
	dataVersionExtension = "mm.user_data_version"
	writeTimeout         = 5 * time.Second
)

var regionPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// TicketClient là phần Open Match mà frontend dùng.
type TicketClient interface {
	CreateTicket(ctx context.Context, ticket *pb.Ticket) (string, error)
	ActivateTickets(ctx context.Context, ticketIDs []string) error
	DeactivateTickets(ctx context.Context, ticketIDs []string) error
}

// Options là cấu hình WebSocket của frontend.
type Options struct {
	CustomMatchAllocator CustomMatchAllocator
	FrontendID           string
	AuthEnabled          bool
	DefaultRegion        string
	RateLimitIPPerMin    int
	RateLimitUserPerMin  int
	TicketStateTTL       time.Duration
	WSMaxMessageBytes    int64
	WSIdleTimeout        time.Duration
	// WSAuthTimeout là thời gian cho phép để gửi authenticate sau khi kết nối.
	WSAuthTimeout     time.Duration
	WSAllowedOrigins  string
	TrustProxyHeaders bool
	PingInterval      time.Duration

	// Giới hạn giữ phòng; 0 là không giới hạn.
	CustomMatchStartTimeout time.Duration
	TeamMatchSearchTimeout  time.Duration
	MatchReturnTimeout      time.Duration
}

// Server xử lý WebSocket /ws/matchmaking và health endpoint.
type Server struct {
	redis   *redisstore.Store
	tickets *tickets.Store
	cache   *configcache.Cache
	om      TicketClient
	auth    auth.UserAuthClient
	opts    Options
	logger  *slog.Logger

	mu       sync.Mutex
	conns    map[*conn]struct{}
	shutdown bool
}

// NewServer tạo server frontend.
func NewServer(rdb *redisstore.Store, ticketStore *tickets.Store, cache *configcache.Cache, om TicketClient, authClient auth.UserAuthClient, opts Options, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	if opts.PingInterval <= 0 {
		opts.PingInterval = 15 * time.Second
	}
	if opts.FrontendID == "" {
		opts.FrontendID = NewFrontendID()
	}
	if opts.DefaultRegion == "" {
		opts.DefaultRegion = "ap-southeast"
	}
	if opts.WSMaxMessageBytes <= 0 {
		opts.WSMaxMessageBytes = 4096
	}
	if opts.WSIdleTimeout <= 0 {
		opts.WSIdleTimeout = 30 * time.Second
	}
	if opts.WSAuthTimeout <= 0 {
		opts.WSAuthTimeout = 10 * time.Second
	}
	return &Server{
		redis:   rdb,
		tickets: ticketStore,
		cache:   cache,
		om:      om,
		auth:    authClient,
		opts:    opts,
		logger:  logger,
		conns:   map[*conn]struct{}{},
	}
}

// NewFrontendID sinh định danh cho instance frontend.
func NewFrontendID() string {
	host, err := os.Hostname()
	if err != nil || host == "" {
		host = "frontend"
	}
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return host
	}
	return host + "-" + hex.EncodeToString(buf)
}

// Register gắn các route HTTP và WebSocket.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /ws/matchmaking", s.handleWS)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		if err := httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"}); err != nil {
			s.logger.Warn("write healthz failed", "error", err.Error())
		}
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		if err := s.redis.Ping(ctx); err != nil || s.cache == nil || !s.cache.Loaded() {
			if writeErr := httpx.WriteError(w, http.StatusServiceUnavailable, CodeInternalError, "frontend is not ready", nil); writeErr != nil {
				s.logger.Warn("write readyz failed", "error", writeErr.Error())
			}
			return
		}
		if err := httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"}); err != nil {
			s.logger.Warn("write readyz failed", "error", err.Error())
		}
	})
}

// Shutdown đóng mọi kết nối với code 1001 và hủy các ticket đang chờ của instance.
func (s *Server) Shutdown() {
	s.mu.Lock()
	s.shutdown = true
	conns := make([]*conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()

	var wg sync.WaitGroup
	for _, c := range conns {
		wg.Add(1)
		go func(c *conn) {
			defer wg.Done()
			c.closing.Store(true)
			_ = c.ws.Close(websocket.StatusGoingAway, "server stopping")
			c.disconnectTeamMatch()
			c.cancelQueued("shutdown")
		}(c)
	}
	wg.Wait()
}

func (s *Server) register(c *conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.shutdown {
		return false
	}
	s.conns[c] = struct{}{}
	return true
}

func (s *Server) unregister(c *conn) {
	s.mu.Lock()
	delete(s.conns, c)
	s.mu.Unlock()
}

func (s *Server) originPatterns() ([]string, bool) {
	raw := strings.TrimSpace(s.opts.WSAllowedOrigins)
	if raw == "" || raw == "*" {
		return nil, true
	}
	var patterns []string
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if p == "*" {
			return nil, true
		}
		patterns = append(patterns, p)
		// OriginPatterns so khớp host; chấp nhận cả origin đầy đủ có scheme.
		if i := strings.Index(p, "://"); i >= 0 {
			patterns = append(patterns, p[i+3:])
		}
	}
	return patterns, false
}

func clientIP(r *http.Request, trustProxy bool) string {
	if trustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first := strings.TrimSpace(strings.Split(xff, ",")[0])
			if first != "" {
				return first
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func offersSubprotocol(r *http.Request) bool {
	for _, header := range r.Header.Values("Sec-WebSocket-Protocol") {
		for _, offered := range strings.Split(header, ",") {
			if strings.TrimSpace(offered) == Subprotocol {
				return true
			}
		}
	}
	return false
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	if !offersSubprotocol(r) {
		if err := httpx.WriteError(w, http.StatusBadRequest, CodeUnsupportedVersion, "a supported WebSocket subprotocol is required", nil); err != nil {
			s.logger.Debug("write handshake rejection failed", "error", err.Error())
		}
		return
	}
	patterns, allowAll := s.originPatterns()
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols:       []string{Subprotocol},
		OriginPatterns:     patterns,
		InsecureSkipVerify: allowAll,
	})
	if err != nil {
		s.logger.Debug("websocket handshake rejected", "error", err.Error())
		return
	}
	ws.SetReadLimit(s.opts.WSMaxMessageBytes)

	ctx, cancel := context.WithCancel(context.Background())
	c := &conn{
		server: s,
		ws:     ws,
		ip:     clientIP(r, s.opts.TrustProxyHeaders),
		ctx:    ctx,
		cancel: cancel,
	}
	if !s.register(c) {
		_ = ws.Close(websocket.StatusGoingAway, "server stopping")
		cancel()
		return
	}
	defer s.unregister(c)
	defer cancel()

	authDeadline := time.AfterFunc(s.opts.WSAuthTimeout, func() {
		if !c.authenticated.Load() {
			c.reject("authentication timeout")
		}
	})
	defer authDeadline.Stop()

	go c.pingLoop()
	go c.idleLoop()
	c.readLoop()
	c.closing.Store(true)
	c.disconnectTeamMatch()
	c.cancelQueued("disconnect")
	c.disconnectCustomMatch()
}

type activeTicket struct {
	team      *teamMatch
	teamEntry string
	teamMode  string
	teamSize  int
	ticketID  string
	queuedAt  int64
	mmr       float64
	userID    string
	gameID    string
	mode      string
	region    string
	userData  json.RawMessage
	// dataVersion là version của userData trên user_service, nil khi client tự gửi.
	dataVersion *int64
	matched     bool
	ended       bool
	sub         *redis.PubSub
	subCancel   context.CancelFunc
}

type conn struct {
	teamMatch atomic.Pointer[teamMatch]
	server    *Server
	ws        *websocket.Conn
	ip        string
	ctx       context.Context
	cancel    context.CancelFunc

	writeMu            sync.Mutex
	inCustomMatch      atomicBool
	matchDelivered     atomicBool
	customMatchSession string
	customMatchSub     *redis.PubSub
	customMatchGame    string
	customMatchID      string

	mu     sync.Mutex
	ticket *activeTicket

	// userID và sessionID được ghi một lần trong readLoop trước khi authenticated
	// bật, sau đó không đổi.
	authenticated atomicBool
	userID        string
	sessionID     string
	// command chỉ được đọc/ghi trong readLoop.
	command *command

	lastActivity atomicTime
	closing      atomicBool
}

// identity là người chơi của kết nối đã xác thực.
func (c *conn) identity() auth.Identity {
	return auth.Identity{UserID: c.userID, SessionID: c.sessionID}
}

// touchActivity đặt lại idle timeout.
func (c *conn) touchActivity() { c.lastActivity.Store(time.Now().UnixNano()) }

type atomicTime struct {
	mu sync.Mutex
	v  int64
}

func (a *atomicTime) Store(v int64) {
	a.mu.Lock()
	a.v = v
	a.mu.Unlock()
}

func (a *atomicTime) Load() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.v
}

type atomicBool struct {
	mu sync.Mutex
	v  bool
}

func (a *atomicBool) Store(v bool) {
	a.mu.Lock()
	a.v = v
	a.mu.Unlock()
}

func (a *atomicBool) Load() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.v
}

// writeJSON gửi một sự kiện có trường type.
func (c *conn) writeJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.writeEvent(data)
}

func (c *conn) writeEvent(event []byte) error {
	event, err := c.publicEvent(event)
	if err != nil {
		return err
	}
	frame, err := encodeEvent(event)
	if err != nil {
		return err
	}
	return c.writeFrame(frame)
}

// publicEvent thay game_id nội bộ bằng game_code trước khi gửi cho client.
func (c *conn) publicEvent(event []byte) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(event, &fields); err != nil {
		return nil, fmt.Errorf("decode event: %w", err)
	}
	raw, present := fields["game_id"]
	if !present {
		return event, nil
	}
	var id string
	if err := json.Unmarshal(raw, &id); err != nil {
		return nil, fmt.Errorf("decode event game_id: %w", err)
	}
	delete(fields, "game_id")
	if game, found := c.server.cache.Game(id); found {
		code, err := json.Marshal(game.GameCode)
		if err != nil {
			return nil, fmt.Errorf("encode event game_code: %w", err)
		}
		fields["game_code"] = code
	}
	return json.Marshal(fields)
}

func (c *conn) writeFrame(frame []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	return c.ws.Write(ctx, websocket.MessageBinary, frame)
}

// respond trả response cho lệnh đang xử lý; chỉ gọi từ readLoop.
func (c *conn) respond(response responseMessage) error {
	if c.command != nil {
		response.RequestID, response.Action = c.command.requestID, c.command.action
		c.command.replied = true
	}
	payload, err := json.Marshal(response)
	if err != nil {
		return err
	}
	return c.writeFrame(encodeFrame(opResponse, payload))
}

func (c *conn) sendError(code, message string) {
	if err := c.respond(responseMessage{ErrorCode: &code, ErrorMessage: &message}); err != nil {
		c.server.logger.Debug("write error response failed", "error", err.Error())
	}
}

func (c *conn) pingLoop() {
	ticker := time.NewTicker(c.server.opts.PingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(c.ctx, writeTimeout)
			err := c.ws.Ping(ctx)
			cancel()
			if err != nil {
				return
			}
		}
	}
}

func (c *conn) hasQueuedTicket() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ticket != nil && !c.ticket.ended && !c.ticket.matched
}

func (c *conn) idleLoop() {
	timeout := c.server.opts.WSIdleTimeout
	ticker := time.NewTicker(timeout / 4)
	if timeout/4 < 20*time.Millisecond {
		ticker.Reset(20 * time.Millisecond)
	}
	defer ticker.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
			if !c.authenticated.Load() || c.matchDelivered.Load() || c.teamMatch.Load() != nil || c.hasQueuedTicket() || c.inCustomMatch.Load() {
				continue
			}
			idle := time.Since(time.Unix(0, c.lastActivity.Load()))
			if idle >= timeout {
				_ = c.ws.Close(websocket.StatusPolicyViolation, "idle timeout")
				c.cancel()
				return
			}
		}
	}
}

func (c *conn) readLoop() {
	for {
		typ, data, err := c.ws.Read(c.ctx)
		if err != nil {
			if errors.Is(err, websocket.ErrMessageTooBig) || websocket.CloseStatus(err) == websocket.StatusMessageTooBig {
				_ = c.ws.Close(websocket.StatusMessageTooBig, "message too big")
			}
			return
		}
		if typ != websocket.MessageBinary {
			c.command = nil
			c.sendError(CodeInvalidFrame, "only binary frames are supported")
			continue
		}
		c.handleFrame(data)
	}
}

func (c *conn) handleFrame(frame []byte) {
	if len(frame) > 0 && frame[0] == opPing {
		c.handlePing(frame)
		return
	}
	cmd, msg, fields, rejected := decodeCommand(frame)
	if rejected != nil {
		c.command = &rejected.command
		c.sendError(rejected.code, rejected.message)
		return
	}
	c.command = &cmd
	c.handleCommand(msg, fields)
	if !cmd.replied && c.ctx.Err() == nil {
		if err := c.respond(responseMessage{Success: true}); err != nil {
			c.server.logger.Debug("write response failed", "error", err.Error())
		}
	}
}

func (c *conn) handlePing(frame []byte) {
	if len(frame) != headerSize+pingSize || frame[1] != 0 || frame[2] != 0 {
		c.command = nil
		c.sendError(CodeInvalidFrame, "invalid ping frame")
		return
	}
	c.touchActivity()
	if err := c.writeFrame(encodeFrame(opPong, frame[headerSize:])); err != nil {
		c.server.logger.Debug("write pong failed", "error", err.Error())
	}
}

func (c *conn) handleCommand(msg ClientMessage, fields map[string]json.RawMessage) {
	if msg.Type == "authenticate" {
		c.handleAuthenticate(msg, fields)
		return
	}
	if !c.authenticated.Load() {
		c.sendError(CodeNotAuthenticated, "authenticate first")
		return
	}
	if slices.Contains(commandFields[msg.Type], "game_code") && !c.resolveGame(&msg, fields) {
		return
	}
	switch msg.Type {
	case "list_games":
		c.handleListGames()
	case "list_solo_match_modes", "list_team_match_modes", "list_custom_match_modes":
		c.handleListModes(msg)
	case "create_team_match", "join_team_match", "leave_team_match", "find_team_match", "cancel_team_match", "team_match_ready", "rotate_team_match_code", "team_match_return", "kick_team_match_member":
		c.handleTeamMatch(msg, fields)
	case "create_custom_match", "join_custom_match", "list_custom_matches", "leave_custom_match", "kick_custom_match_member", "rotate_custom_match_code", "change_custom_match_team", "add_custom_match_bot", "remove_custom_match_bot", "start_custom_match", "custom_match_ready", "custom_match_return":
		if c.teamMatch.Load() != nil {
			c.teamMatchError(teamMatchFailure("TEAM_MATCH_BUSY"))
			return
		}
		c.handleCustomMatch(msg, fields)
	case "find_solo_match":
		if c.teamMatch.Load() != nil {
			c.teamMatchError(teamMatchFailure("TEAM_MATCH_BUSY"))
			return
		}
		c.handleFindSoloMatch(msg, fields)
	case "cancel_solo_match":
		c.touchActivity()
		if !fieldsAreStrings(fields, "ticket_id") {
			c.sendError(CodeInvalidRequest, "ticket_id must be a string")
			return
		}
		c.handleCancelSoloMatch(msg)
	}
}

// resolveGame đổi game_code client gửi thành game_id dùng bên trong.
func (c *conn) resolveGame(msg *ClientMessage, fields map[string]json.RawMessage) bool {
	if !fieldsAreStrings(fields, "game_code") || strings.TrimSpace(msg.GameCode) == "" || len(msg.GameCode) > 255 {
		c.sendError(CodeInvalidRequest, "game_code is required")
		return false
	}
	game, found := c.server.cache.GameByCode(msg.GameCode)
	if !found {
		c.sendError(CodeGameNotFound, "game not found")
		return false
	}
	// Từ đây dùng mã đã lưu, để response không lặp lại cách viết hoa của client.
	msg.GameID, msg.GameCode = game.GameID, game.GameCode
	return true
}

func opContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 10*time.Second)
}

func (c *conn) handleFindSoloMatch(msg ClientMessage, fields map[string]json.RawMessage) {
	// 1. Payload.
	if !fieldsAreStrings(fields, "mode", "region") {
		c.sendError(CodeInvalidRequest, "mode and region must be strings")
		return
	}
	if strings.TrimSpace(msg.GameID) == "" || strings.TrimSpace(msg.Mode) == "" {
		c.sendError(CodeInvalidRequest, "find_solo_match requires game_code and mode")
		return
	}
	s := c.server
	authEnabled := s.opts.AuthEnabled

	var clientUserData json.RawMessage
	if !authEnabled {
		if !msg.hasUserData {
			c.sendError(CodeInvalidRequest, "find_solo_match requires user_data")
			return
		}
		data, ok := userDataObject(msg.UserData)
		if !ok {
			c.sendError(CodeInvalidRequest, "user_data must be a JSON object")
			return
		}
		clientUserData = data
	}
	c.touchActivity()

	region := msg.Region
	if region == "" {
		region = c.server.opts.DefaultRegion
	}

	ctx, cancel := opContext()
	defer cancel()

	// 2. Rate limit theo IP.
	now := time.Now().Unix()
	_, allowed, err := s.redis.RateLimit(ctx, redisstore.KeyRateLimitWSIP(c.ip, now), s.opts.RateLimitIPPerMin)
	if err != nil {
		s.logger.Error("ip rate limit failed", "error", err.Error())
		c.sendError(CodeInternalError, "internal server error")
		return
	}
	if !allowed {
		c.sendError(CodeRateLimited, "too many find_solo_match requests from this address")
		return
	}

	// 3. Kết nối đã có ticket.
	c.mu.Lock()
	busy := c.ticket != nil && !c.ticket.ended
	c.mu.Unlock()
	if busy {
		c.sendError(CodeAlreadyInQueue, "connection already has an active ticket")
		return
	}

	// 4. Game, mode và region. game_code của game được gửi tới user_service.
	game, found := s.cache.Game(msg.GameID)
	if !found {
		c.sendError(CodeGameNotFound, "game not found")
		return
	}
	if game.Status != "enabled" || len(game.Modes) == 0 {
		c.sendError(CodeGameDisabled, "game is disabled")
		return
	}
	mode, found := game.FindMode(msg.Mode)
	if !found || !mode.Enabled {
		c.sendError(CodeInvalidMode, "mode is not available")
		return
	}
	if !regionPattern.MatchString(region) {
		c.sendError(CodeInvalidRequest, "region has an invalid format")
		return
	}

	// 5. Kiểm tra trạng thái người chơi và lấy user_data.
	info := auth.PlayerInfo{UserID: c.userID, UserData: clientUserData}
	if authEnabled {
		if s.auth == nil {
			s.logger.Error("user_service client is not configured")
			c.sendError(CodeInternalError, "internal server error")
			return
		}
		info, err = s.auth.CheckStatus(ctx, c.identity(), cmp.Or(game.GameCode, game.GameID))
		if err != nil {
			c.sendAuthError(err)
			return
		}
		info.UserID = c.userID
		info.UserData = auth.NormalizeUserData(info.UserData)
	}
	algorithm, ok := registry.Lookup(mode.Algorithm)
	matcher, configErr := mode.Matcher()
	if !ok || configErr != nil {
		c.sendError(CodeInvalidMode, "mode is not available")
		return
	}
	attributes, err := algorithm.PlayerAttributes(info.UserData)
	if err != nil {
		c.sendError(CodeInvalidRequest, "invalid matchmaking player data")
		return
	}
	mmr := auth.MMRFromUserData(attributes)

	// 6. Rate limit theo user.
	_, allowed, err = s.redis.RateLimit(ctx, redisstore.KeyRateLimitWSUser(info.UserID, now), s.opts.RateLimitUserPerMin)
	if err != nil {
		s.logger.Error("user rate limit failed", "error", err.Error())
		c.sendError(CodeInternalError, "internal server error")
		return
	}
	if !allowed {
		c.sendError(CodeRateLimited, "too many find_solo_match requests for this user")
		return
	}

	ticketID, err := ids.NewTicketID()
	if err != nil {
		s.logger.Error("generate ticket id failed", "error", err.Error())
		c.sendError(CodeInternalError, "internal server error")
		return
	}

	// 8. Khóa một ticket cho mỗi user trong game.
	acquired, err := s.redis.AcquireUserTicket(ctx, msg.GameID, info.UserID, ticketID, s.opts.TicketStateTTL)
	if err != nil {
		s.logger.Error("acquire user ticket failed", "error", err.Error())
		c.sendError(CodeInternalError, "internal server error")
		return
	}
	if !acquired {
		c.sendError(CodeAlreadyInQueue, "user already has an active ticket for this game")
		return
	}

	// 9. Tạo và kích hoạt ticket.
	queuedAt := time.Now().Unix()
	sequence, err := s.redis.NextQueueSequence(ctx, msg.GameID, msg.Mode, region)
	if err != nil {
		c.releaseLock(msg.GameID, info.UserID, ticketID)
		s.logger.Error("allocate queue sequence failed")
		c.sendError(CodeInternalError, "internal server error")
		return
	}
	omTicket, err := buildOMTicket(info.UserID, msg.GameID, msg.Mode, region, mmr, info.UserData, info.DataVersion, queuedAt, sequence, s.opts.TicketStateTTL)
	if err != nil {
		c.releaseLock(msg.GameID, info.UserID, ticketID)
		s.logger.Error("build ticket failed", "error", err.Error())
		c.sendError(CodeInternalError, "internal server error")
		return
	}
	omID, err := s.om.CreateTicket(ctx, omTicket)
	if err != nil {
		c.releaseLock(msg.GameID, info.UserID, ticketID)
		s.logger.Error("create open match ticket failed", "error", err.Error())
		c.sendError(CodeInternalError, "internal server error")
		return
	}
	cleanupOM := func() {
		if err := s.om.DeactivateTickets(ctx, []string{omID}); err != nil {
			s.logger.Warn("deactivate ticket after failure failed", "error", err.Error())
		}
		c.releaseLock(msg.GameID, info.UserID, ticketID)
		if err := s.tickets.Delete(ctx, ticketID); err != nil {
			s.logger.Warn("delete ticket state after failure failed", "error", err.Error())
		}
		if err := s.redis.RemoveWaitingTicket(ctx, ticketID); err != nil {
			s.logger.Warn("remove waiting ticket after failure failed", "error", err.Error())
		}
	}
	if err := s.tickets.Save(ctx, tickets.State{
		TicketID:      ticketID,
		OMTicketID:    omID,
		UserID:        info.UserID,
		GameID:        msg.GameID,
		Mode:          msg.Mode,
		Region:        region,
		MMR:           mmr,
		QueuedAt:      queuedAt,
		QueueSequence: sequence,
		FrontendID:    s.opts.FrontendID,
		State:         tickets.StateQueued,
	}); err != nil {
		cleanupOM()
		s.logger.Error("save ticket state failed", "error", err.Error())
		c.sendError(CodeInternalError, "internal server error")
		return
	}
	if err := s.redis.AddWaitingTicket(ctx, ticketID, queuedAt); err != nil {
		cleanupOM()
		s.logger.Error("add waiting ticket failed", "error", err.Error())
		c.sendError(CodeInternalError, "internal server error")
		return
	}
	if err := s.redis.AddActiveQueue(ctx, msg.GameID, msg.Mode, region); err != nil {
		cleanupOM()
		s.logger.Error("add active queue failed", "error", err.Error())
		c.sendError(CodeInternalError, "internal server error")
		return
	}

	sub, err := s.redis.SubscribeMatchResult(ctx, ticketID)
	if err != nil {
		cleanupOM()
		s.logger.Error("subscribe match result failed", "error", err.Error())
		c.sendError(CodeInternalError, "internal server error")
		return
	}
	if err := s.om.ActivateTickets(ctx, []string{omID}); err != nil {
		if closeErr := sub.Close(); closeErr != nil {
			s.logger.Warn("close ticket subscription failed", "error", closeErr.Error())
		}
		cleanupOM()
		s.logger.Error("activate open match ticket failed", "error", err.Error())
		c.sendError(CodeInternalError, "internal server error")
		return
	}
	subCtx, subCancel := context.WithCancel(c.ctx)
	t := &activeTicket{
		ticketID:    ticketID,
		userID:      info.UserID,
		gameID:      msg.GameID,
		mode:        msg.Mode,
		region:      region,
		userData:    info.UserData,
		dataVersion: info.DataVersion,
		sub:         sub,
		subCancel:   subCancel,
		queuedAt:    queuedAt,
		mmr:         mmr,
	}

	c.mu.Lock()
	if c.closing.Load() || c.ctx.Err() != nil {
		c.mu.Unlock()
		subCancel()
		_ = sub.Close()
		cleanupOM()
		return
	}
	c.ticket = t
	c.mu.Unlock()

	if err := c.writeJSON(QueuedMessage{
		Type:       "queued",
		TicketID:   ticketID,
		GameID:     msg.GameID,
		Mode:       msg.Mode,
		Region:     region,
		MaxWaitSec: matcher.QueuePolicy().MaxWaitSec,
		QueuedAt:   queuedAt,
	}); err != nil {
		s.logger.Debug("write queued failed", "error", err.Error())
	}
	go c.listenResults(subCtx, t)
	go c.maintainTicket(subCtx, t)
}

func buildOMTicket(userID, gameID, mode, region string, mmr float64, userData json.RawMessage, dataVersion *int64, queuedAt, queueSequence int64, ttl time.Duration) (*pb.Ticket, error) {
	meta, err := json.Marshal(struct {
		UserID        string  `json:"user_id"`
		GameID        string  `json:"game_id"`
		Mode          string  `json:"mode"`
		Region        string  `json:"region"`
		MMR           float64 `json:"mmr"`
		QueuedAt      int64   `json:"queued_at"`
		QueueSequence int64   `json:"queue_sequence"`
	}{userID, gameID, mode, region, mmr, queuedAt, queueSequence})
	if err != nil {
		return nil, fmt.Errorf("encode mm.meta: %w", err)
	}
	ext, err := anypb.New(&wrapperspb.StringValue{Value: string(meta)})
	if err != nil {
		return nil, fmt.Errorf("encode mm.meta extension: %w", err)
	}
	userDataExt, err := anypb.New(&wrapperspb.StringValue{Value: string(auth.NormalizeUserData(userData))})
	if err != nil {
		return nil, fmt.Errorf("encode mm.user_data extension: %w", err)
	}
	extensions := map[string]*anypb.Any{metaExtension: ext, userDataExtension: userDataExt}
	if dataVersion != nil {
		extensions[dataVersionExtension], err = anypb.New(&wrapperspb.StringValue{Value: strconv.FormatInt(*dataVersion, 10)})
		if err != nil {
			return nil, fmt.Errorf("encode mm.user_data_version extension: %w", err)
		}
	}
	return &pb.Ticket{
		ExpirationTime: timestamppb.New(time.Now().Add(ttl)),
		Attributes: &pb.Ticket_FilterableData{
			Tags: []string{"game:" + gameID, "mode:" + mode, "region:" + region},
			StringArgs: map[string]string{
				"game_id": gameID,
				"mode":    mode,
				"region":  region,
				"user_id": userID,
			},
			DoubleArgs:   map[string]float64{"mmr": mmr},
			CreationTime: timestamppb.New(time.Unix(queuedAt, 0)),
		},
		Extensions: extensions,
	}, nil
}

func (c *conn) releaseLock(gameID, userID, ticketID string) {
	ctx, cancel := opContext()
	defer cancel()
	if _, err := c.server.redis.ReleaseUserTicket(ctx, gameID, userID, ticketID); err != nil {
		c.server.logger.Warn("release user ticket failed", "ticket_id", ticketID, "error", err.Error())
	}
}

func (c *conn) closeWaitingTicket(t *activeTicket) (bool, error) {
	ctx, cancel := opContext()
	defer cancel()
	for attempt := 0; attempt < 3; attempt++ {
		st, err := c.server.tickets.Get(ctx, t.ticketID)
		if errors.Is(err, tickets.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if st.State != tickets.StateQueued {
			return false, nil
		}
		closed, err := c.server.redis.TransitionTickets(ctx, []redisstore.TicketRef{{ID: t.ticketID, OMID: st.OMTicketID}}, tickets.StateQueued, tickets.StateClosed)
		if err != nil || closed {
			return closed, err
		}
	}
	return false, nil
}

// maintainTicket keeps a live search through Redis and Open Match expiration.
func (c *conn) maintainTicket(ctx context.Context, t *activeTicket) {
	ttl := c.server.opts.TicketStateTTL
	if ttl <= 0 {
		return
	}
	timer := time.NewTimer(ttl / 2)
	defer timer.Stop()
	var pending string
	missing := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			var err error
			var renewed bool
			if pending != "" {
				renewed, err = c.activateReplacement(ctx, t, pending)
			} else {
				pending, err = c.rotateTicket(ctx, t, ttl)
				if pending != "" {
					activated, activateErr := c.activateReplacement(ctx, t, pending)
					renewed = activated
					err = errors.Join(err, activateErr)
				}
			}
			if errors.Is(err, tickets.ErrNotFound) {
				if missing && ctx.Err() == nil {
					c.handleResult(t, []byte(`{"type":"error"}`))
					return
				}
				missing = true
			} else {
				missing = false
			}
			if err != nil && !missing && ctx.Err() == nil {
				c.server.logger.Warn("renew matchmaking ticket failed", "ticket_id", t.ticketID, "error", err.Error())
			}
			if renewed {
				pending = ""
				timer.Reset(ttl / 2)
			} else {
				timer.Reset(min(time.Second, ttl/8))
			}
		}
	}
}

func (c *conn) activateReplacement(parent context.Context, t *activeTicket, id string) (bool, error) {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	s := c.server
	st, err := s.tickets.Get(ctx, t.ticketID)
	if err != nil {
		return false, err
	}
	if st.State != tickets.StateQueued || st.OMTicketID != id {
		return true, nil
	}
	if err := s.om.ActivateTickets(ctx, []string{id}); err != nil {
		return false, err
	}
	latest, err := s.tickets.Get(ctx, t.ticketID)
	if errors.Is(err, tickets.ErrNotFound) || (err == nil && (latest.OMTicketID != id || latest.State == tickets.StateClosed)) {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(parent), 3*time.Second)
		defer cleanupCancel()
		return true, s.om.DeactivateTickets(cleanupCtx, []string{id})
	}
	return true, err
}

func (c *conn) rotateTicket(parent context.Context, t *activeTicket, ttl time.Duration) (string, error) {
	s := c.server
	ctx, cancel := context.WithTimeout(parent, min(10*time.Second, ttl/4))
	defer cancel()
	st, err := s.tickets.Get(ctx, t.ticketID)
	if err != nil || st.State != tickets.StateQueued {
		return "", err
	}
	replacement, err := buildOMTicket(t.userID, t.gameID, t.mode, t.region, t.mmr, t.userData, t.dataVersion, t.queuedAt, st.QueueSequence, ttl)
	if err != nil {
		return "", err
	}
	t.tagTeam(replacement.GetAttributes().GetStringArgs())
	id, err := s.om.CreateTicket(ctx, replacement)
	if err != nil {
		return "", err
	}
	renewed, err := s.redis.RotateQueuedTicket(ctx, t.ticketID, t.gameID, t.userID, st.OMTicketID, id, ttl)
	cleanupCtx, cleanupCancel := context.WithTimeout(context.WithoutCancel(parent), 3*time.Second)
	defer cleanupCancel()
	if err != nil {
		current, readErr := s.tickets.OMTicketIDByTicket(cleanupCtx, t.ticketID)
		if readErr != nil && !errors.Is(readErr, tickets.ErrNotFound) {
			return "", errors.Join(err, readErr)
		}
		renewed = current == id
	}
	if !renewed {
		return "", errors.Join(err, s.om.DeactivateTickets(cleanupCtx, []string{id}))
	}
	return id, errors.Join(err, s.om.DeactivateTickets(cleanupCtx, []string{st.OMTicketID}))
}

func (c *conn) listenResults(ctx context.Context, t *activeTicket) {
	ch := t.sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-ch:
			if !ok {
				return
			}
			if c.handleResult(t, []byte(msg.Payload)) {
				return
			}
		}
	}
}

// Never forward a raw service error or a foreign ticket ID to a player.
func (c *conn) sendMatchError(ticketID string, payload []byte) {
	var result struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(payload, &result); err == nil {
		if message := tickets.MatchErrorMessage(result.Code); message != "" {
			c.sendMatchFailed(ticketID, result.Code, message)
			return
		}
	}
	c.sendMatchFailed(ticketID, CodeInternalError, "matchmaking failed")
}

func (c *conn) sendMatchFailed(ticketID, code, message string) {
	if err := c.writeJSON(MatchFailedMessage{Type: "match_failed", TicketID: ticketID, ErrorCode: code, ErrorMessage: message}); err != nil {
		c.server.logger.Debug("write match failure failed", "ticket_id", ticketID, "error", err.Error())
	}
}

// handleResult chuyển kết quả tới client. Trả về true khi ticket kết thúc.
func (c *conn) handleResult(t *activeTicket, payload []byte) bool {
	var head struct {
		Type    string `json:"type"`
		MatchID string `json:"match_id"`
	}
	if err := json.Unmarshal(payload, &head); err != nil {
		c.server.logger.Warn("invalid match result payload", "ticket_id", t.ticketID)
		return false
	}
	if head.Type != "match_found" && head.Type != "error" {
		c.server.logger.Warn("unexpected match result type", "ticket_id", t.ticketID, "type", head.Type)
		return false
	}

	c.mu.Lock()
	current := c.ticket == t && !t.ended
	if current {
		t.ended = true
		if head.Type == "match_found" {
			t.matched = true
			c.matchDelivered.Store(true)
		}
	}
	c.mu.Unlock()

	if !current {
		if head.Type == "match_found" {
			c.server.logger.Info("ignored match_found for cancelled ticket", "ticket_id", t.ticketID)
		}
		return true
	}

	if t.team != nil {
		t.team.result(c, t, head.Type == "match_found", head.MatchID)
		c.finishResultTicket(t)
	}
	if head.Type == "error" {
		c.sendMatchError(t.ticketID, payload)
	} else if err := c.writeEvent(payload); err != nil {
		c.server.logger.Debug("write match result failed", "ticket_id", t.ticketID, "error", err.Error())
	}
	if t.team == nil {
		c.finishResultTicket(t)
	}
	c.lastActivity.Store(time.Now().UnixNano())
	return true
}

func (c *conn) finishResultTicket(t *activeTicket) {
	c.cleanupTicket(t, false)
	c.stopSubscription(t)
	c.mu.Lock()
	if c.ticket == t {
		c.ticket = nil
	}
	c.mu.Unlock()
}

func (c *conn) stopSubscription(t *activeTicket) {
	if t.subCancel != nil {
		t.subCancel()
	}
	if t.sub != nil {
		if err := t.sub.Close(); err != nil && !errors.Is(err, redis.ErrClosed) {
			c.server.logger.Debug("close match result subscription failed", "error", err.Error())
		}
	}
}

// cleanupTicket dọn khóa user, trạng thái ticket và hàng đợi chờ.
// deactivate=true khi frontend tự hủy ticket đang chờ.
func (c *conn) cleanupTicket(t *activeTicket, deactivate bool) {
	ctx, cancel := opContext()
	defer cancel()
	s := c.server
	if deactivate {
		omID, err := s.tickets.OMTicketIDByTicket(ctx, t.ticketID)
		if err != nil && !errors.Is(err, tickets.ErrNotFound) {
			s.logger.Warn("read latest ticket failed", "ticket_id", t.ticketID, "error", err.Error())
		}
		if omID != "" {
			if err := s.om.DeactivateTickets(ctx, []string{omID}); err != nil {
				s.logger.Warn("deactivate ticket failed", "ticket_id", t.ticketID, "error", err.Error())
			}
		}
	}
	if _, err := s.redis.ReleaseUserTicket(ctx, t.gameID, t.userID, t.ticketID); err != nil {
		s.logger.Warn("release user ticket failed", "ticket_id", t.ticketID, "error", err.Error())
	}
	if err := s.redis.RemoveWaitingTicket(ctx, t.ticketID); err != nil {
		s.logger.Warn("remove waiting ticket failed", "ticket_id", t.ticketID, "error", err.Error())
	}
	if err := s.tickets.Delete(ctx, t.ticketID); err != nil {
		s.logger.Warn("delete ticket state failed", "ticket_id", t.ticketID, "error", err.Error())
	}
}

func (c *conn) handleCancelSoloMatch(msg ClientMessage) {
	if c.teamMatch.Load() != nil {
		c.teamMatchError(teamMatchFailure("TEAM_MATCH_BUSY"))
		return
	}
	c.mu.Lock()
	t := c.ticket
	if t == nil || t.ended || t.matched || (msg.hasTicketID && msg.TicketID != t.ticketID) {
		c.mu.Unlock()
		c.sendError(CodeTicketNotFound, "no active ticket to cancel")
		return
	}
	c.mu.Unlock()

	closed, err := c.closeWaitingTicket(t)
	if err != nil {
		c.server.logger.Error("close ticket failed", "ticket_id", t.ticketID, "error", err.Error())
		c.sendError(CodeInternalError, "internal server error")
		return
	}
	if !closed {
		c.sendError(CodeTicketNotFound, "ticket is no longer queued")
		return
	}

	c.mu.Lock()
	if c.ticket != t || t.ended {
		c.mu.Unlock()
		c.sendError(CodeTicketNotFound, "ticket is no longer queued")
		return
	}
	t.ended = true
	c.ticket = nil
	c.mu.Unlock()

	c.stopSubscription(t)
	c.cleanupTicket(t, true)
	if err := c.writeJSON(CanceledMessage{Type: "canceled", TicketID: t.ticketID, Reason: "client_cancel"}); err != nil {
		c.server.logger.Debug("write canceled failed", "error", err.Error())
	}
}

// cancelQueued hủy ticket đang chờ khi kết nối đóng hoặc tiến trình tắt.
func (c *conn) cancelQueued(reason string) {
	c.closing.Store(true)
	c.mu.Lock()
	t := c.ticket
	if t == nil || t.ended || t.team != nil {
		c.mu.Unlock()
		return
	}
	t.ended = true
	c.ticket = nil
	matched := t.matched
	c.mu.Unlock()

	c.stopSubscription(t)
	if matched {
		c.cleanupTicket(t, false)
		return
	}

	closed, err := c.closeWaitingTicket(t)
	if err != nil {
		c.server.logger.Warn("close disconnected ticket failed", "ticket_id", t.ticketID, "error", err.Error())
		return
	}
	if !closed {
		return
	}

	c.cleanupTicket(t, true)
	c.server.logger.Info("queued ticket cancelled", "ticket_id", t.ticketID, "reason", reason)
}
