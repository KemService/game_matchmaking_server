package config

import (
	"os"
	"strings"
	"testing"
)

var envNames = []string{
	"LOG_LEVEL", "DEFAULT_REGION", "CONFIG_RESYNC_INTERVAL_SEC",
	"DATABASE_URL", "DB_MIGRATE_ON_START",
	"REDIS_ADDR", "REDIS_USERNAME", "REDIS_PASSWORD", "REDIS_DB",
	"OM_CORE_ADDR", "MMF_ADDR",
	"FRONTEND_HTTP_ADDR", "FRONTEND_PORT", "AUTH_MODE", "USER_SERVICE_ADDR", "USER_SERVICE_TLS",
	"USER_SERVICE_TIMEOUT_MS", "MOCK_AUTH_DEFAULT_MMR", "RATE_LIMIT_IP_PER_MIN", "RATE_LIMIT_USER_PER_MIN",
	"TICKET_STATE_TTL_SEC", "WS_MAX_MESSAGE_BYTES", "WS_IDLE_TIMEOUT_SEC", "WS_ALLOWED_ORIGINS", "TRUST_PROXY_HEADERS",
	"ADMIN_API_HTTP_ADDR", "ADMIN_INIT_USER", "ADMIN_INIT_PASSWORD", "ADMIN_SESSION_TTL_MIN", "ADMIN_COOKIE_SECURE",
	"ADMIN_LOGIN_MAX_FAILURES", "ADMIN_LOGIN_WINDOW_SEC", "REGISTRATION_ALLOWED_CONTROL_CIDRS", "REGISTRATION_RATE_LIMIT_IP_PER_MIN",
	"MMF_GRPC_ADDR", "MMF_HTTP_ADDR",
	"DIRECTOR_HTTP_ADDR", "DIRECTOR_INTERVAL_MS", "GAME_SERVER_SECRET", "HEALTHCHECK_TIMEOUT_MS", "ALLOCATE_TIMEOUT_MS",
	"SERVER_COOLDOWN_SEC", "SERVER_OFFLINE_FAILURE_THRESHOLD", "JOIN_TOKEN_TTL_SEC", "NO_SERVER_REQUEUE_GRACE_SEC",
	"SERVER_ID", "GAME_ID", "REGION", "CLIENT_HOST", "CLIENT_PORT", "CONTROL_LISTEN_ADDR", "CONTROL_URL", "MAX_ROOMS",
	"MATCHMAKING_REGISTER_URL", "MM_REGISTRATION_KEY", "REGISTER_RETRY_MAX", "DEREGISTER_ON_SHUTDOWN",
	"MOCK_GS_CLIENT_LISTEN_ADDR", "MOCK_GS_FORCE_HEALTH_STATUS",
}

func clearEnv(t *testing.T) {
	t.Helper()
	for _, name := range envNames {
		if old, ok := os.LookupEnv(name); ok {
			t.Cleanup(func() {
				if err := os.Setenv(name, old); err != nil {
					t.Errorf("restore %s: %v", name, err)
				}
			})
		} else {
			t.Cleanup(func() {
				if err := os.Unsetenv(name); err != nil {
					t.Errorf("unset %s: %v", name, err)
				}
			})
		}
		if err := os.Unsetenv(name); err != nil {
			t.Fatalf("unset %s: %v", name, err)
		}
	}
}

func setRequiredFrontend(t *testing.T) {
	t.Helper()
	t.Setenv("REDIS_PASSWORD", "redis-secret")
	t.Setenv("DATABASE_URL", "postgres://user:pass@postgres:5432/matchmaking?sslmode=disable")
}

