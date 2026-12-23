package redisstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	defaultTimeout = 3 * time.Second
	healthTTL      = 24 * time.Hour

	rateLimitScript = `
local n = redis.call("INCR", KEYS[1])
if n == 1 then
  redis.call("EXPIRE", KEYS[1], ARGV[1])
end
return n`

	compareDeleteScript = `
if redis.call("GET", KEYS[1]) == ARGV[1] then
  return redis.call("DEL", KEYS[1])
end
return 0`

	restoreGameScript = `
if redis.call("EXISTS", KEYS[1]) == 0 then
  redis.call("SET", KEYS[1], ARGV[1])
  if ARGV[2] == "enabled" then
    redis.call("SADD", KEYS[2], ARGV[3])
  end
  return 1
end
return 0`
)

// ErrNotFound được trả về khi key không tồn tại.
var ErrNotFound = errors.New("redisstore: not found")

// Options là thông tin kết nối Redis.
type Options struct {
	Addr     string
	Username string
	Password string
	DB       int
}

// Store thao tác trên Redis.
type Store struct {
	client *redis.Client
}

// New tạo client Redis với username, password và DB từ cấu hình.
func New(opts Options) *Store {
	client := redis.NewClient(&redis.Options{
		Addr:     opts.Addr,
		Username: opts.Username,
		Password: opts.Password,
		DB:       opts.DB,
	})
	return &Store{client: client}
}

// NewWithClient dùng client có sẵn, chủ yếu cho test.
func NewWithClient(client *redis.Client) *Store {
	return &Store{client: client}
}

// Client trả về client go-redis bên dưới.
func (s *Store) Client() *redis.Client {
	return s.client
}

// Ping kiểm tra Redis còn phản hồi, dùng cho /readyz.
func (s *Store) Ping(ctx context.Context) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if err := s.client.Ping(ctx).Err(); err != nil {
		return fmt.Errorf("ping redis: %w", err)
	}
	return nil
}

// Close đóng client.
func (s *Store) Close() error {
	return s.client.Close()
}

func withTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, d)
}

func redisErr(op string, err error) error {
	if errors.Is(err, redis.Nil) {
		return ErrNotFound
	}
	return fmt.Errorf("%s: %w", op, err)
}

// ---------------------------------------------------------------------------
// Cache cấu hình
// ---------------------------------------------------------------------------

// GameConfig là nội dung JSON của mm:cfg:game:{game_id}.
type GameConfig struct {
	SoloMatchDisabled  bool            `json:"auto_match_disabled"`
	CustomMatchEnabled bool            `json:"rooms_enabled"`
	TeamMatchModes     json.RawMessage `json:"team_match_modes,omitempty"`
	CustomMatchModes   json.RawMessage `json:"room_modes"`
	GameID             string          `json:"game_id"`
	GameCode           string          `json:"game_code"`
	Name               string          `json:"name"`
	Status             string          `json:"status"`
	Modes              json.RawMessage `json:"modes"`
	UpdatedAt          time.Time       `json:"updated_at"`
}

// ServerConfig là nội dung JSON của mỗi field trong mm:cfg:servers.
type ServerConfig struct {
	ServerID        string `json:"server_id"`
	GameID          string `json:"game_id"`
	Region          string `json:"region"`
	IsApproved      bool   `json:"is_approved"`
	AdmissionPaused bool   `json:"admission_paused"`
	HealthURL       string `json:"health_url"`
	AcceptURL       string `json:"accept_url"`
	Status          string `json:"status"`
}

// ConfigChangedEvent là payload của mm:events:config.changed.
type ConfigChangedEvent struct {
	Entity   string `json:"entity"`
	GameID   string `json:"game_id,omitempty"`
	ServerID string `json:"server_id,omitempty"`
	Version  int64  `json:"version"`
	At       int64  `json:"at"`
}

