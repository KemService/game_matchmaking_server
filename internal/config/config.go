// Package config đọc cấu hình từ biến môi trường theo DATABASE_AND_CONFIG.md mục 4.
package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

// Config chứa toàn bộ biến môi trường mà các service Go có thể dùng.
// Mỗi hàm Load chỉ kiểm tra các biến bắt buộc của service tương ứng.
type Config struct {
	LogLevel                string
	DefaultRegion           string
	ConfigResyncIntervalSec int

	DatabaseURL      string
	DBMigrateOnStart bool

	RedisAddr     string
	RedisUsername string
	RedisPassword string
	RedisDB       int

	OMCoreAddr string
	MMFAddr    string

	FrontendHTTPAddr     string
	FrontendPort         int
	AuthMode             string
	UserServiceAddr      string
	UserServiceTLS       bool
	UserServiceTimeoutMS int
	MockAuthDefaultMMR   float64
	RateLimitIPPerMin    int
	RateLimitUserPerMin  int
	TicketStateTTLSec    int
	WSMaxMessageBytes    int64
	WSIdleTimeoutSec     int
	WSAllowedOrigins     string
	TrustProxyHeaders    bool

	AdminAPIHTTPAddr                string
	AdminInitUser                   string
	AdminInitPassword               string
	AdminSessionTTLMin              int
	AdminCookieSecure               bool
	AdminLoginMaxFailures           int
	AdminLoginWindowSec             int
	RegistrationAllowedControlCIDRs []string
	RegistrationRateLimitIPPerMin   int

	MMFGRPCAddr string
	MMFHTTPAddr string

	DirectorHTTPAddr              string
	DirectorIntervalMS            int
	GameServerSecret              string
	HealthcheckTimeoutMS          int
	AllocateTimeoutMS             int
	ServerCooldownSec             int
	ServerOfflineFailureThreshold int
	JoinTokenTTLSec               int
	NoServerRequeueGraceSec       int

	ServerID                string
	GameID                  string
	Region                  string
	ClientHost              string
	ClientPort              int
	ControlListenAddr       string
	ControlURL              string
	MaxRooms                int
	MatchmakingRegisterURL  string
	MMRegistrationKey       string
	RegisterRetryMax        int
	DeregisterOnShutdown    bool
	MockGSClientListenAddr  string
	MockGSForceHealthStatus string
}

type loader struct {
	cfg  Config
	errs []error
}

func (l *loader) fail(format string, args ...any) {
	l.errs = append(l.errs, fmt.Errorf(format, args...))
}

func lookup(name string) (string, bool) {
	v, ok := os.LookupEnv(name)
	if !ok {
		return "", false
	}
	return v, true
}

func (l *loader) str(name, def string) string {
	v, ok := lookup(name)
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	return strings.TrimSpace(v)
}

// secret giữ nguyên giá trị, kể cả khoảng trắng, và coi chuỗi rỗng là chưa đặt.
func (l *loader) secret(name string) string {
	v, _ := lookup(name)
	return v
}

func (l *loader) required(name, value string) {
	if value == "" {
		l.fail("%s is required", name)
	}
}

func (l *loader) intVal(name string, def int) int {
	v, ok := lookup(name)
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		l.fail("%s must be an integer", name)
		return def
	}
	return n
}

func (l *loader) positiveInt(name string, def int) int {
	n := l.intVal(name, def)
	if n <= 0 {
		l.fail("%s must be greater than 0", name)
	}
	return n
}

func (l *loader) nonNegativeInt(name string, def int) int {
	n := l.intVal(name, def)
	if n < 0 {
		l.fail("%s must not be negative", name)
	}
	return n
}

func (l *loader) port(name string, def int) int {
	n := l.intVal(name, def)
	if n < 1 || n > 65535 {
		l.fail("%s must be between 1 and 65535", name)
	}
	return n
}

func (l *loader) int64Val(name string, def int64) int64 {
	v, ok := lookup(name)
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil {
		l.fail("%s must be an integer", name)
		return def
	}
	if n <= 0 {
		l.fail("%s must be greater than 0", name)
	}
	return n
}

func (l *loader) floatVal(name string, def float64) float64 {
	v, ok := lookup(name)
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
	if err != nil {
		l.fail("%s must be a number", name)
		return def
	}
	return n
}

func (l *loader) boolVal(name string, def bool) bool {
	v, ok := lookup(name)
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		l.fail("%s must be a boolean", name)
		return def
	}
	return b
}

