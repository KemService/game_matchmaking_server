package director

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/httpx"
	"github.com/KemNetServices/game_matchmaking_server/internal/servers"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

const (
	reasonAcceptFail   = "accept_failed"
	reasonAcceptReject = "accept_rejected"

	maxAcceptBody = 64 << 10

	ErrorCodeServerFull    = "SERVER_FULL"
	ErrorCodeDraining      = "DRAINING"
	ErrorCodeInternalError = "INTERNAL_ERROR"
)

// AllocatePlayer supplies player data for the Accept callback.
type AllocatePlayer struct {
	PlayerID     string `json:"player_id,omitempty"`
	BotID        string `json:"bot_id,omitempty"`
	IsRoomMaster bool   `json:"is_room_master"`
	Team         int    `json:"team"`
	JoinToken    string `json:"join_token"`
	IsBot        bool   `json:"is_bot"`
	// UserData chỉ có với người chơi thật.
	UserData json.RawMessage `json:"user_data,omitempty"`
	// DataVersion được lưu theo trận để ghi user_data khi trận kết thúc, không gửi đi.
	DataVersion *int64 `json:"-"`
}

// AllocateRequest includes internal routing and the roster to admit.
type AllocateRequest struct {
	MatchID string
	GameID  string
	Mode    string
	Region  string
	Players []AllocatePlayer
	// GameCode là mã game trên user_service, dùng khi ghi user_data.
	GameCode string
}

type acceptPayload struct {
	Mode    string           `json:"mode"`
	MatchID string           `json:"match_id"`
	Players []AllocatePlayer `json:"players"`
}

type acceptResponse struct {
	ClientHost      string `json:"client_host"`
	ClientPort      int    `json:"client_port"`
	TokenTTLSeconds *int64 `json:"token_ttl_seconds"`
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
	SetServerUnresponsive(context.Context, *postgres.GameServer, bool) (bool, error)
	WithAdmission(context.Context, string, string, string, string, func(context.Context)) (bool, error)
	GetGameServer(ctx context.Context, serverID string) (*postgres.GameServer, error)
	SyncGameServerSnapshot(context.Context, func(context.Context, []postgres.GameServer) (int64, error)) (int64, error)
}

type allocationState interface {
	Cooldown(context.Context, string) (string, time.Duration, bool, error)
	SetCooldown(context.Context, string, string, time.Duration) error
	PublishConfigChanged(context.Context, redisstore.ConfigChangedEvent) error
	ReplaceServers(context.Context, []redisstore.ServerConfig) (int64, error)
	SetMatchActive(context.Context, string, redisstore.ActiveMatch) error
	ClearMatchActive(context.Context, string) error
}

type allocationCache interface {
	Servers() []redisstore.ServerConfig
	Reload(context.Context) error
}

// Allocator chọn Game Logic Server và hỏi máy chủ có nhận lobby hay không.
type Allocator struct {
	redis allocationState
	cache allocationCache
	db    ServerStore

	cidrs         []string
	acceptTimeout time.Duration
	cooldown      time.Duration
	logger        *slog.Logger
}

// NewAllocator tạo bộ chọn máy chủ.
func NewAllocator(redis *redisstore.Store, cache *configcache.Cache, db ServerStore, cidrs []string, acceptTimeout, cooldown time.Duration, logger *slog.Logger) *Allocator {
	if logger == nil {
		logger = slog.Default()
	}
	return &Allocator{
		redis: redis,
		cache: cache,
		db:    db,

		cidrs:         cidrs,
		acceptTimeout: acceptTimeout,
		cooldown:      cooldown,
		logger:        logger,
	}
}

// Candidate là máy chủ ứng viên.
type Candidate struct {
	Server redisstore.ServerConfig
}