// SetGameConfig ghi mm:cfg:game:{game_id}, cập nhật mm:cfg:games:enabled và tăng mm:cfg:version.
func (s *Store) SetGameConfig(ctx context.Context, g GameConfig) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	data, err := json.Marshal(g)
	if err != nil {
		return 0, fmt.Errorf("encode game config: %w", err)
	}
	pipe := s.client.TxPipeline()
	pipe.Set(ctx, KeyGameConfig(g.GameID), data, 0)
	if g.Status == "enabled" {
		pipe.SAdd(ctx, KeyEnabledGames, g.GameID)
	} else {
		pipe.SRem(ctx, KeyEnabledGames, g.GameID)
	}
	version := pipe.Incr(ctx, KeyConfigVersion)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, redisErr("set game config", err)
	}
	return version.Val(), nil
}

// DeleteGameConfig xóa cấu hình game khỏi cache và tăng mm:cfg:version.
func (s *Store) DeleteGameConfig(ctx context.Context, gameID string) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	pipe := s.client.TxPipeline()
	pipe.Del(ctx, KeyGameConfig(gameID))
	pipe.SRem(ctx, KeyEnabledGames, gameID)
	version := pipe.Incr(ctx, KeyConfigVersion)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, redisErr("delete game config", err)
	}
	return version.Val(), nil
}

// GetGameConfig đọc mm:cfg:game:{game_id}.
func (s *Store) GetGameConfig(ctx context.Context, gameID string) (*GameConfig, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	data, err := s.client.Get(ctx, KeyGameConfig(gameID)).Bytes()
	if err != nil {
		return nil, redisErr("get game config", err)
	}
	var g GameConfig
	if err := json.Unmarshal(data, &g); err != nil {
		return nil, fmt.Errorf("decode game config: %w", err)
	}
	return &g, nil
}

// ListGameConfigs đọc mọi key mm:cfg:game:*. Trả về danh sách và cho biết có key nào hay không.
func (s *Store) ListGameConfigs(ctx context.Context) ([]GameConfig, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	var keys []string
	iter := s.client.Scan(ctx, 0, PatternGameConfig, 200).Iterator()
	for iter.Next(ctx) {
		keys = append(keys, iter.Val())
	}
	if err := iter.Err(); err != nil {
		return nil, redisErr("scan game configs", err)
	}
	out := make([]GameConfig, 0, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	values, err := s.client.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, redisErr("get game configs", err)
	}
	for _, v := range values {
		str, ok := v.(string)
		if !ok {
			continue
		}
		var g GameConfig
		if err := json.Unmarshal([]byte(str), &g); err != nil {
			return nil, fmt.Errorf("decode game config: %w", err)
		}
		out = append(out, g)
	}
	return out, nil
}

// EnabledGames trả về các game_id trong mm:cfg:games:enabled.
func (s *Store) EnabledGames(ctx context.Context) ([]string, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	ids, err := s.client.SMembers(ctx, KeyEnabledGames).Result()
	if err != nil {
		return nil, redisErr("get enabled games", err)
	}
	return ids, nil
}

// RestoreGameConfig ghi lại cấu hình game từ PostgreSQL khi Redis thiếu key.
// Nếu key đã tồn tại thì giữ nguyên giá trị hiện có.
func (s *Store) RestoreGameConfig(ctx context.Context, g GameConfig) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	data, err := json.Marshal(g)
	if err != nil {
		return fmt.Errorf("encode game config: %w", err)
	}
	if err := s.client.Eval(ctx, restoreGameScript,
		[]string{KeyGameConfig(g.GameID), KeyEnabledGames},
		data, g.Status, g.GameID,
	).Err(); err != nil {
		return redisErr("restore game config", err)
	}
	return nil
}

// ReplaceServers dựng lại toàn bộ mm:cfg:servers và tăng mm:cfg:version.
func (s *Store) ReplaceServers(ctx context.Context, servers []ServerConfig) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	fields := make(map[string]any, len(servers))
	for _, srv := range servers {
		data, err := json.Marshal(srv)
		if err != nil {
			return 0, fmt.Errorf("encode server config: %w", err)
		}
		fields[srv.ServerID] = data
	}
	pipe := s.client.TxPipeline()
	pipe.Del(ctx, KeyServers)
	if len(fields) > 0 {
		pipe.HSet(ctx, KeyServers, fields)
	}
	version := pipe.Incr(ctx, KeyConfigVersion)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, redisErr("replace servers", err)
	}
	return version.Val(), nil
}

