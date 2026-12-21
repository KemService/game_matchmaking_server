package director

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/servers"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

const (
	reasonHealthTimeout = "health_timeout"
	reasonHealthFailed  = "health_failed"
	reasonAcceptFail    = "accept_failed"
	reasonAcceptReject  = "accept_rejected"

	maxAcceptBody = 64 << 10

	ErrorCodeServerFull    = "SERVER_FULL"
	ErrorCodeDraining      = "DRAINING"
	ErrorCodeInternalError = "INTERNAL_ERROR"
)

// AllocatePlayer là một người chơi trong request accept.
type AllocatePlayer struct {
	UserID    string `json:"user_id"`
	Team      int    `json:"team"`
	JoinToken string `json:"join_token"`
	IsBot     bool   `json:"is_bot"`
}

// AllocateRequest là body của POST /internal/rooms/accept.
type AllocateRequest struct {
	MatchID     string           `json:"match_id"`
	GameID      string           `json:"game_id"`
	Mode        string           `json:"mode"`
	Region      string           `json:"region"`
	PlayerCount int              `json:"player_count"`
	Players     []AllocatePlayer `json:"players"`
}

type acceptResponse struct {
	Accepted        json.RawMessage `json:"accepted"`
	ErrorCode       json.RawMessage `json:"error_code"`
	Reason          json.RawMessage `json:"reason"`
	ClientHost      json.RawMessage `json:"client_host"`
	ClientPort      json.RawMessage `json:"client_port"`
	TokenTTLSeconds json.RawMessage `json:"token_ttl_seconds"`
}

// Allocation là máy chủ đã nhận lobby và địa chỉ client nhận được.
type Allocation struct {
	Server redisstore.ServerConfig
	Host   string
	Port   int
	// TokenTTLSeconds là thời hạn join_token do game server trả về.
	// nil nghĩa là join_token không giới hạn thời hạn.
	TokenTTLSeconds *int64
	// AcceptedAt là thời điểm nhận phản hồi chấp nhận lobby.
	AcceptedAt time.Time
}

// acceptOutcome phân loại kết quả của một lời gọi accept.
type acceptOutcome int

const (
	acceptAccepted   acceptOutcome = iota
	acceptSkipped                  // từ chối SERVER_FULL hoặc DRAINING: không phạt máy chủ
	acceptDead                     // coi máy chủ đã chết
	acceptBadAddress               // chấp nhận nhưng thiếu hoặc sai địa chỉ client
)

// ServerStore cập nhật trạng thái máy chủ trong PostgreSQL và ghi audit.
type ServerStore interface {
	GetGameServer(ctx context.Context, serverID string) (*postgres.GameServer, error)
	UpdateGameServerStatus(ctx context.Context, serverID, status string) (*postgres.GameServer, error)
	ListAllGameServers(ctx context.Context) ([]postgres.GameServer, error)
	InsertAuditLog(ctx context.Context, entry postgres.AuditLog) (int64, error)
}

// Allocator chọn Game Logic Server và hỏi máy chủ có nhận lobby hay không.
type Allocator struct {
	redis            *redisstore.Store
	cache            *configcache.Cache
	db               ServerStore
	health           *servers.Checker
	secret           string
	cidrs            []string
	acceptTimeout    time.Duration
	cooldown         time.Duration
	offlineThreshold int64
	logger           *slog.Logger
}

// NewAllocator tạo bộ chọn máy chủ.
func NewAllocator(redis *redisstore.Store, cache *configcache.Cache, db ServerStore, health *servers.Checker, secret string, cidrs []string, acceptTimeout, cooldown time.Duration, offlineThreshold int, logger *slog.Logger) *Allocator {
	if logger == nil {
		logger = slog.Default()
	}
	return &Allocator{
		redis:            redis,
		cache:            cache,
		db:               db,
		health:           health,
		secret:           secret,
		cidrs:            cidrs,
		acceptTimeout:    acceptTimeout,
		cooldown:         cooldown,
		offlineThreshold: int64(offlineThreshold),
		logger:           logger,
	}
}

// Candidate là máy chủ ứng viên.
type Candidate struct {
	Server redisstore.ServerConfig
}

