package admin

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

type adminUserResponse struct {
	ID          string  `json:"id"`
	Username    string  `json:"username"`
	DisplayName string  `json:"display_name"`
	Email       string  `json:"email"`
	Role        string  `json:"role"`
	IsActive    bool    `json:"is_active"`
	Status      string  `json:"status"`
	CanRead     bool    `json:"can_read"`
	CanWrite    bool    `json:"can_write"`
	CreatedAt   string  `json:"created_at"`
	LastLoginAt *string `json:"last_login_at"`
}

func toAdminUser(u *postgres.AdminUser) adminUserResponse {
	canRead, canWrite := u.CanRead, u.CanWrite
	if u.IsRoot() {
		canRead, canWrite = true, true
	}
	return adminUserResponse{
		ID:          u.ID,
		Username:    u.Username,
		DisplayName: u.DisplayName,
		Email:       u.Email,
		Role:        u.Role,
		IsActive:    u.IsActive,
		Status:      u.Status,
		CanRead:     canRead,
		CanWrite:    canWrite,
		CreatedAt:   formatTime(u.CreatedAt),
		LastLoginAt: formatTimePtr(u.LastLoginAt),
	}
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func invalidCredentials(w http.ResponseWriter) {
	writeError(w, http.StatusUnauthorized, "INVALID_CREDENTIALS", "invalid username or password", nil)
}

func (a *API) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decodeJSON(w, r, &req, "INVALID_JSON") {
		return
	}
	username := strings.TrimSpace(req.Username)
	usernameLower := strings.ToLower(username)
	ip := clientIP(r)
	ctx := r.Context()

	failures, err := a.redis.LoginFailures(ctx, usernameLower, ip)
	if err != nil {
		a.internalError(w, r, "read login failures", err)
		return
	}
	if failures >= int64(a.cfg.AdminLoginMaxFailures) {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "too many failed login attempts, try again later", nil)
		return
	}

	var user *postgres.AdminUser
	if username != "" {
		user, err = a.repo.GetAdminUserByUsername(ctx, username)
		if err != nil && !errors.Is(err, postgres.ErrNotFound) {
			a.internalError(w, r, "load admin user", err)
			return
		}
	}
	hash := a.dummyHash
	if user != nil {
		hash = user.PasswordHash
	}
	match, verifyErr := auth.VerifyPassword(req.Password, hash)
	if verifyErr != nil {
		match = false
	}

	if user == nil || !match || (user.Status != postgres.AdminStatusActive && user.Status != postgres.AdminStatusPending) {
		if _, err := a.redis.IncrementLoginFailure(ctx, usernameLower, ip, time.Duration(a.cfg.AdminLoginWindowSec)*time.Second); err != nil {
			a.internalError(w, r, "record login failure", err)
			return
		}
		entry := postgres.AuditLog{
			ActorType:  "admin",
			ActorName:  username,
			Action:     "auth.login_failed",
			TargetType: "admin_user",
			TargetID:   username,
			IPAddress:  &ip,
		}
		if user != nil {
			id := user.ID
			entry.AdminID = &id
			entry.TargetID = user.ID
		}
		a.audit(ctx, entry)
		invalidCredentials(w)
		return
	}

	if err := a.redis.ClearLoginFailures(ctx, usernameLower, ip); err != nil {
		a.internalError(w, r, "clear login failures", err)
		return
	}
	now := time.Now().UTC()
	if err := a.repo.UpdateAdminLastLogin(ctx, user.ID, now); err != nil {
		a.internalError(w, r, "update last login", err)
		return
	}
	user.LastLoginAt = &now

	token, err := a.sessions.Create(ctx, redisstore.AdminSession{
		AdminID:   user.ID,
		Username:  user.Username,
		Role:      user.Role,
		CreatedAt: now,
	})
	if err != nil {
		a.internalError(w, r, "create session", err)
		return
	}
	id := user.ID
	a.audit(ctx, postgres.AuditLog{
		ActorType:  "admin",
		AdminID:    &id,
		ActorName:  user.Username,
		Action:     "auth.login",
		TargetType: "admin_user",
		TargetID:   user.ID,
		IPAddress:  &ip,
	})
	a.sessions.SetCookie(w, token)
	writeJSON(w, http.StatusOK, toAdminUser(user))
}

func (a *API) handleLogout(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	token := auth.TokenFromRequest(r)
	if token != "" {
		session, err := a.sessions.Get(ctx, token)
		if err != nil && !errors.Is(err, auth.ErrSessionNotFound) {
			a.internalError(w, r, "load session", err)
			return
		}
		if err := a.sessions.Delete(ctx, token); err != nil {
			a.internalError(w, r, "delete session", err)
			return
		}
		if session != nil {
			id := session.AdminID
			ip := clientIP(r)
			a.audit(ctx, postgres.AuditLog{
				ActorType:  "admin",
				AdminID:    &id,
				ActorName:  session.Username,
				Action:     "auth.logout",
				TargetType: "admin_user",
				TargetID:   session.AdminID,
				IPAddress:  &ip,
			})
		}
	}
	a.sessions.ClearCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) handleMe(w http.ResponseWriter, r *http.Request) {
	session := sessionFrom(r.Context())
	user, err := a.repo.GetAdminUserByID(r.Context(), session.AdminID)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "authentication required", nil)
			return
		}
		a.internalError(w, r, "load admin user", err)
		return
	}
	writeJSON(w, http.StatusOK, toAdminUser(user))
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}

func (a *API) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var req changePasswordRequest
	if !decodeJSON(w, r, &req, "INVALID_JSON") {
		return
	}
	if !auth.ValidNewPassword(req.NewPassword) {
		validationError(w, "new_password", "new_password length must be between 8 and 128")
		return
	}
	ctx := r.Context()
	session := sessionFrom(ctx)
	user, err := a.repo.GetAdminUserByID(ctx, session.AdminID)
	if err != nil {
		a.internalError(w, r, "load admin user", err)
		return
	}
	ok, err := auth.VerifyPassword(req.CurrentPassword, user.PasswordHash)
	if err != nil || !ok {
		invalidCredentials(w)
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		a.internalError(w, r, "hash password", err)
		return
	}
	if err := a.repo.UpdateAdminPassword(ctx, user.ID, hash); err != nil {
		a.internalError(w, r, "update password", err)
		return
	}
	if err := a.sessions.DeleteOthers(ctx, user.ID, tokenFrom(ctx)); err != nil {
		a.internalError(w, r, "delete other sessions", err)
		return
	}
	a.audit(ctx, adminAudit(r, "auth.change_password", "admin_user", user.ID, nil))
	w.WriteHeader(http.StatusNoContent)
}