// RestoreServers ghi lại mm:cfg:servers từ PostgreSQL khi key chưa tồn tại.
func (s *Store) RestoreServers(ctx context.Context, servers []ServerConfig) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	exists, err := s.client.Exists(ctx, KeyServers).Result()
	if err != nil {
		return redisErr("check servers cache", err)
	}
	if exists > 0 || len(servers) == 0 {
		return nil
	}
	fields := make(map[string]any, len(servers))
	for _, srv := range servers {
		data, err := json.Marshal(srv)
		if err != nil {
			return fmt.Errorf("encode server config: %w", err)
		}
		fields[srv.ServerID] = data
	}
	// HSETNX từng field để không ghi đè field vừa được admin-api ghi.
	pipe := s.client.TxPipeline()
	for id, data := range fields {
		pipe.HSetNX(ctx, KeyServers, id, data)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return redisErr("restore servers", err)
	}
	return nil
}

// ListServers đọc toàn bộ mm:cfg:servers. found=false khi key không tồn tại.
func (s *Store) ListServers(ctx context.Context) (servers []ServerConfig, found bool, err error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	exists, err := s.client.Exists(ctx, KeyServers).Result()
	if err != nil {
		return nil, false, redisErr("check servers cache", err)
	}
	values, err := s.client.HGetAll(ctx, KeyServers).Result()
	if err != nil {
		return nil, false, redisErr("get servers", err)
	}
	out := make([]ServerConfig, 0, len(values))
	for _, raw := range values {
		var srv ServerConfig
		if err := json.Unmarshal([]byte(raw), &srv); err != nil {
			return nil, false, fmt.Errorf("decode server config: %w", err)
		}
		out = append(out, srv)
	}
	return out, exists > 0, nil
}

// ConfigVersion đọc mm:cfg:version. Key chưa có thì trả về 0.
func (s *Store) ConfigVersion(ctx context.Context) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	v, err := s.client.Get(ctx, KeyConfigVersion).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	if err != nil {
		return 0, redisErr("get config version", err)
	}
	return v, nil
}

// IncrConfigVersion tăng mm:cfg:version.
func (s *Store) IncrConfigVersion(ctx context.Context) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	v, err := s.client.Incr(ctx, KeyConfigVersion).Result()
	if err != nil {
		return 0, redisErr("increment config version", err)
	}
	return v, nil
}

// PublishConfigChanged publish sự kiện lên mm:events:config.changed.
func (s *Store) PublishConfigChanged(ctx context.Context, event ConfigChangedEvent) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if event.At == 0 {
		event.At = time.Now().Unix()
	}
	data, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("encode config event: %w", err)
	}
	if err := s.client.Publish(ctx, ChannelConfigChanged, data).Err(); err != nil {
		return redisErr("publish config changed", err)
	}
	return nil
}

// SubscribeConfigChanged subscribe mm:events:config.changed.
// Hàm trả về khi đăng ký đã được Redis xác nhận.
func (s *Store) SubscribeConfigChanged(ctx context.Context) (*redis.PubSub, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	sub := s.client.Subscribe(ctx, ChannelConfigChanged)
	if _, err := sub.Receive(ctx); err != nil {
		if closeErr := sub.Close(); closeErr != nil {
			return nil, fmt.Errorf("subscribe config changed: %w (close: %v)", err, closeErr)
		}
		return nil, redisErr("subscribe config changed", err)
	}
	return sub, nil
}

// PublishMatchResult publish kết quả lên mm:match:result:{ticket_id}.
func (s *Store) PublishMatchResult(ctx context.Context, ticketID string, payload []byte) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if err := s.client.Publish(ctx, ChannelMatchResult(ticketID), payload).Err(); err != nil {
		return redisErr("publish match result", err)
	}
	return nil
}