func (l *loader) common() {
	c := &l.cfg
	c.LogLevel = strings.ToLower(l.str("LOG_LEVEL", "info"))
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		l.fail("LOG_LEVEL must be one of debug, info, warn, error")
	}
	c.DefaultRegion = l.str("DEFAULT_REGION", "ap-southeast")
	c.ConfigResyncIntervalSec = l.positiveInt("CONFIG_RESYNC_INTERVAL_SEC", 30)

	c.DatabaseURL = l.secret("DATABASE_URL")
	c.DBMigrateOnStart = l.boolVal("DB_MIGRATE_ON_START", true)

	c.RedisAddr = l.str("REDIS_ADDR", "redis:6379")
	c.RedisUsername = l.str("REDIS_USERNAME", "default")
	c.RedisPassword = l.secret("REDIS_PASSWORD")
	c.RedisDB = l.intVal("REDIS_DB", 0)

	c.OMCoreAddr = l.str("OM_CORE_ADDR", "om-core:50581")
	c.MMFAddr = l.str("MMF_ADDR", "mmf:50502")

	c.FrontendHTTPAddr = l.str("FRONTEND_HTTP_ADDR", ":8080")
	c.FrontendPort = l.port("FRONTEND_PORT", 8080)
	c.AuthMode = l.str("AUTH_MODE", "mock")
	if c.AuthMode != "mock" && c.AuthMode != "grpc" {
		l.fail("AUTH_MODE must be mock or grpc")
	}
	c.UserServiceAddr = l.str("USER_SERVICE_ADDR", "")
	c.UserServiceTLS = l.boolVal("USER_SERVICE_TLS", false)
	c.UserServiceTimeoutMS = l.positiveInt("USER_SERVICE_TIMEOUT_MS", 2000)
	c.MockAuthDefaultMMR = l.floatVal("MOCK_AUTH_DEFAULT_MMR", 1000)
	c.RateLimitIPPerMin = l.nonNegativeInt("RATE_LIMIT_IP_PER_MIN", 60)
	c.RateLimitUserPerMin = l.nonNegativeInt("RATE_LIMIT_USER_PER_MIN", 10)
	c.TicketStateTTLSec = l.positiveInt("TICKET_STATE_TTL_SEC", 900)
	c.WSMaxMessageBytes = l.int64Val("WS_MAX_MESSAGE_BYTES", 4096)
	c.WSIdleTimeoutSec = l.positiveInt("WS_IDLE_TIMEOUT_SEC", 30)
	c.WSAllowedOrigins = l.str("WS_ALLOWED_ORIGINS", "*")
	c.TrustProxyHeaders = l.boolVal("TRUST_PROXY_HEADERS", false)

	c.AdminAPIHTTPAddr = l.str("ADMIN_API_HTTP_ADDR", ":8082")
	c.AdminInitUser = l.str("ADMIN_INIT_USER", "admin")
	c.AdminInitPassword = l.secret("ADMIN_INIT_PASSWORD")
	c.AdminSessionTTLMin = l.positiveInt("ADMIN_SESSION_TTL_MIN", 720)
	c.AdminCookieSecure = l.boolVal("ADMIN_COOKIE_SECURE", false)
	c.AdminLoginMaxFailures = l.positiveInt("ADMIN_LOGIN_MAX_FAILURES", 5)
	c.AdminLoginWindowSec = l.positiveInt("ADMIN_LOGIN_WINDOW_SEC", 900)
	c.RegistrationRateLimitIPPerMin = l.nonNegativeInt("REGISTRATION_RATE_LIMIT_IP_PER_MIN", 30)
	c.RegistrationAllowedControlCIDRs = l.cidrs("REGISTRATION_ALLOWED_CONTROL_CIDRS")

	c.MMFGRPCAddr = l.str("MMF_GRPC_ADDR", ":50502")
	c.MMFHTTPAddr = l.str("MMF_HTTP_ADDR", ":9102")

	c.DirectorHTTPAddr = l.str("DIRECTOR_HTTP_ADDR", ":9103")
	c.DirectorIntervalMS = l.positiveInt("DIRECTOR_INTERVAL_MS", 1000)
	c.GameServerSecret = l.secret("GAME_SERVER_SECRET")
	c.HealthcheckTimeoutMS = l.positiveInt("HEALTHCHECK_TIMEOUT_MS", 1500)
	c.AllocateTimeoutMS = l.positiveInt("ALLOCATE_TIMEOUT_MS", 3000)
	c.ServerCooldownSec = l.nonNegativeInt("SERVER_COOLDOWN_SEC", 20)
	c.ServerOfflineFailureThreshold = l.positiveInt("SERVER_OFFLINE_FAILURE_THRESHOLD", 3)
	c.JoinTokenTTLSec = l.positiveInt("JOIN_TOKEN_TTL_SEC", 60)
	c.NoServerRequeueGraceSec = l.nonNegativeInt("NO_SERVER_REQUEUE_GRACE_SEC", 15)

	c.ServerID = l.str("SERVER_ID", "mock-gs-01")
	c.GameID = l.str("GAME_ID", "game_demo_1v1")
	c.Region = l.str("REGION", "ap-southeast")
	c.ClientHost = l.str("CLIENT_HOST", "127.0.0.1")
	c.ClientPort = l.port("CLIENT_PORT", 7777)
	c.ControlListenAddr = l.str("CONTROL_LISTEN_ADDR", ":9000")
	c.ControlURL = l.str("CONTROL_URL", "http://mock-game-server:9000")
	c.MaxRooms = l.positiveInt("MAX_ROOMS", 50)
	c.MatchmakingRegisterURL = l.str("MATCHMAKING_REGISTER_URL", "http://admin-api:8082")
	if _, ok := lookup("MATCHMAKING_REGISTER_URL"); ok && strings.TrimSpace(os.Getenv("MATCHMAKING_REGISTER_URL")) == "" {
		// Rỗng nghĩa là không tự đăng ký.
		c.MatchmakingRegisterURL = ""
	}
	c.MMRegistrationKey = l.secret("MM_REGISTRATION_KEY")
	c.RegisterRetryMax = l.nonNegativeInt("REGISTER_RETRY_MAX", 30)
	c.DeregisterOnShutdown = l.boolVal("DEREGISTER_ON_SHUTDOWN", true)
	c.MockGSClientListenAddr = l.str("MOCK_GS_CLIENT_LISTEN_ADDR", ":7777")
	c.MockGSForceHealthStatus = l.str("MOCK_GS_FORCE_HEALTH_STATUS", "")
	if c.MockGSForceHealthStatus != "" && c.MockGSForceHealthStatus != "overloaded" && c.MockGSForceHealthStatus != "draining" {
		l.fail("MOCK_GS_FORCE_HEALTH_STATUS must be overloaded or draining")
	}
}