// RankCandidates lọc máy chủ online đã duyệt, không tạm dừng, cùng game và region, bỏ máy chủ cooldown,
// rồi sắp theo server_id.
func RankCandidates(all []redisstore.ServerConfig, gameID, region string, cooldown map[string]bool) []Candidate {
	out := make([]Candidate, 0, len(all))
	for _, s := range all {
		if !s.IsOnline || s.Unresponsive || !s.IsApproved || s.AdmissionPaused || s.GameID != gameID || s.Region != region {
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

func (a *Allocator) candidates(ctx context.Context, gameID, region string) ([]Candidate, error) {
	all := a.cache.Servers()
	cooldown := make(map[string]bool)
	for _, s := range all {
		if !s.IsOnline || s.Unresponsive || !s.IsApproved || s.AdmissionPaused || s.GameID != gameID || s.Region != region {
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

// recordFailure đặt cooldown và đánh dấu unresponsive cho máy chủ trả lời Accept bằng lỗi.
func (a *Allocator) recordFailure(ctx context.Context, current *postgres.GameServer, reason string) {
	if a.cooldown > 0 {
		if err := a.redis.SetCooldown(ctx, current.ServerID, reason, a.cooldown); err != nil {
			a.logger.Warn("set server cooldown failed", "server_id", current.ServerID, "error", err.Error())
		}
	}
	a.logger.Warn("game server failure", "server_id", current.ServerID, "reason", reason)
	if err := a.markUnresponsive(ctx, current); err != nil {
		a.logger.Error("save server responsiveness failed", "server_id", current.ServerID, "error", err.Error())
	}
}

// markUnresponsive chặn cấp trận cho tới khi Ping thủ công thành công hoặc máy chủ báo /online.
func (a *Allocator) markUnresponsive(ctx context.Context, current *postgres.GameServer) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	changed, err := a.db.SetServerUnresponsive(ctx, current, true)
	if err != nil || !changed {
		return err
	}
	version, err := a.syncServerCache(ctx)
	if err != nil {
		return err
	}
	return a.redis.PublishConfigChanged(ctx, redisstore.ConfigChangedEvent{Entity: "server", ServerID: current.ServerID, Version: version})
}

// syncServerCache ghi lại mm:cfg:servers từ PostgreSQL và tăng version.
func (a *Allocator) syncServerCache(ctx context.Context) (int64, error) {
	return a.db.SyncGameServerSnapshot(ctx, func(ctx context.Context, list []postgres.GameServer) (int64, error) {
		out := make([]redisstore.ServerConfig, 0, len(list))
		for _, s := range list {
			out = append(out, redisstore.ServerConfig{
				ServerID:        s.ServerID,
				GameID:          s.GameID,
				Region:          s.Region,
				IsApproved:      s.IsApproved,
				AdmissionPaused: s.AdmissionPaused,
				HealthURL:       s.HealthURL,
				AcceptURL:       s.AcceptURL,
				IsOnline:        s.IsOnline,
				Unresponsive:    s.Unresponsive,
			})
		}
		return a.redis.ReplaceServers(ctx, out)
	})
}

// Allocate thử lần lượt các ứng viên. Trả về nil khi không có máy chủ nào cấp được phòng.
var ErrCustomMatchAllocationUnknown = errors.New("room allocation outcome unknown")

func (a *Allocator) Allocate(ctx context.Context, req AllocateRequest) (*Allocation, error) {
	return a.allocate(ctx, req, false)
}

func (a *Allocator) AllocateCustomMatch(ctx context.Context, req AllocateRequest) (*Allocation, error) {
	return a.allocate(ctx, req, true)
}

func (a *Allocator) allocate(ctx context.Context, req AllocateRequest, strict bool) (allocation *Allocation, err error) {
	defer func() {
		if allocation != nil {
			return
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if clearErr := a.redis.ClearMatchActive(cleanup, req.MatchID); clearErr != nil {
			a.logger.Warn("clear active match failed", "match_id", req.MatchID, "error", clearErr.Error())
		}
	}()
	versions := make(map[string]int64)
	for _, p := range req.Players {
		if !p.IsBot && p.DataVersion != nil {
			versions[p.PlayerID] = *p.DataVersion
		}
	}
	candidates, err := a.candidates(ctx, req.GameID, req.Region)
	if err != nil {
		return nil, err
	}
	for _, c := range candidates {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		srv := c.Server
		var result acceptResult
		current, err := a.db.GetGameServer(ctx, srv.ServerID)
		if err != nil || current.ServerSecret == "" {
			continue
		}
		// Ghi trước khi gửi Accept để không bỏ lỡ trận kết thúc ngay sau khi được nhận.
		if err := a.redis.SetMatchActive(ctx, req.MatchID, redisstore.ActiveMatch{ServerID: srv.ServerID, GameCode: req.GameCode, Versions: versions}); err != nil {
			return nil, err
		}
		sent, err := a.db.WithAdmission(ctx, srv.ServerID, srv.GameID, srv.Region, srv.AcceptURL, func(locked context.Context) {
			result = a.postAcceptWithSecret(locked, srv, req, current.ServerSecret)
		})
		if sent && result.unresponsive {
			stateErr := a.markUnresponsive(ctx, current)
			if stateErr != nil {
				a.logger.Error("save server responsiveness failed", "server_id", srv.ServerID)
				if !strict {
					return nil, stateErr
				}
			}
			if strict {
				return nil, ErrCustomMatchAllocationUnknown
			}
			continue
		}
		if err != nil {
			if !sent || result.outcome != acceptAccepted {
				if strict && sent && !result.rejected {
					return nil, ErrCustomMatchAllocationUnknown
				}
				return nil, err
			}
			// An accepted room must not be allocated again if releasing the lock fails.
			a.logger.Warn("admission transaction ended after accept", "server_id", srv.ServerID)
		}
		if !sent {
			continue
		}
		switch result.outcome {
		case acceptAccepted:
			return &Allocation{
				Server:          srv,
				Host:            result.host,
				Port:            result.port,
				TokenTTLSeconds: result.ttl,
				AcceptedAt:      result.acceptedAt,
			}, nil
		case acceptSkipped:
			a.logger.Info("accept rejected, trying next server", "server_id", srv.ServerID, "match_id", req.MatchID,
				"code", result.errorCode)
			continue
		case acceptBadAddress:
			if strict {
				return nil, ErrCustomMatchAllocationUnknown
			}
			a.logger.Warn("accept acceptance has invalid client address", "server_id", srv.ServerID, "match_id", req.MatchID,
				"error", result.detail)
			continue
		default:
			if strict && !result.rejected {
				return nil, ErrCustomMatchAllocationUnknown
			}
			// Director bị dừng giữa chừng thì không phải lỗi của máy chủ.
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if result.rejected {
				a.logger.Warn("accept rejected", "server_id", srv.ServerID, "match_id", req.MatchID,
					"code", result.errorCode, "http_status", result.status)
				a.recordFailure(ctx, current, reasonAcceptReject)
			} else {
				a.logger.Warn("accept request failed", "server_id", srv.ServerID, "match_id", req.MatchID,
					"error", result.detail, "http_status", result.status)
				a.recordFailure(ctx, current, reasonAcceptFail)
			}
			continue
		}
	}
	return nil, nil
}

type acceptResult struct {
	unresponsive bool
	outcome      acceptOutcome
	host         string
	port         int
	ttl          *int64
	acceptedAt   time.Time
	rejected     bool
	errorCode    string
	detail       string
	status       int
}

func classifyAccept(status int, body []byte) acceptResult {
	res := acceptResult{status: status, outcome: acceptDead}
	r, ok := httpx.DecodeServiceResponse(status, body)
	if !ok {
		res.detail = "invalid accept response"
		return res
	}
	if status != http.StatusOK {
		res.errorCode = r.Code
		res.rejected = true
		if r.Code == ErrorCodeServerFull || r.Code == ErrorCodeDraining {
			res.outcome = acceptSkipped
		}
		return res
	}
	var parsed acceptResponse
	if json.Unmarshal(r.Data, &parsed) != nil || strings.TrimSpace(parsed.ClientHost) == "" || utf8.RuneCountInString(parsed.ClientHost) > 255 || parsed.ClientPort < 1 || parsed.ClientPort > 65535 {
		res.outcome = acceptBadAddress
		res.detail = "invalid accept data or client address"
		return res
	}
	res.acceptedAt = time.Now()
	if ttl := parsed.TokenTTLSeconds; ttl != nil && (*ttl <= 0 || *ttl > math.MaxInt64-res.acceptedAt.Unix()) {
		res.detail = "invalid token lifetime"
		return res
	}
	res.outcome = acceptAccepted
	res.host = parsed.ClientHost
	res.port = parsed.ClientPort
	res.ttl = parsed.TokenTTLSeconds
	return res
}

func (a *Allocator) postAcceptWithSecret(ctx context.Context, srv redisstore.ServerConfig, body AllocateRequest, secret string) acceptResult {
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
		return acceptResult{outcome: acceptDead, detail: err.Error(), unresponsive: errors.Is(err, servers.ErrUnresponsive)}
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

	wire := acceptPayload{MatchID: body.MatchID, Mode: body.Mode, Players: body.Players}
	payload, err := json.Marshal(wire)
	if err != nil {
		return dead(fmt.Sprintf("encode accept request: %v", err))
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(srv.AcceptURL), bytes.NewReader(payload))
	if err != nil {
		return dead(fmt.Sprintf("create accept request: %v", err))
	}
	httpReq.Header.Set("Authorization", "Bearer "+secret)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")

	resp, err := client.Do(httpReq)
	if err != nil {
		return acceptResult{outcome: acceptDead, unresponsive: !errors.Is(err, context.Canceled)}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAcceptBody+1))
	if err != nil {
		return acceptResult{outcome: acceptDead, unresponsive: !errors.Is(err, context.Canceled)}
	}
	if len(data) > maxAcceptBody {
		return dead("accept response is too large")
	}
	return classifyAccept(resp.StatusCode, data)
}