// SubscribeMatchResult subscribe mm:match:result:{ticket_id}.
func (s *Store) SubscribeMatchResult(ctx context.Context, ticketID string) (*redis.PubSub, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	sub := s.client.Subscribe(ctx, ChannelMatchResult(ticketID))
	if _, err := sub.Receive(ctx); err != nil {
		if closeErr := sub.Close(); closeErr != nil {
			return nil, fmt.Errorf("subscribe match result: %w (close: %v)", err, closeErr)
		}
		return nil, redisErr("subscribe match result", err)
	}
	return sub, nil
}

// ---------------------------------------------------------------------------
// Khóa ticket của user
// ---------------------------------------------------------------------------

// AcquireUserTicket tạo mm:user_ticket:{game_id}:{user_id} bằng SET NX với TTL.
// Trả về false nếu user đã có ticket cho game này.
func (s *Store) AcquireUserTicket(ctx context.Context, gameID, userID, ticketID string, ttl time.Duration) (bool, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	ok, err := s.client.SetNX(ctx, KeyUserTicket(gameID, userID), ticketID, ttl).Result()
	if err != nil {
		return false, redisErr("acquire user ticket", err)
	}
	return ok, nil
}

// GetUserTicket đọc public ticket_id đang giữ khóa của user.
func (s *Store) GetUserTicket(ctx context.Context, gameID, userID string) (string, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	v, err := s.client.Get(ctx, KeyUserTicket(gameID, userID)).Result()
	if err != nil {
		return "", redisErr("get user ticket", err)
	}
	return v, nil
}

// ReleaseUserTicket xóa khóa user chỉ khi giá trị vẫn là ticketID.
func (s *Store) ReleaseUserTicket(ctx context.Context, gameID, userID, ticketID string) (bool, error) {
	return s.compareDelete(ctx, KeyUserTicket(gameID, userID), ticketID)
}

func (s *Store) compareDelete(ctx context.Context, key, value string) (bool, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	n, err := s.client.Eval(ctx, compareDeleteScript, []string{key}, value).Int64()
	if err != nil {
		return false, redisErr("compare and delete", err)
	}
	return n == 1, nil
}

// ---------------------------------------------------------------------------
// Rate limit
// ---------------------------------------------------------------------------

// RateLimit tăng bộ đếm bằng INCR và đặt EXPIRE 120 khi bộ đếm vừa được tạo.
// allowed=false khi số lần vượt limit.
func (s *Store) RateLimit(ctx context.Context, key string, limit int) (count int64, allowed bool, err error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	n, err := s.client.Eval(ctx, rateLimitScript, []string{key}, RateLimitTTLSeconds).Int64()
	if err != nil {
		return 0, false, redisErr("rate limit", err)
	}
	return n, n <= int64(limit), nil
}

// IncrementLoginFailure tăng bộ đếm đăng nhập sai và đặt TTL bằng cửa sổ đăng nhập ở lần sai đầu.
func (s *Store) IncrementLoginFailure(ctx context.Context, usernameLower, ip string, window time.Duration) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	seconds := int64(window / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	n, err := s.client.Eval(ctx, rateLimitScript, []string{KeyAdminLoginFail(usernameLower, ip)}, seconds).Int64()
	if err != nil {
		return 0, redisErr("increment login failure", err)
	}
	return n, nil
}

// LoginFailures đọc số lần đăng nhập sai.
func (s *Store) LoginFailures(ctx context.Context, usernameLower, ip string) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	n, err := s.client.Get(ctx, KeyAdminLoginFail(usernameLower, ip)).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	if err != nil {
		return 0, redisErr("get login failures", err)
	}
	return n, nil
}