// RankCandidates lọc máy chủ enabled cùng game và region, bỏ máy chủ cooldown,
// rồi sắp theo server_id.
func RankCandidates(all []redisstore.ServerConfig, gameID, region string, cooldown map[string]bool) []Candidate {
	out := make([]Candidate, 0, len(all))
	for _, s := range all {
		if s.Status != "enabled" || s.GameID != gameID || s.Region != region {
			continue
		}
		if cooldown[s.ServerID] {
			continue
		}
		out = append(out, Candidate{Server: s})
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Server.ServerID < out[j].Server.ServerID
	})
	return out
}

// ShouldMarkOffline cho biết lỗi liên tiếp có đưa máy chủ sang offline hay không.
// Máy chủ source=auto và source=manual đều tự chuyển offline khi đạt ngưỡng.
func ShouldMarkOffline(source string, failures, threshold int64) bool {
	return (source == "auto" || source == "manual") && threshold > 0 && failures >= threshold
}

// HealthFailureReason phân loại lỗi health thành lý do cooldown.
func HealthFailureReason(res servers.HealthResult) string {
	if res.Error != nil && strings.Contains(*res.Error, "timed out") {
		return reasonHealthTimeout
	}
	return reasonHealthFailed
}

// HealthUsable cho biết máy chủ còn sống.
func HealthUsable(res servers.HealthResult) bool {
	return res.OK
}

func (a *Allocator) candidates(ctx context.Context, gameID, region string) ([]Candidate, error) {
	all := a.cache.Servers()
	cooldown := make(map[string]bool)
	for _, s := range all {
		if s.Status != "enabled" || s.GameID != gameID || s.Region != region {
			continue
		}
		_, _, active, err := a.redis.Cooldown(ctx, s.ServerID)
		if err != nil {
			return nil, err
		}
		cooldown[s.ServerID] = active
	}
	return RankCandidates(all, gameID, region, cooldown), nil
}

func (a *Allocator) saveHealth(ctx context.Context, serverID string, res servers.HealthResult) {
	data, err := json.Marshal(res)
	if err != nil {
		a.logger.Warn("encode health result failed", "server_id", serverID, "error", err.Error())
		return
	}
	if err := a.redis.SetServerHealth(ctx, serverID, data); err != nil {
		a.logger.Warn("save health result failed", "server_id", serverID, "error", err.Error())
	}
}

func (a *Allocator) recordFailure(ctx context.Context, srv redisstore.ServerConfig, reason string) {
	if a.cooldown > 0 {
		if err := a.redis.SetCooldown(ctx, srv.ServerID, reason, a.cooldown); err != nil {
			a.logger.Warn("set server cooldown failed", "server_id", srv.ServerID, "error", err.Error())
		}
	}
	failures, err := a.redis.IncrementFailures(ctx, srv.ServerID)
	if err != nil {
		a.logger.Warn("increment server failures failed", "server_id", srv.ServerID, "error", err.Error())
		return
	}
	a.logger.Warn("game server failure", "server_id", srv.ServerID, "reason", reason, "consecutive_failures", failures)
	if ShouldMarkOffline(srv.Source, failures, a.offlineThreshold) {
		if err := a.markOffline(ctx, srv, failures, reason); err != nil {
			a.logger.Error("mark server offline failed", "server_id", srv.ServerID, "error", err.Error())
		}
	}
}

func (a *Allocator) markOffline(ctx context.Context, srv redisstore.ServerConfig, failures int64, reason string) error {
	if a.db == nil {
		return nil
	}
	current, err := a.db.GetGameServer(ctx, srv.ServerID)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			return nil
		}
		return err
	}
	if current.Status != "enabled" {
		return nil
	}
	updated, err := a.db.UpdateGameServerStatus(ctx, srv.ServerID, "offline")
	if err != nil {
		return err
	}

	version, err := a.syncServerCache(ctx)
	if err != nil {
		return err
	}
	if err := a.redis.PublishConfigChanged(ctx, redisstore.ConfigChangedEvent{
		Entity:   "server",
		GameID:   updated.GameID,
		ServerID: updated.ServerID,
		Version:  version,
	}); err != nil {
		a.logger.Warn("publish config changed failed", "server_id", srv.ServerID, "error", err.Error())
	}
	if err := a.cache.Reload(ctx); err != nil {
		a.logger.Warn("reload config cache failed", "error", err.Error())
	}

	diff, err := json.Marshal(map[string]any{
		"before":               map[string]string{"status": current.Status},
		"after":                map[string]string{"status": "offline"},
		"reason":               reason,
		"consecutive_failures": failures,
	})
	if err != nil {
		return fmt.Errorf("encode audit diff: %w", err)
	}
	if _, err := a.db.InsertAuditLog(ctx, postgres.AuditLog{
		ActorType:  "system",
		ActorName:  "director",
		Action:     "server.auto_offline",
		TargetType: "server",
		TargetID:   srv.ServerID,
		Diff:       diff,
	}); err != nil {
		a.logger.Error("write audit log failed", "action", "server.auto_offline", "error", err.Error())
	}
	a.logger.Warn("game server marked offline", "server_id", srv.ServerID, "consecutive_failures", failures)
	return nil
}

