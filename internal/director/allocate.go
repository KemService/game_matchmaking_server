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
	"sort"
	"strings"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/servers"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

const (
	reasonHealthTimeout = "health_timeout"
	reasonHealthFailed  = "health_failed"
	reasonOverloaded    = "overloaded"
	reasonAllocateFail  = "allocate_failed"

	maxAllocateBody = 64 << 10
)

// AllocatePlayer là một người chơi trong request allocate.
type AllocatePlayer struct {
	UserID    string `json:"user_id"`
	Team      int    `json:"team"`
	JoinToken string `json:"join_token"`
	IsBot     bool   `json:"is_bot"`
}

// AllocateRequest là body của POST /internal/rooms/allocate.
type AllocateRequest struct {
	MatchID         string           `json:"match_id"`
	GameID          string           `json:"game_id"`
	Mode            string           `json:"mode"`
	Region          string           `json:"region"`
	Players         []AllocatePlayer `json:"players"`
	TokenTTLSeconds int              `json:"token_ttl_seconds"`
}

type allocateResponse struct {
	Accepted   *bool  `json:"accepted"`
	Reason     string `json:"reason"`
	ClientHost string `json:"client_host"`
	ClientPort int    `json:"client_port"`
	ServerHost string `json:"server_host"`
	ServerPort int    `json:"server_port"`
}

// Allocation là máy chủ đã cấp phòng thành công và địa chỉ client nhận được.
type Allocation struct {
	Server redisstore.ServerConfig
	Host   string
	Port   int
}

// ServerStore cập nhật trạng thái máy chủ trong PostgreSQL và ghi audit.
type ServerStore interface {
	GetGameServer(ctx context.Context, serverID string) (*postgres.GameServer, error)
	UpdateGameServerStatus(ctx context.Context, serverID, status string) (*postgres.GameServer, error)
	ListAllGameServers(ctx context.Context) ([]postgres.GameServer, error)
	InsertAuditLog(ctx context.Context, entry postgres.AuditLog) (int64, error)
}

// Allocator chọn Game Logic Server và gọi allocate.
type Allocator struct {
	redis            *redisstore.Store
	cache            *configcache.Cache
	db               ServerStore
	health           *servers.Checker
	secret           string
	cidrs            []string
	allocateTimeout  time.Duration
	cooldown         time.Duration
	offlineThreshold int64
	logger           *slog.Logger
}

// NewAllocator tạo bộ chọn máy chủ.
func NewAllocator(redis *redisstore.Store, cache *configcache.Cache, db ServerStore, health *servers.Checker, secret string, cidrs []string, allocateTimeout, cooldown time.Duration, offlineThreshold int, logger *slog.Logger) *Allocator {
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
		allocateTimeout:  allocateTimeout,
		cooldown:         cooldown,
		offlineThreshold: int64(offlineThreshold),
		logger:           logger,
	}
}

// Candidate là máy chủ ứng viên kèm số phòng dùng để sắp xếp.
type Candidate struct {
	Server       redisstore.ServerConfig
	CurrentRooms int
}

// RankCandidates lọc máy chủ enabled cùng game và region, bỏ máy chủ cooldown,
// rồi sắp theo current_rooms tăng dần. Bằng nhau thì sắp theo server_id.
func RankCandidates(all []redisstore.ServerConfig, gameID, region string, cooldown map[string]bool, rooms map[string]int) []Candidate {
	out := make([]Candidate, 0, len(all))
	for _, s := range all {
		if s.Status != "enabled" || s.GameID != gameID || s.Region != region {
			continue
		}
		if cooldown[s.ServerID] {
			continue
		}
		out = append(out, Candidate{Server: s, CurrentRooms: rooms[s.ServerID]})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CurrentRooms != out[j].CurrentRooms {
			return out[i].CurrentRooms < out[j].CurrentRooms
		}
		return out[i].Server.ServerID < out[j].Server.ServerID
	})
	return out
}

// ShouldMarkOffline cho biết lỗi liên tiếp có đưa máy chủ sang offline hay không.
// Chỉ máy chủ source=auto bị tự chuyển offline.
func ShouldMarkOffline(source string, failures, threshold int64) bool {
	return source == "auto" && threshold > 0 && failures >= threshold
}

// HealthFailureReason phân loại lỗi health thành lý do cooldown.
func HealthFailureReason(res servers.HealthResult) string {
	if res.Error != nil && strings.Contains(*res.Error, "timed out") {
		return reasonHealthTimeout
	}
	if res.Status != nil && (*res.Status == "overloaded" || *res.Status == "draining") {
		return reasonOverloaded
	}
	if res.CurrentRooms != nil && res.MaxRooms != nil && *res.CurrentRooms >= *res.MaxRooms {
		return reasonOverloaded
	}
	if res.OK && res.Status != nil && *res.Status != "ready" {
		return reasonOverloaded
	}
	return reasonHealthFailed
}