// ClearLoginFailures xóa bộ đếm đăng nhập sai.
func (s *Store) ClearLoginFailures(ctx context.Context, usernameLower, ip string) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if err := s.client.Del(ctx, KeyAdminLoginFail(usernameLower, ip)).Err(); err != nil {
		return redisErr("clear login failures", err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Máy chủ: cooldown, bộ đếm lỗi, health
// ---------------------------------------------------------------------------

// SetCooldown đặt mm:server:cooldown:{server_id} với TTL.
func (s *Store) SetCooldown(ctx context.Context, serverID, reason string, ttl time.Duration) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if err := s.client.Set(ctx, KeyServerCooldown(serverID), reason, ttl).Err(); err != nil {
		return redisErr("set cooldown", err)
	}
	return nil
}

// Cooldown trả về lý do cooldown và thời gian còn lại. active=false nếu máy chủ không cooldown.
func (s *Store) Cooldown(ctx context.Context, serverID string) (reason string, remaining time.Duration, active bool, err error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	key := KeyServerCooldown(serverID)
	reason, err = s.client.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return "", 0, false, nil
	}
	if err != nil {
		return "", 0, false, redisErr("get cooldown", err)
	}
	remaining, err = s.client.PTTL(ctx, key).Result()
	if err != nil {
		return "", 0, false, redisErr("get cooldown ttl", err)
	}
	if remaining < 0 {
		remaining = 0
	}
	return reason, remaining, true, nil
}

// ClearCooldown xóa cooldown của máy chủ.
func (s *Store) ClearCooldown(ctx context.Context, serverID string) error {
	return s.del(ctx, "clear cooldown", KeyServerCooldown(serverID))
}

// IncrementFailures tăng số lần lỗi liên tiếp.
func (s *Store) IncrementFailures(ctx context.Context, serverID string) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	n, err := s.client.Incr(ctx, KeyServerFailures(serverID)).Result()
	if err != nil {
		return 0, redisErr("increment failures", err)
	}
	return n, nil
}

// Failures đọc số lần lỗi liên tiếp.
func (s *Store) Failures(ctx context.Context, serverID string) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	n, err := s.client.Get(ctx, KeyServerFailures(serverID)).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	if err != nil {
		return 0, redisErr("get failures", err)
	}
	return n, nil
}

// ResetFailures đưa bộ đếm lỗi về 0.
func (s *Store) ResetFailures(ctx context.Context, serverID string) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if err := s.client.Set(ctx, KeyServerFailures(serverID), 0, 0).Err(); err != nil {
		return redisErr("reset failures", err)
	}
	return nil
}

// SetServerHealth lưu HealthResult gần nhất với TTL 24h.
func (s *Store) SetServerHealth(ctx context.Context, serverID string, health []byte) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if err := s.client.Set(ctx, KeyServerHealth(serverID), health, healthTTL).Err(); err != nil {
		return redisErr("set server health", err)
	}
	return nil
}

// GetServerHealth đọc HealthResult gần nhất.
func (s *Store) GetServerHealth(ctx context.Context, serverID string) ([]byte, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	data, err := s.client.Get(ctx, KeyServerHealth(serverID)).Bytes()
	if err != nil {
		return nil, redisErr("get server health", err)
	}
	return data, nil
}

// DeleteServerState xóa cooldown, bộ đếm lỗi và health của máy chủ đã bị xóa.
func (s *Store) DeleteServerState(ctx context.Context, serverID string) error {
	return s.del(ctx, "delete server state",
		KeyServerCooldown(serverID), KeyServerFailures(serverID), KeyServerHealth(serverID))
}