// syncServerCache ghi lại mm:cfg:servers từ PostgreSQL và tăng version.
func (a *Allocator) syncServerCache(ctx context.Context) (int64, error) {
	dbServers, err := a.listDBServers(ctx)
	if err != nil {
		return 0, err
	}
	return a.redis.ReplaceServers(ctx, dbServers)
}

func (a *Allocator) listDBServers(ctx context.Context) ([]redisstore.ServerConfig, error) {
	list, err := a.db.ListAllGameServers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]redisstore.ServerConfig, 0, len(list))
	for _, s := range list {
		out = append(out, redisstore.ServerConfig{
			ServerID:  s.ServerID,
			GameID:    s.GameID,
			Region:    s.Region,
			Source:    s.Source,
			HealthURL: s.HealthURL,
			AcceptURL: s.AcceptURL,
			Status:    s.Status,
		})
	}
	return out, nil
}

// Allocate thử lần lượt các ứng viên. Trả về nil khi không có máy chủ nào cấp được phòng.
func (a *Allocator) Allocate(ctx context.Context, req AllocateRequest) (*Allocation, error) {
	candidates, err := a.candidates(ctx, req.GameID, req.Region)
	if err != nil {
		return nil, err
	}
	for _, c := range candidates {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		srv := c.Server
		health := a.health.Check(ctx, srv.HealthURL)
		a.saveHealth(ctx, srv.ServerID, health)
		if !HealthUsable(health) {
			a.recordFailure(ctx, srv, HealthFailureReason(health))
			continue
		}
		if err := a.redis.ResetFailures(ctx, srv.ServerID); err != nil {
			a.logger.Warn("reset server failures failed", "server_id", srv.ServerID, "error", err.Error())
		}

		result := a.postAccept(ctx, srv, req)
		switch result.outcome {
		case acceptAccepted:
			if err := a.redis.ResetFailures(ctx, srv.ServerID); err != nil {
				a.logger.Warn("reset server failures failed", "server_id", srv.ServerID, "error", err.Error())
			}
			return &Allocation{
				Server:          srv,
				Host:            result.host,
				Port:            result.port,
				TokenTTLSeconds: result.ttl,
				AcceptedAt:      result.acceptedAt,
			}, nil
		case acceptSkipped:
			a.logger.Info("accept rejected, trying next server", "server_id", srv.ServerID, "match_id", req.MatchID,
				"error_code", result.errorCode, "reason", result.reason)
			continue
		case acceptBadAddress:
			a.logger.Warn("accept acceptance has invalid client address", "server_id", srv.ServerID, "match_id", req.MatchID,
				"error", result.detail)
			continue
		default:
			if result.rejected {
				a.logger.Warn("accept rejected", "server_id", srv.ServerID, "match_id", req.MatchID,
					"error_code", result.errorCode, "reason", result.reason, "http_status", result.status)
				a.recordFailure(ctx, srv, reasonAcceptReject)
			} else {
				a.logger.Warn("accept request failed", "server_id", srv.ServerID, "match_id", req.MatchID,
					"error", result.detail, "http_status", result.status)
				a.recordFailure(ctx, srv, reasonAcceptFail)
			}
			continue
		}
	}
	return nil, nil
}

type acceptResult struct {
	outcome    acceptOutcome
	host       string
	port       int
	ttl        *int64
	acceptedAt time.Time
	rejected   bool
	errorCode  string
	reason     string
	detail     string
	status     int
}

func rawString(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return "", false
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return "", false
	}
	return s, true
}

var integerPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

