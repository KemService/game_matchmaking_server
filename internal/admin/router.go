// Package admin cung cấp REST API quản trị và API nội bộ cho Game Logic Server tự đăng ký.
package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking/registry"
	"io"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/config"
	"github.com/KemNetServices/game_matchmaking_server/internal/httpx"
	"github.com/KemNetServices/game_matchmaking_server/internal/servers"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

const (
	maxBodyBytes = 1 << 20

	timeLayout = time.RFC3339
)

var (
	gameIDPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,63}$`)
	regionPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	serverIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	uuidPattern     = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// API giữ dependency của admin.
type API struct {
	cfg      *config.Config
	db       *postgres.DB
	repo     *postgres.Repo
	redis    *redisstore.Store
	sessions *auth.Sessions
	health   *servers.Checker
	logger   *slog.Logger
	// userData ghi user_data khi trận kết thúc; nil khi không xác thực người chơi.
	userData auth.UserDataWriter

	dummyHash string
}

// New tạo API.
func New(cfg *config.Config, db *postgres.DB, redis *redisstore.Store, logger *slog.Logger) (*API, error) {
	dummy, err := auth.HashPassword("dummy-password-for-timing")
	if err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.Default()
	}
	var userData auth.UserDataWriter
	if cfg.AuthMode == "enabled" {
		client, err := auth.NewHTTPUserAuthClient(cfg.UserServiceURLs, time.Duration(cfg.UserServiceTimeoutMS)*time.Millisecond,
			cfg.UserServiceSecret, cfg.UserServiceMaxResponseKB<<10)
		if err != nil {
			return nil, err
		}
		userData = client
	}
	return &API{
		userData:  userData,
		cfg:       cfg,
		db:        db,
		repo:      postgres.NewRepo(db),
		redis:     redis,
		sessions:  auth.NewSessions(redis, time.Duration(cfg.AdminSessionTTLMin)*time.Minute, cfg.AdminCookieSecure),
		health:    servers.NewChecker("", time.Duration(cfg.HealthcheckTimeoutMS)*time.Millisecond, cfg.RegistrationAllowedControlCIDRs),
		logger:    logger,
		dummyHash: dummy,
	}, nil
}

type ctxKey int

const (
	sessionKey ctxKey = iota
	tokenKey
	userKey
)

func userFrom(ctx context.Context) *postgres.AdminUser {
	u, _ := ctx.Value(userKey).(*postgres.AdminUser)
	return u
}

type accessLevel int

const (
	accessPending accessLevel = iota // tài khoản pending cũng được gọi
	accessRead
	accessWrite
	accessRoot
)

func forbidden(w http.ResponseWriter, message string) {
	writeError(w, http.StatusForbidden, "FORBIDDEN", message, nil)
}

// hasAccess kiểm tra tài khoản có đủ quyền cho level hay không.
func hasAccess(user *postgres.AdminUser, level accessLevel) (bool, string) {
	if level == accessPending {
		return true, ""
	}
	if user.Status != postgres.AdminStatusActive {
		return false, "account is pending approval"
	}
	switch level {
	case accessRead:
		if !user.CanRead && !user.IsRoot() {
			return false, "read permission required"
		}
	case accessWrite:
		if !user.CanWrite && !user.IsRoot() {
			return false, "write permission required"
		}
	case accessRoot:
		if !user.IsRoot() {
			return false, "root permission required"
		}
	}
	return true, ""
}

func (a *API) requireAccess(level accessLevel, next http.HandlerFunc) http.HandlerFunc {
	return a.requireSession(func(w http.ResponseWriter, r *http.Request) {
		user := userFrom(r.Context())
		if user == nil {
			writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "authentication required", nil)
			return
		}
		if ok, message := hasAccess(user, level); !ok {
			forbidden(w, message)
			return
		}
		next(w, r)
	})
}

type adminSession = redisstore.AdminSession

func sessionFrom(ctx context.Context) *adminSession {
	s, _ := ctx.Value(sessionKey).(*adminSession)
	return s
}

func tokenFrom(ctx context.Context) string {
	t, _ := ctx.Value(tokenKey).(string)
	return t
}

// Handler trả về HTTP handler với toàn bộ route.
func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", a.handleHealthz)
	mux.HandleFunc("GET /readyz", a.handleReadyz)

	mux.HandleFunc("POST /api/admin/auth/login", a.handleLogin)
	mux.HandleFunc("POST /api/admin/auth/register", a.handleRegisterAdmin)
	mux.HandleFunc("POST /api/admin/auth/logout", a.handleLogout)
	mux.HandleFunc("GET /api/admin/auth/me", a.requireAccess(accessPending, a.handleMe))
	mux.HandleFunc("PATCH /api/admin/auth/profile", a.requireAccess(accessRead, a.handleUpdateProfile))
	mux.HandleFunc("POST /api/admin/auth/change-password", a.requireAccess(accessRead, a.handleChangePassword))

	mux.HandleFunc("GET /api/admin/team-match-algorithms", a.requireAccess(accessRead, a.handleTeamMatchAlgorithms))
	mux.HandleFunc("GET /api/admin/custom-match-algorithms", a.requireAccess(accessRead, a.handleCustomMatchAlgorithms))
	mux.HandleFunc("GET /api/admin/solo-match-algorithms", a.requireAccess(accessRead, a.handleSoloMatchAlgorithms))
	mux.HandleFunc("GET /api/admin/games", a.requireAccess(accessRead, a.handleListGames))
	mux.HandleFunc("POST /api/admin/games", a.requireAccess(accessWrite, a.handleCreateGame))
	mux.HandleFunc("GET /api/admin/games/{game_id}", a.requireAccess(accessRead, a.handleGetGame))
	mux.HandleFunc("PUT /api/admin/games/{game_id}", a.requireAccess(accessWrite, a.handleUpdateGame))
	mux.HandleFunc("DELETE /api/admin/games/{game_id}", a.requireAccess(accessWrite, a.handleDeleteGame))

	mux.HandleFunc("GET /api/admin/games/{game_id}/registration-keys", a.requireAccess(accessRead, a.handleListKeys))
	mux.HandleFunc("POST /api/admin/games/{game_id}/registration-keys", a.requireAccess(accessWrite, a.handleCreateKey))
	mux.HandleFunc("DELETE /api/admin/registration-keys/{key_id}", a.requireAccess(accessWrite, a.handleRevokeKey))

	mux.HandleFunc("GET /api/admin/servers", a.requireAccess(accessRead, a.handleListServers))
	mux.HandleFunc("GET /api/admin/servers/api-address", a.requireAccess(accessRead, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"base_url": a.cfg.AdminAPIAdvertisedURL})
	}))
	mux.HandleFunc("GET /api/admin/servers/{server_id}", a.requireAccess(accessRead, a.handleGetServer))
	for _, action := range []string{"start", "stop", "reset"} {
		mux.HandleFunc("POST /api/admin/servers/{server_id}/"+action, a.requireAccess(accessWrite, a.handleLifecycle(action)))
	}
	mux.HandleFunc("POST /api/admin/servers/{server_id}/drain", a.requireAccess(accessWrite, a.handleAdmission(true)))
	mux.HandleFunc("POST /api/admin/servers/{server_id}/resume", a.requireAccess(accessWrite, a.handleAdmission(false)))
	mux.HandleFunc("GET /api/admin/servers/{server_id}/config", a.requireAccess(accessWrite, a.handleServerConfig))
	mux.HandleFunc("PATCH /api/admin/servers/{server_id}/config", a.requireAccess(accessWrite, a.handleServerConfig))
	mux.HandleFunc("POST /api/admin/servers/{server_id}/approve", a.requireAccess(accessWrite, a.handleApproveServer))
	mux.HandleFunc("POST /api/admin/servers/{server_id}/ping", a.requireAccess(accessRead, a.limitAdminPing(a.handlePingServer)))
	mux.HandleFunc("DELETE /api/admin/servers/{server_id}", a.requireAccess(accessWrite, a.handleDeleteServer))

	mux.HandleFunc("GET /api/admin/user-service", a.requireAccess(accessRead, a.handleUserService))
	mux.HandleFunc("POST /api/admin/user-service/check", a.requireAccess(accessRead, a.handleUserServiceCheck))

	mux.HandleFunc("GET /api/admin/overview", a.requireAccess(accessRead, a.handleOverview))
	mux.HandleFunc("GET /api/admin/audit-logs", a.requireAccess(accessRead, a.handleAuditLogs))

	mux.HandleFunc("GET /api/admin/users", a.requireAccess(accessRoot, a.handleListAdminUsers))
	mux.HandleFunc("POST /api/admin/users/{id}/approve", a.requireAccess(accessRoot, a.handleApproveAdminUser))
	mux.HandleFunc("POST /api/admin/users/{id}/reject", a.requireAccess(accessRoot, a.handleRejectAdminUser))
	mux.HandleFunc("PATCH /api/admin/users/{id}/permissions", a.requireAccess(accessRoot, a.handleUpdateAdminPermissions))
	mux.HandleFunc("POST /api/admin/users/{id}/disable", a.requireAccess(accessRoot, a.handleDisableAdminUser))
	mux.HandleFunc("POST /api/admin/users/{id}/enable", a.requireAccess(accessRoot, a.handleEnableAdminUser))

	mux.HandleFunc("POST /api/internal/servers/register", a.handleRegister)
	mux.HandleFunc("POST /api/internal/servers/deregister", a.handleDeregister)
	mux.HandleFunc("POST /api/internal/servers/online", a.handleServerOnline)
	mux.HandleFunc("POST /api/internal/servers/offline", a.handleServerOffline)
	mux.HandleFunc("POST /api/internal/servers/match-end", a.handleMatchEnd)

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "resource not found", nil)
	})

	return httpx.Middleware(a.csrf(mux))
}

// csrf từ chối request thay đổi dữ liệu tới /api/admin thiếu X-Requested-With: XMLHttpRequest.
func (a *API) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/admin") && auth.IsStateChanging(r.Method) && !auth.HasCSRFHeader(r) {
			writeError(w, http.StatusForbidden, "CSRF_HEADER_MISSING", "missing X-Requested-With: XMLHttpRequest header", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *API) requireSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := auth.TokenFromRequest(r)
		session, err := a.sessions.Get(r.Context(), token)
		if err != nil {
			if errors.Is(err, auth.ErrSessionNotFound) {
				writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "authentication required", nil)
				return
			}
			a.internalError(w, r, "load session", err)
			return
		}
		user, err := a.repo.GetAdminUserByID(r.Context(), session.AdminID)
		if err != nil {
			if errors.Is(err, postgres.ErrNotFound) {
				if delErr := a.sessions.Delete(r.Context(), token); delErr != nil {
					a.logger.Warn("delete session of missing admin failed", "error", delErr.Error())
				}
				writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "authentication required", nil)
				return
			}
			a.internalError(w, r, "load admin user", err)
			return
		}
		if user.Status == postgres.AdminStatusDisabled || (user.Status != postgres.AdminStatusPending && !user.IsActive) {
			if delErr := a.sessions.Delete(r.Context(), token); delErr != nil {
				a.logger.Warn("delete session of inactive admin failed", "error", delErr.Error())
			}
			writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "authentication required", nil)
			return
		}
		a.sessions.SetCookie(w, token)
		ctx := context.WithValue(r.Context(), sessionKey, session)
		ctx = context.WithValue(ctx, tokenKey, token)
		ctx = context.WithValue(ctx, userKey, user)
		next(w, r.WithContext(ctx))
	}
}

func (a *API) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *API) handleReadyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := a.db.Ping(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "INTERNAL_ERROR", "postgres is not ready", nil)
		return
	}
	if err := a.redis.Ping(ctx); err != nil {
		writeError(w, http.StatusServiceUnavailable, "INTERNAL_ERROR", "redis is not ready", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	if err := httpx.WriteJSON(w, status, v); err != nil {
		slog.Error("write json response failed")
	}
}

func writeError(w http.ResponseWriter, status int, code, message string, details any) {
	if err := httpx.WriteError(w, status, code, message, details); err != nil {
		slog.Error("write error response failed")
	}
}

func (a *API) internalError(w http.ResponseWriter, r *http.Request, op string, err error) {
	a.logger.Error("request failed",
		"op", op,
		"method", r.Method,
		"path", r.URL.Path,
		"request_id", httpx.RequestIDFromContext(r.Context()),
		"error", err.Error(),
	)
	writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error", nil)
}

func validationError(w http.ResponseWriter, field, message string) {
	writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", message, map[string]string{"field": field})
}

// decodeJSON giải mã body JSON. invalidCode là mã lỗi khi JSON sai.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any, invalidCode string) bool {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, invalidCode, "cannot read request body", nil)
		return false
	}
	if len(body) > maxBodyBytes {
		writeError(w, http.StatusBadRequest, invalidCode, "request body is too large", nil)
		return false
	}
	body = bytes.TrimSpace(body)
	if len(body) == 0 || body[0] != '{' {
		writeError(w, http.StatusBadRequest, invalidCode, "request body must be a JSON object", nil)
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(dst); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) && typeErr.Field != "" && invalidCode == "VALIDATION_ERROR" {
			validationError(w, typeErr.Field, fmt.Sprintf("%s has an invalid type", typeErr.Field))
			return false
		}
		writeError(w, http.StatusBadRequest, invalidCode, "request body is not valid JSON", nil)
		return false
	}
	if dec.More() {
		writeError(w, http.StatusBadRequest, invalidCode, "request body contains trailing data", nil)
		return false
	}
	return true
}

// decodeObject giải mã body thành map để phân biệt trường vắng mặt và null.
func decodeObject(w http.ResponseWriter, r *http.Request, invalidCode string) (map[string]json.RawMessage, bool) {
	var obj map[string]json.RawMessage
	if !decodeJSON(w, r, &obj, invalidCode) {
		return nil, false
	}
	if obj == nil {
		writeError(w, http.StatusBadRequest, invalidCode, "request body must be a JSON object", nil)
		return nil, false
	}
	return obj, true
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func parsePage(w http.ResponseWriter, r *http.Request) (postgres.Page, int, int, bool) {
	q := r.URL.Query()
	page := postgres.Page{Page: 1, PageSize: 20}
	if v := q.Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			validationError(w, "page", "page must be an integer >= 1")
			return page, 0, 0, false
		}
		page.Page = n
	}
	if v := q.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			validationError(w, "page_size", "page_size must be an integer >= 1")
			return page, 0, 0, false
		}
		if n > 100 {
			n = 100
		}
		page.PageSize = n
	}
	return page, page.Page, page.PageSize, true
}

type listResponse struct {
	Items    any   `json:"items"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}