func (s *Store) del(ctx context.Context, op string, keys ...string) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if err := s.client.Del(ctx, keys...).Err(); err != nil {
		return redisErr(op, err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Session Admin
// ---------------------------------------------------------------------------

// AdminSession là nội dung JSON của mm:admin:session:{hash}.
type AdminSession struct {
	AdminID   string    `json:"admin_id"`
	Username  string    `json:"username"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"created_at"`
}

// SaveAdminSession lưu session theo hash của token và thêm hash vào tập session của tài khoản.
func (s *Store) SaveAdminSession(ctx context.Context, sessionToken string, session AdminSession, ttl time.Duration) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	data, err := json.Marshal(session)
	if err != nil {
		return fmt.Errorf("encode admin session: %w", err)
	}
	hash := SessionHash(sessionToken)
	pipe := s.client.TxPipeline()
	pipe.Set(ctx, KeyAdminSessionByHash(hash), data, ttl)
	pipe.SAdd(ctx, KeyAdminSessionsByUser(session.AdminID), hash)
	pipe.Expire(ctx, KeyAdminSessionsByUser(session.AdminID), ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return redisErr("save admin session", err)
	}
	return nil
}

// GetAdminSession đọc session và gia hạn TTL khi session còn hiệu lực.
func (s *Store) GetAdminSession(ctx context.Context, sessionToken string, ttl time.Duration) (*AdminSession, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	key := KeyAdminSession(sessionToken)
	data, err := s.client.Get(ctx, key).Bytes()
	if err != nil {
		return nil, redisErr("get admin session", err)
	}
	var session AdminSession
	if err := json.Unmarshal(data, &session); err != nil {
		return nil, fmt.Errorf("decode admin session: %w", err)
	}
	pipe := s.client.TxPipeline()
	pipe.Expire(ctx, key, ttl)
	pipe.Expire(ctx, KeyAdminSessionsByUser(session.AdminID), ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, redisErr("extend admin session", err)
	}
	return &session, nil
}

// DeleteAdminSession xóa một session.
func (s *Store) DeleteAdminSession(ctx context.Context, sessionToken string) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	hash := SessionHash(sessionToken)
	key := KeyAdminSessionByHash(hash)
	data, err := s.client.Get(ctx, key).Bytes()
	if err != nil && !errors.Is(err, redis.Nil) {
		return redisErr("get admin session", err)
	}
	pipe := s.client.TxPipeline()
	pipe.Del(ctx, key)
	if err == nil {
		var session AdminSession
		if jsonErr := json.Unmarshal(data, &session); jsonErr == nil {
			pipe.SRem(ctx, KeyAdminSessionsByUser(session.AdminID), hash)
		}
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return redisErr("delete admin session", err)
	}
	return nil
}

// DeleteOtherAdminSessions xóa mọi session của tài khoản, giữ lại session hiện tại nếu keepToken khác rỗng.
func (s *Store) DeleteOtherAdminSessions(ctx context.Context, adminID, keepToken string) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	setKey := KeyAdminSessionsByUser(adminID)
	hashes, err := s.client.SMembers(ctx, setKey).Result()
	if err != nil {
		return redisErr("list admin sessions", err)
	}
	keep := ""
	if keepToken != "" {
		keep = SessionHash(keepToken)
	}
	pipe := s.client.TxPipeline()
	for _, h := range hashes {
		if h == keep {
			continue
		}
		pipe.Del(ctx, KeyAdminSessionByHash(h))
		pipe.SRem(ctx, setKey, h)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return redisErr("delete admin sessions", err)
	}
	return nil
}

// ---------------------------------------------------------------------------
// Trạng thái ticket
// ---------------------------------------------------------------------------

// SaveTicketHash ghi các field của mm:ticket:{ticket_id} và đặt TTL.
func (s *Store) SaveTicketHash(ctx context.Context, ticketID string, fields map[string]string, ttl time.Duration) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	values := make(map[string]any, len(fields))
	for k, v := range fields {
		values[k] = v
	}
	key := KeyTicket(ticketID)
	pipe := s.client.TxPipeline()
	pipe.HSet(ctx, key, values)
	pipe.Expire(ctx, key, ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return redisErr("save ticket", err)
	}
	return nil
}

// GetTicketHash đọc mm:ticket:{ticket_id}.
func (s *Store) GetTicketHash(ctx context.Context, ticketID string) (map[string]string, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	fields, err := s.client.HGetAll(ctx, KeyTicket(ticketID)).Result()
	if err != nil {
		return nil, redisErr("get ticket", err)
	}
	if len(fields) == 0 {
		return nil, ErrNotFound
	}
	return fields, nil
}