// HealthUsable cho biết kết quả health đủ điều kiện chọn máy chủ.
func HealthUsable(res servers.HealthResult) bool {
	if !res.OK || res.Status == nil || *res.Status != "ready" {
		return false
	}
	if res.CurrentRooms == nil || res.MaxRooms == nil {
		return false
	}
	return *res.CurrentRooms < *res.MaxRooms
}

func (a *Allocator) candidates(ctx context.Context, gameID, region string) ([]Candidate, error) {
	all := a.cache.Servers()
	cooldown := make(map[string]bool)
	rooms := make(map[string]int)
	for _, s := range all {
		if s.Status != "enabled" || s.GameID != gameID || s.Region != region {
			continue
		}
		_, _, active, err := a.redis.Cooldown(ctx, s.ServerID)
		if err != nil {
			return nil, err
		}
		cooldown[s.ServerID] = active
		data, err := a.redis.GetServerHealth(ctx, s.ServerID)
		if err != nil {
			if !errors.Is(err, redisstore.ErrNotFound) {
				return nil, err
			}
			continue
		}
		var health servers.HealthResult
		if err := json.Unmarshal(data, &health); err == nil && health.CurrentRooms != nil {
			rooms[s.ServerID] = *health.CurrentRooms
		}
	}
	return RankCandidates(all, gameID, region, cooldown, rooms), nil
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
	if current.Source != "auto" || current.Status != "enabled" {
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
			ServerID:   s.ServerID,
			GameID:     s.GameID,
			Region:     s.Region,
			Source:     s.Source,
			ClientHost: s.ClientHost,
			ClientPort: s.ClientPort,
			ControlURL: s.ControlURL,
			MaxRooms:   s.MaxRooms,
			Status:     s.Status,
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
		health := a.health.Check(ctx, srv.ControlURL, srv.ServerID, srv.GameID)
		a.saveHealth(ctx, srv.ServerID, health)
		if !HealthUsable(health) {
			a.recordFailure(ctx, srv, HealthFailureReason(health))
			continue
		}
		if err := a.redis.ResetFailures(ctx, srv.ServerID); err != nil {
			a.logger.Warn("reset server failures failed", "server_id", srv.ServerID, "error", err.Error())
		}

		resp, err := a.postAllocate(ctx, srv, req)
		if err != nil {
			a.logger.Warn("allocate request failed", "server_id", srv.ServerID, "match_id", req.MatchID, "error", err.Error())
			a.recordFailure(ctx, srv, reasonAllocateFail)
			continue
		}
		if err := a.redis.ResetFailures(ctx, srv.ServerID); err != nil {
			a.logger.Warn("reset server failures failed", "server_id", srv.ServerID, "error", err.Error())
		}
		host, port := srv.ClientHost, srv.ClientPort
		switch {
		case resp.ServerHost != "":
			host = resp.ServerHost
		case resp.ClientHost != "":
			host = resp.ClientHost
		}
		switch {
		case resp.ServerPort > 0:
			port = resp.ServerPort
		case resp.ClientPort > 0:
			port = resp.ClientPort
		}
		return &Allocation{Server: srv, Host: host, Port: port}, nil
	}
	return nil, nil
}

func (a *Allocator) postAllocate(ctx context.Context, srv redisstore.ServerConfig, body AllocateRequest) (*allocateResponse, error) {
	u, err := servers.ValidateControlURL(srv.ControlURL)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, a.allocateTimeout)
	defer cancel()

	addrs, err := servers.ResolveAllowed(ctx, u, a.cidrs)
	if err != nil {
		return nil, err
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
	dialer := &net.Dialer{Timeout: a.allocateTimeout}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, network, dialAddr)
		},
		TLSHandshakeTimeout:   a.allocateTimeout,
		ResponseHeaderTimeout: a.allocateTimeout,
		DisableKeepAlives:     true,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{
		Transport: transport,
		Timeout:   a.allocateTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("encode allocate request: %w", err)
	}
	target := strings.TrimRight(srv.ControlURL, "/") + "/internal/rooms/allocate"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create allocate request: %w", err)
	}
	httpReq.Header.Set(servers.SecretHeader, a.secret)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")

	resp, err := client.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "Client.Timeout") {
			return nil, errors.New("allocate request timed out")
		}
		return nil, errors.New("allocate request connection failed")
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAllocateBody))
	if err != nil {
		return nil, errors.New("cannot read allocate response")
	}
	var parsed allocateResponse
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("allocate response is not valid JSON (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("allocate endpoint returned HTTP %d", resp.StatusCode)
	}
	if parsed.Accepted == nil || !*parsed.Accepted {
		reason := parsed.Reason
		if reason == "" {
			reason = "rejected"
		}
		return nil, fmt.Errorf("allocate rejected: %s", reason)
	}
	return &parsed, nil
}