func formatTime(t time.Time) string {
	return t.UTC().Format(timeLayout)
}

func formatTimePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := formatTime(*t)
	return &s
}

func runeLen(s string) int {
	return utf8.RuneCountInString(s)
}

func isNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

// audit ghi audit log. Lỗi ghi audit được log lại và không làm hỏng thao tác đã thành công.
func (a *API) audit(ctx context.Context, entry postgres.AuditLog) {
	ctx = context.WithoutCancel(ctx)
	if _, err := a.repo.InsertAuditLog(ctx, entry); err != nil {
		a.logger.Error("write audit log failed", "action", entry.Action, "error", err.Error())
	}
}

func adminAudit(r *http.Request, action, targetType, targetID string, diff any) postgres.AuditLog {
	s := sessionFrom(r.Context())
	entry := postgres.AuditLog{
		ActorType:  "admin",
		Action:     action,
		TargetType: targetType,
		TargetID:   targetID,
		Diff:       marshalDiff(diff),
	}
	ip := clientIP(r)
	entry.IPAddress = &ip
	if s != nil {
		id := s.AdminID
		entry.AdminID = &id
		entry.ActorName = s.Username
	}
	return entry
}

func marshalDiff(diff any) json.RawMessage {
	if diff == nil {
		return json.RawMessage(`{}`)
	}
	data, err := json.Marshal(diff)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return data
}