func (l *loader) cidrs(name string) []string {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if _, _, err := net.ParseCIDR(p); err != nil {
			l.fail("%s contains an invalid CIDR", name)
			continue
		}
		out = append(out, p)
	}
	return out
}

func (l *loader) requireRedis() {
	l.required("REDIS_PASSWORD", l.cfg.RedisPassword)
	if l.cfg.RedisDB != 0 {
		l.fail("REDIS_DB must be 0")
	}
}

func (l *loader) requireDatabase() {
	l.required("DATABASE_URL", l.cfg.DatabaseURL)
}

func (l *loader) result() (*Config, error) {
	if len(l.errs) > 0 {
		return nil, errors.Join(l.errs...)
	}
	cfg := l.cfg
	return &cfg, nil
}

func load() *loader {
	l := &loader{}
	l.common()
	return l
}

// LoadFrontend đọc cấu hình của frontend.
func LoadFrontend() (*Config, error) {
	l := load()
	l.requireRedis()
	l.requireDatabase()
	if l.cfg.AuthMode == "grpc" {
		l.required("USER_SERVICE_ADDR", l.cfg.UserServiceAddr)
	}
	return l.result()
}

// LoadAdminAPI đọc cấu hình của admin-api.
// Độ dài tối thiểu của ADMIN_INIT_PASSWORD được kiểm tra lúc seed ở bước 03.
func LoadAdminAPI() (*Config, error) {
	l := load()
	l.requireRedis()
	l.requireDatabase()
	l.required("ADMIN_INIT_PASSWORD", l.cfg.AdminInitPassword)
	l.required("GAME_SERVER_SECRET", l.cfg.GameServerSecret)
	return l.result()
}

// LoadMMF đọc cấu hình của mmf.
func LoadMMF() (*Config, error) {
	l := load()
	l.requireRedis()
	l.requireDatabase()
	return l.result()
}

// LoadDirector đọc cấu hình của director.
func LoadDirector() (*Config, error) {
	l := load()
	l.requireRedis()
	l.requireDatabase()
	l.required("GAME_SERVER_SECRET", l.cfg.GameServerSecret)
	return l.result()
}

// LoadMockGameServer đọc cấu hình của mock-game-server.
func LoadMockGameServer() (*Config, error) {
	l := load()
	l.required("GAME_SERVER_SECRET", l.cfg.GameServerSecret)
	return l.result()
}