func TestDefaults(t *testing.T) {
	clearEnv(t)
	setRequiredFrontend(t)

	cfg, err := LoadFrontend()
	if err != nil {
		t.Fatalf("LoadFrontend: %v", err)
	}

	checks := []struct {
		name string
		got  any
		want any
	}{
		{"LOG_LEVEL", cfg.LogLevel, "info"},
		{"DEFAULT_REGION", cfg.DefaultRegion, "ap-southeast"},
		{"CONFIG_RESYNC_INTERVAL_SEC", cfg.ConfigResyncIntervalSec, 30},
		{"DB_MIGRATE_ON_START", cfg.DBMigrateOnStart, true},
		{"REDIS_ADDR", cfg.RedisAddr, "redis:6379"},
		{"REDIS_USERNAME", cfg.RedisUsername, "default"},
		{"REDIS_DB", cfg.RedisDB, 0},
		{"OM_CORE_ADDR", cfg.OMCoreAddr, "om-core:50581"},
		{"MMF_ADDR", cfg.MMFAddr, "mmf:50502"},
		{"FRONTEND_HTTP_ADDR", cfg.FrontendHTTPAddr, ":8080"},
		{"FRONTEND_PORT", cfg.FrontendPort, 8080},
		{"AUTH_MODE", cfg.AuthMode, "mock"},
		{"USER_SERVICE_ADDR", cfg.UserServiceAddr, ""},
		{"USER_SERVICE_TLS", cfg.UserServiceTLS, false},
		{"USER_SERVICE_TIMEOUT_MS", cfg.UserServiceTimeoutMS, 2000},
		{"MOCK_AUTH_DEFAULT_MMR", cfg.MockAuthDefaultMMR, float64(1000)},
		{"RATE_LIMIT_IP_PER_MIN", cfg.RateLimitIPPerMin, 60},
		{"RATE_LIMIT_USER_PER_MIN", cfg.RateLimitUserPerMin, 10},
		{"TICKET_STATE_TTL_SEC", cfg.TicketStateTTLSec, 900},
		{"WS_MAX_MESSAGE_BYTES", cfg.WSMaxMessageBytes, int64(4096)},
		{"WS_IDLE_TIMEOUT_SEC", cfg.WSIdleTimeoutSec, 30},
		{"WS_ALLOWED_ORIGINS", cfg.WSAllowedOrigins, "*"},
		{"TRUST_PROXY_HEADERS", cfg.TrustProxyHeaders, false},
		{"ADMIN_API_HTTP_ADDR", cfg.AdminAPIHTTPAddr, ":8082"},
		{"ADMIN_INIT_USER", cfg.AdminInitUser, "admin"},
		{"ADMIN_SESSION_TTL_MIN", cfg.AdminSessionTTLMin, 720},
		{"ADMIN_COOKIE_SECURE", cfg.AdminCookieSecure, false},
		{"ADMIN_LOGIN_MAX_FAILURES", cfg.AdminLoginMaxFailures, 5},
		{"ADMIN_LOGIN_WINDOW_SEC", cfg.AdminLoginWindowSec, 900},
		{"REGISTRATION_RATE_LIMIT_IP_PER_MIN", cfg.RegistrationRateLimitIPPerMin, 30},
		{"MMF_GRPC_ADDR", cfg.MMFGRPCAddr, ":50502"},
		{"MMF_HTTP_ADDR", cfg.MMFHTTPAddr, ":9102"},
		{"DIRECTOR_HTTP_ADDR", cfg.DirectorHTTPAddr, ":9103"},
		{"DIRECTOR_INTERVAL_MS", cfg.DirectorIntervalMS, 1000},
		{"HEALTHCHECK_TIMEOUT_MS", cfg.HealthcheckTimeoutMS, 1500},
		{"ALLOCATE_TIMEOUT_MS", cfg.AllocateTimeoutMS, 3000},
		{"SERVER_COOLDOWN_SEC", cfg.ServerCooldownSec, 20},
		{"SERVER_OFFLINE_FAILURE_THRESHOLD", cfg.ServerOfflineFailureThreshold, 3},
		{"JOIN_TOKEN_TTL_SEC", cfg.JoinTokenTTLSec, 60},
		{"NO_SERVER_REQUEUE_GRACE_SEC", cfg.NoServerRequeueGraceSec, 15},
		{"SERVER_ID", cfg.ServerID, "mock-gs-01"},
		{"GAME_ID", cfg.GameID, "game_demo_1v1"},
		{"REGION", cfg.Region, "ap-southeast"},
		{"CLIENT_HOST", cfg.ClientHost, "127.0.0.1"},
		{"CLIENT_PORT", cfg.ClientPort, 7777},
		{"CONTROL_LISTEN_ADDR", cfg.ControlListenAddr, ":9000"},
		{"CONTROL_URL", cfg.ControlURL, "http://mock-game-server:9000"},
		{"MAX_ROOMS", cfg.MaxRooms, 50},
		{"MATCHMAKING_REGISTER_URL", cfg.MatchmakingRegisterURL, "http://admin-api:8082"},
		{"REGISTER_RETRY_MAX", cfg.RegisterRetryMax, 30},
		{"DEREGISTER_ON_SHUTDOWN", cfg.DeregisterOnShutdown, true},
		{"MOCK_GS_CLIENT_LISTEN_ADDR", cfg.MockGSClientListenAddr, ":7777"},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
}

func TestParseNumbers(t *testing.T) {
	clearEnv(t)
	setRequiredFrontend(t)
	t.Setenv("USER_SERVICE_TIMEOUT_MS", "3500")
	t.Setenv("MOCK_AUTH_DEFAULT_MMR", "1250.5")
	t.Setenv("TICKET_STATE_TTL_SEC", "1200")
	t.Setenv("DIRECTOR_INTERVAL_MS", "500")
	t.Setenv("WS_MAX_MESSAGE_BYTES", "8192")
	t.Setenv("USER_SERVICE_TLS", "true")
	t.Setenv("LOG_LEVEL", "debug")

	cfg, err := LoadFrontend()
	if err != nil {
		t.Fatalf("LoadFrontend: %v", err)
	}
	if cfg.UserServiceTimeoutMS != 3500 {
		t.Errorf("USER_SERVICE_TIMEOUT_MS = %d", cfg.UserServiceTimeoutMS)
	}
	if cfg.MockAuthDefaultMMR != 1250.5 {
		t.Errorf("MOCK_AUTH_DEFAULT_MMR = %v", cfg.MockAuthDefaultMMR)
	}
	if cfg.TicketStateTTLSec != 1200 {
		t.Errorf("TICKET_STATE_TTL_SEC = %d", cfg.TicketStateTTLSec)
	}
	if cfg.DirectorIntervalMS != 500 {
		t.Errorf("DIRECTOR_INTERVAL_MS = %d", cfg.DirectorIntervalMS)
	}
	if cfg.WSMaxMessageBytes != 8192 {
		t.Errorf("WS_MAX_MESSAGE_BYTES = %d", cfg.WSMaxMessageBytes)
	}
	if !cfg.UserServiceTLS {
		t.Error("USER_SERVICE_TLS = false, want true")
	}
	if cfg.LogLevel != "debug" {
		t.Errorf("LOG_LEVEL = %q", cfg.LogLevel)
	}
}

func TestInvalidNumberNamesVariable(t *testing.T) {
	clearEnv(t)
	setRequiredFrontend(t)
	t.Setenv("TICKET_STATE_TTL_SEC", "abc")

	_, err := LoadFrontend()
	if err == nil {
		t.Fatal("expected error for invalid TICKET_STATE_TTL_SEC")
	}
	if !strings.Contains(err.Error(), "TICKET_STATE_TTL_SEC") {
		t.Errorf("error %q does not name TICKET_STATE_TTL_SEC", err)
	}
}

func TestMissingRequiredVariables(t *testing.T) {
	cases := []struct {
		name    string
		load    func() (*Config, error)
		env     map[string]string
		missing []string
	}{
		{
			name:    "frontend missing redis and database",
			load:    LoadFrontend,
			missing: []string{"REDIS_PASSWORD", "DATABASE_URL"},
		},
		{
			name: "frontend grpc missing user service",
			load: LoadFrontend,
			env: map[string]string{
				"REDIS_PASSWORD": "redis-secret",
				"DATABASE_URL":   "postgres://localhost/matchmaking",
				"AUTH_MODE":      "grpc",
			},
			missing: []string{"USER_SERVICE_ADDR"},
		},
		{
			name: "admin-api missing password and secret",
			load: LoadAdminAPI,
			env: map[string]string{
				"REDIS_PASSWORD": "redis-secret",
				"DATABASE_URL":   "postgres://localhost/matchmaking",
			},
			missing: []string{"ADMIN_INIT_PASSWORD", "GAME_SERVER_SECRET"},
		},
		{
			name:    "mmf missing database",
			load:    LoadMMF,
			env:     map[string]string{"REDIS_PASSWORD": "redis-secret"},
			missing: []string{"DATABASE_URL"},
		},
		{
			name: "director missing secret",
			load: LoadDirector,
			env: map[string]string{
				"REDIS_PASSWORD": "redis-secret",
				"DATABASE_URL":   "postgres://localhost/matchmaking",
			},
			missing: []string{"GAME_SERVER_SECRET"},
		},
		{
			name:    "mock game server missing secret",
			load:    LoadMockGameServer,
			missing: []string{"GAME_SERVER_SECRET"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			_, err := tc.load()
			if err == nil {
				t.Fatal("expected error for missing required variables")
			}
			for _, name := range tc.missing {
				if !strings.Contains(err.Error(), name) {
					t.Errorf("error %q does not name %s", err, name)
				}
			}
		})
	}
}

func TestInvalidAuthMode(t *testing.T) {
	clearEnv(t)
	setRequiredFrontend(t)
	t.Setenv("AUTH_MODE", "ldap")

	_, err := LoadFrontend()
	if err == nil {
		t.Fatal("expected error for invalid AUTH_MODE")
	}
	if !strings.Contains(err.Error(), "AUTH_MODE") {
		t.Errorf("error %q does not name AUTH_MODE", err)
	}
}

func TestRedisDBMustBeZero(t *testing.T) {
	clearEnv(t)
	setRequiredFrontend(t)
	t.Setenv("REDIS_DB", "1")

	_, err := LoadFrontend()
	if err == nil {
		t.Fatal("expected error when REDIS_DB is not 0")
	}
	if !strings.Contains(err.Error(), "REDIS_DB") {
		t.Errorf("error %q does not name REDIS_DB", err)
	}
}

func TestServiceIgnoresUnneededRequiredVariables(t *testing.T) {
	clearEnv(t)
	t.Setenv("GAME_SERVER_SECRET", "gs-secret")

	cfg, err := LoadMockGameServer()
	if err != nil {
		t.Fatalf("LoadMockGameServer: %v", err)
	}
	if cfg.GameServerSecret != "gs-secret" {
		t.Errorf("GAME_SERVER_SECRET was not loaded")
	}
}

func TestAdminAPILoadsWhenRequiredVariablesPresent(t *testing.T) {
	clearEnv(t)
	t.Setenv("REDIS_PASSWORD", "redis-secret")
	t.Setenv("DATABASE_URL", "postgres://localhost/matchmaking")
	t.Setenv("ADMIN_INIT_PASSWORD", "short")
	t.Setenv("GAME_SERVER_SECRET", "gs-secret")

	if _, err := LoadAdminAPI(); err != nil {
		t.Fatalf("LoadAdminAPI: %v", err)
	}
}

func TestFrontendGRPCWithUserServiceAddr(t *testing.T) {
	clearEnv(t)
	setRequiredFrontend(t)
	t.Setenv("AUTH_MODE", "grpc")
	t.Setenv("USER_SERVICE_ADDR", "user-service:9090")

	cfg, err := LoadFrontend()
	if err != nil {
		t.Fatalf("LoadFrontend: %v", err)
	}
	if cfg.UserServiceAddr != "user-service:9090" {
		t.Errorf("USER_SERVICE_ADDR = %q", cfg.UserServiceAddr)
	}
}