// ---------------------------------------------------------------------------
// Đồng bộ cấu hình sang Redis
// ---------------------------------------------------------------------------

func gameConfig(g postgres.Game) redisstore.GameConfig {
	return redisstore.GameConfig{
		GameID: g.GameID, CustomMatchModes: g.CustomMatchModes, TeamMatchModes: g.TeamMatchModes,
		GameCode:  g.GameCode,
		Name:      g.Name,
		Status:    g.Status,
		Modes:     g.Modes,
		UpdatedAt: g.UpdatedAt.UTC(),
	}
}

func serverConfig(s postgres.GameServer) redisstore.ServerConfig {
	return redisstore.ServerConfig{
		ServerID:        s.ServerID,
		GameID:          s.GameID,
		Region:          s.Region,
		IsApproved:      s.IsApproved,
		AdmissionPaused: s.AdmissionPaused,
		HealthURL:       s.HealthURL,
		AcceptURL:       s.AcceptURL,
		IsOnline:        s.IsOnline,
		Unresponsive:    s.Unresponsive,
	}
}

func (a *API) publish(ctx context.Context, event redisstore.ConfigChangedEvent) error {
	return a.redis.PublishConfigChanged(ctx, event)
}

func (a *API) syncGame(ctx context.Context, g postgres.Game) error {
	version, err := a.redis.SetGameConfig(ctx, gameConfig(g))
	if err != nil {
		return err
	}
	return a.publish(ctx, redisstore.ConfigChangedEvent{Entity: "game", GameID: g.GameID, Version: version})
}