// SetTicketFields cập nhật một số field của ticket và giữ TTL hiện có.
func (s *Store) SetTicketFields(ctx context.Context, ticketID string, fields map[string]string) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	values := make(map[string]any, len(fields))
	for k, v := range fields {
		values[k] = v
	}
	if err := s.client.HSet(ctx, KeyTicket(ticketID), values).Err(); err != nil {
		return redisErr("update ticket", err)
	}
	return nil
}

// DeleteTicketFields xóa một số field của ticket.
func (s *Store) DeleteTicketFields(ctx context.Context, ticketID string, fields ...string) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if err := s.client.HDel(ctx, KeyTicket(ticketID), fields...).Err(); err != nil {
		return redisErr("delete ticket fields", err)
	}
	return nil
}

// SetTicketFieldNX đặt field chỉ khi field chưa có.
func (s *Store) SetTicketFieldNX(ctx context.Context, ticketID, field, value string) (bool, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	ok, err := s.client.HSetNX(ctx, KeyTicket(ticketID), field, value).Result()
	if err != nil {
		return false, redisErr("set ticket field", err)
	}
	return ok, nil
}

// DeleteTicket xóa mm:ticket:{ticket_id}.
func (s *Store) DeleteTicket(ctx context.Context, ticketID string) error {
	return s.del(ctx, "delete ticket", KeyTicket(ticketID))
}

// SetOMTicketMapping lưu mm:ticket:om:{om_ticket_id} = public ticket_id.
func (s *Store) SetOMTicketMapping(ctx context.Context, omTicketID, ticketID string, ttl time.Duration) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if err := s.client.Set(ctx, KeyTicketOM(omTicketID), ticketID, ttl).Err(); err != nil {
		return redisErr("set om ticket mapping", err)
	}
	return nil
}

// GetTicketIDByOM tra public ticket_id từ id ticket của Open Match.
func (s *Store) GetTicketIDByOM(ctx context.Context, omTicketID string) (string, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	v, err := s.client.Get(ctx, KeyTicketOM(omTicketID)).Result()
	if err != nil {
		return "", redisErr("get om ticket mapping", err)
	}
	return v, nil
}

// DeleteOMTicketMapping xóa ánh xạ từ id ticket của Open Match.
func (s *Store) DeleteOMTicketMapping(ctx context.Context, omTicketID string) error {
	return s.del(ctx, "delete om ticket mapping", KeyTicketOM(omTicketID))
}

// NextInviteSequence allocates a non-expiring sequence shared by all frontends.
func (s *Store) NextInviteSequence(ctx context.Context, gameID string, prefix byte) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	return s.client.Incr(ctx, "mm:invite:sequence:"+string(prefix)+":"+gameID).Result()
}

// NextQueueSequence establishes admission order across frontend instances.
func (s *Store) NextQueueSequence(ctx context.Context, gameID, mode, region string) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	return s.client.Incr(ctx, "mm:queue:sequence:"+QueueMember(gameID, mode, region)).Result()
}

// AddWaitingTicket thêm ticket vào mm:tickets:waiting với score là queued_at.
func (s *Store) AddWaitingTicket(ctx context.Context, ticketID string, queuedAt int64) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if err := s.client.ZAdd(ctx, KeyWaitingTickets, redis.Z{Score: float64(queuedAt), Member: ticketID}).Err(); err != nil {
		return redisErr("add waiting ticket", err)
	}
	return nil
}

// RemoveWaitingTicket xóa ticket khỏi mm:tickets:waiting.
func (s *Store) RemoveWaitingTicket(ctx context.Context, ticketIDs ...string) error {
	if len(ticketIDs) == 0 {
		return nil
	}
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	members := make([]any, len(ticketIDs))
	for i, id := range ticketIDs {
		members[i] = id
	}
	if err := s.client.ZRem(ctx, KeyWaitingTickets, members...).Err(); err != nil {
		return redisErr("remove waiting ticket", err)
	}
	return nil
}

// WaitingTicket là một member của mm:tickets:waiting.
type WaitingTicket struct {
	TicketID string
	QueuedAt int64
}