func rawInteger(raw json.RawMessage) (int64, bool) {
	s := string(bytes.TrimSpace(raw))
	if !integerPattern.MatchString(s) {
		return 0, false
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// parseTokenTTL đọc token_ttl_seconds tùy chọn. Giá trị thiếu, null, sai kiểu
// hoặc nhỏ hơn hoặc bằng 0 nghĩa là join_token không giới hạn thời hạn.
func parseTokenTTL(raw json.RawMessage) *int64 {
	n, ok := rawInteger(raw)
	if !ok || n <= 0 {
		return nil
	}
	return &n
}

func logField(raw json.RawMessage) string {
	if s, ok := rawString(raw); ok {
		return s
	}
	return string(bytes.TrimSpace(raw))
}

// classifyAccept phân loại phản hồi của POST /internal/rooms/accept.
func classifyAccept(status int, body []byte) acceptResult {
	res := acceptResult{status: status, outcome: acceptDead}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		res.detail = fmt.Sprintf("accept response is not valid JSON (HTTP %d)", status)
		return res
	}
	var parsed acceptResponse
	if err := json.Unmarshal(trimmed, &parsed); err != nil {
		res.detail = fmt.Sprintf("accept response is not valid JSON (HTTP %d)", status)
		return res
	}
	accepted := string(bytes.TrimSpace(parsed.Accepted))

	if accepted == "false" {
		res.rejected = true
		res.errorCode = logField(parsed.ErrorCode)
		res.reason = logField(parsed.Reason)
		code, ok := rawString(parsed.ErrorCode)
		if ok && (code == ErrorCodeServerFull || code == ErrorCodeDraining) {
			res.outcome = acceptSkipped
			return res
		}
		res.outcome = acceptDead
		res.detail = "accept rejected with error_code " + res.errorCode
		return res
	}

	if status != http.StatusOK {
		res.detail = fmt.Sprintf("accept endpoint returned HTTP %d", status)
		return res
	}
	if accepted != "true" {
		res.detail = "accept response does not contain accepted: true or accepted: false"
		return res
	}

	host, hostOK := rawString(parsed.ClientHost)
	port, portOK := rawInteger(parsed.ClientPort)
	if !hostOK || strings.TrimSpace(host) == "" || utf8.RuneCountInString(host) > 255 {
		res.outcome = acceptBadAddress
		res.detail = "accept response has missing or invalid client_host"
		return res
	}
	if !portOK || port < 1 || port > 65535 {
		res.outcome = acceptBadAddress
		res.detail = "accept response has missing or invalid client_port"
		return res
	}
	res.outcome = acceptAccepted
	res.host = host
	res.port = int(port)
	res.ttl = parseTokenTTL(parsed.TokenTTLSeconds)
	res.acceptedAt = time.Now()
	return res
}

func (a *Allocator) postAccept(ctx context.Context, srv redisstore.ServerConfig, body AllocateRequest) acceptResult {
	dead := func(detail string) acceptResult {
		return acceptResult{outcome: acceptDead, detail: detail}
	}
	u, err := servers.ValidateAcceptURL(srv.AcceptURL)
	if err != nil {
		return dead(err.Error())
	}
	ctx, cancel := context.WithTimeout(ctx, a.acceptTimeout)
	defer cancel()

	addrs, err := servers.ResolveAllowed(ctx, u, a.cidrs)
	if err != nil {
		return dead(err.Error())
	}
	pinned := addrs[0].Unmap().String()
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	dialAddr := net.JoinHostPort(pinned, port)
	dialer := &net.Dialer{Timeout: a.acceptTimeout}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, dialAddr)
		},
		TLSHandshakeTimeout:   a.acceptTimeout,
		ResponseHeaderTimeout: a.acceptTimeout,
		DisableKeepAlives:     true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   a.acceptTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	body.PlayerCount = len(body.Players)
	payload, err := json.Marshal(body)
	if err != nil {
		return dead(fmt.Sprintf("encode accept request: %v", err))
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(srv.AcceptURL), bytes.NewReader(payload))
	if err != nil {
		return dead(fmt.Sprintf("create accept request: %v", err))
	}
	httpReq.Header.Set(servers.SecretHeader, a.secret)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")

	resp, err := client.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "Client.Timeout") {
			return dead("accept request timed out")
		}
		return dead("accept request connection failed")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAcceptBody+1))
	if err != nil {
		return dead("cannot read accept response")
	}
	if len(data) > maxAcceptBody {
		return dead("accept response is too large")
	}
	return classifyAccept(resp.StatusCode, data)
}