func (a *API) syncServerList(ctx context.Context) (int64, error) {
	return a.repo.SyncGameServerSnapshot(ctx, func(ctx context.Context, list []postgres.GameServer) (int64, error) {
		configs := make([]redisstore.ServerConfig, 0, len(list))
		for _, s := range list {
			configs = append(configs, serverConfig(s))
		}
		return a.redis.ReplaceServers(ctx, configs)
	})
}

func (a *API) syncServers(ctx context.Context, serverID string) error {
	version, err := a.syncServerList(ctx)
	if err != nil {
		return err
	}
	entity := "servers"
	if serverID != "" {
		entity = "server"
	}
	return a.publish(ctx, redisstore.ConfigChangedEvent{Entity: entity, ServerID: serverID, Version: version})
}

// SyncAll nạp toàn bộ game và máy chủ từ PostgreSQL vào Redis và publish {"entity":"all"}.
func (a *API) SyncAll(ctx context.Context) error {
	gamesList, err := a.repo.ListAllGames(ctx)
	if err != nil {
		return err
	}
	current := make(map[string]struct{}, len(gamesList))
	for _, g := range gamesList {
		current[g.GameID] = struct{}{}
		if _, err := a.redis.SetGameConfig(ctx, gameConfig(g)); err != nil {
			return err
		}
	}
	cached, err := a.redis.ListGameConfigs(ctx)
	if err != nil {
		return err
	}
	for _, g := range cached {
		if _, ok := current[g.GameID]; !ok {
			if _, err := a.redis.DeleteGameConfig(ctx, g.GameID); err != nil {
				return err
			}
		}
	}
	version, err := a.syncServerList(ctx)
	if err != nil {
		return err
	}
	return a.publish(ctx, redisstore.ConfigChangedEvent{Entity: "all", Version: version})
}

// SeedAdmin tạo super_admin đầu tiên khi bảng admin_users còn rỗng.
// Nếu đã có tài khoản thì không ghi đè mật khẩu.
func (a *API) SeedAdmin(ctx context.Context) error {
	n, err := a.repo.CountAdminUsers(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if a.cfg.AdminInitPassword == "" {
		return errors.New("ADMIN_INIT_PASSWORD is empty; cannot create the initial admin account")
	}
	if utf8.RuneCountInString(a.cfg.AdminInitPassword) < 8 {
		return errors.New("ADMIN_INIT_PASSWORD must be at least 8 characters")
	}
	hash, err := auth.HashPassword(a.cfg.AdminInitPassword)
	if err != nil {
		return err
	}
	if _, err := a.repo.CreateAdminUser(ctx, a.cfg.AdminInitUser, hash, "super_admin"); err != nil {
		if errors.Is(err, postgres.ErrConflict) {
			// Một instance khác đã tạo tài khoản cùng lúc.
			return nil
		}
		return fmt.Errorf("seed admin user: %w", err)
	}
	a.logger.Info("created initial admin account", "username", a.cfg.AdminInitUser)
	return nil
}

func (a *API) handleSoloMatchAlgorithms(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, registry.Schemas())
}