// ListWaitingTickets đọc toàn bộ ticket đang chờ theo queued_at tăng dần.
func (s *Store) ListWaitingTickets(ctx context.Context) ([]WaitingTicket, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	items, err := s.client.ZRangeWithScores(ctx, KeyWaitingTickets, 0, -1).Result()
	if err != nil {
		return nil, redisErr("list waiting tickets", err)
	}
	out := make([]WaitingTicket, 0, len(items))
	for _, z := range items {
		id, ok := z.Member.(string)
		if !ok {
			id = fmt.Sprint(z.Member)
		}
		out = append(out, WaitingTicket{TicketID: id, QueuedAt: int64(z.Score)})
	}
	return out, nil
}

// CountWaitingTickets đếm ticket trong mm:tickets:waiting.
func (s *Store) CountWaitingTickets(ctx context.Context) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	n, err := s.client.ZCard(ctx, KeyWaitingTickets).Result()
	if err != nil {
		return 0, redisErr("count waiting tickets", err)
	}
	return n, nil
}

// AddActiveQueue thêm "{game_id}|{mode}|{region}" vào mm:queues:active.
func (s *Store) AddActiveQueue(ctx context.Context, gameID, mode, region string) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if err := s.client.SAdd(ctx, KeyActiveQueues, QueueMember(gameID, mode, region)).Err(); err != nil {
		return redisErr("add active queue", err)
	}
	return nil
}

// RemoveActiveQueue bỏ một hàng đợi khỏi mm:queues:active.
func (s *Store) RemoveActiveQueue(ctx context.Context, gameID, mode, region string) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if err := s.client.SRem(ctx, KeyActiveQueues, QueueMember(gameID, mode, region)).Err(); err != nil {
		return redisErr("remove active queue", err)
	}
	return nil
}

// ListActiveQueues đọc mm:queues:active.
func (s *Store) ListActiveQueues(ctx context.Context) ([]string, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	members, err := s.client.SMembers(ctx, KeyActiveQueues).Result()
	if err != nil {
		return nil, redisErr("list active queues", err)
	}
	return members, nil
}

// ParseQueueMember tách member "{game_id}|{mode}|{region}".
func ParseQueueMember(member string) (gameID, mode, region string, ok bool) {
	parts := strings.Split(member, "|")
	if len(parts) != 3 {
		return "", "", "", false
	}
	return parts[0], parts[1], parts[2], true
}

// ---------------------------------------------------------------------------
// Thống kê và khóa của director
// ---------------------------------------------------------------------------

// IncrementMatchesCreated tăng mm:stats:matches_created_total.
func (s *Store) IncrementMatchesCreated(ctx context.Context) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	n, err := s.client.Incr(ctx, KeyMatchesCreatedTotal).Result()
	if err != nil {
		return 0, redisErr("increment matches created", err)
	}
	return n, nil
}

// MatchesCreated đọc mm:stats:matches_created_total.
func (s *Store) MatchesCreated(ctx context.Context) (int64, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	n, err := s.client.Get(ctx, KeyMatchesCreatedTotal).Int64()
	if errors.Is(err, redis.Nil) {
		return 0, nil
	}
	if err != nil {
		return 0, redisErr("get matches created", err)
	}
	return n, nil
}

// AcquireLock lấy khóa bằng SET NX PX.
func (s *Store) AcquireLock(ctx context.Context, key, owner string, ttl time.Duration) (bool, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	ok, err := s.client.SetNX(ctx, key, owner, ttl).Result()
	if err != nil {
		return false, redisErr("acquire lock", err)
	}
	return ok, nil
}

// ReleaseLock nhả khóa chỉ khi giá trị vẫn là owner.
func (s *Store) ReleaseLock(ctx context.Context, key, owner string) (bool, error) {
	return s.compareDelete(ctx, key, owner)
}

// FormatInt chuyển số sang chuỗi để lưu trong hash.
func FormatInt(n int64) string {
	return strconv.FormatInt(n, 10)
}
