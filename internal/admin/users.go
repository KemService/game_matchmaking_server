package admin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

var adminUsernamePattern = regexp.MustCompile(`^[a-zA-Z0-9._-]{3,64}$`)

const adminRegisterLimitPerMinute = 10

type registerAdminRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	profileRequest
}

// handleRegisterAdmin là đăng ký công khai tài khoản admin. Tài khoản mới ở trạng thái pending.
func (a *API) handleRegisterAdmin(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	key := fmt.Sprintf("mm:ratelimit:admin_register_ip:%s:%d", ip, redisstore.MinuteBucket(time.Now().Unix()))
	_, allowed, err := a.redis.RateLimit(r.Context(), key, adminRegisterLimitPerMinute)
	if err != nil {
		a.internalError(w, r, "admin registration rate limit", err)
		return
	}
	if !allowed {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "too many registration requests, try again later", nil)
		return
	}

	var req registerAdminRequest
	if !decodeJSON(w, r, &req, "INVALID_JSON") {
		return
	}
	username := strings.TrimSpace(req.Username)
	if !adminUsernamePattern.MatchString(username) {
		validationError(w, "username", "username must be 3-64 characters of letters, digits, '.', '_' or '-'")
		return
	}
	if !auth.ValidNewPassword(req.Password) {
		validationError(w, "password", "password length must be between 8 and 128")
		return
	}
	if field, message := req.normalize(); field != "" {
		validationError(w, field, message)
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		a.internalError(w, r, "hash password", err)
		return
	}
	user, err := a.repo.CreatePendingAdminUser(r.Context(), username, hash, req.DisplayName, req.Email)
	if err != nil {
		if errors.Is(err, postgres.ErrConflict) {
			profileConflict(w, err)
			return
		}
		a.internalError(w, r, "create pending admin user", err)
		return
	}
	id := user.ID
	a.audit(r.Context(), postgres.AuditLog{
		ActorType:  "admin",
		AdminID:    &id,
		ActorName:  user.Username,
		Action:     "admin_user.register",
		TargetType: "admin_user",
		TargetID:   user.ID,
		Diff:       marshalDiff(map[string]any{"username": user.Username, "display_name": user.DisplayName, "status": user.Status}),
		IPAddress:  &ip,
	})

	now := time.Now().UTC()
	if err := a.repo.UpdateAdminLastLogin(r.Context(), user.ID, now); err != nil {
		a.internalError(w, r, "update last login", err)
		return
	}
	user.LastLoginAt = &now
	token, err := a.sessions.Create(r.Context(), redisstore.AdminSession{
		AdminID:   user.ID,
		Username:  user.Username,
		Role:      user.Role,
		CreatedAt: now,
	})
	if err != nil {
		a.internalError(w, r, "create session", err)
		return
	}
	a.audit(r.Context(), postgres.AuditLog{
		ActorType:  "admin",
		AdminID:    &id,
		ActorName:  user.Username,
		Action:     "auth.login",
		TargetType: "admin_user",
		TargetID:   user.ID,
		IPAddress:  &ip,
	})
	a.sessions.SetCookie(w, token)
	writeJSON(w, http.StatusCreated, toAdminUser(user))
}

func (a *API) handleListAdminUsers(w http.ResponseWriter, r *http.Request) {
	page, pageNum, size, ok := parsePage(w, r)
	if !ok {
		return
	}
	status := r.URL.Query().Get("status")
	switch status {
	case "", postgres.AdminStatusPending, postgres.AdminStatusActive, postgres.AdminStatusDisabled:
	default:
		validationError(w, "status", "status must be pending, active or disabled")
		return
	}
	excludePending := status == ""
	users, total, err := a.repo.ListAdminUsers(r.Context(), status, excludePending, page)
	if err != nil {
		a.internalError(w, r, "list admin users", err)
		return
	}
	items := make([]adminUserResponse, 0, len(users))
	for i := range users {
		items = append(items, toAdminUser(&users[i]))
	}
	writeJSON(w, http.StatusOK, listResponse{Items: items, Page: pageNum, PageSize: size, Total: total})
}

// adminUserTarget đọc id trên path và tải tài khoản đích.
func (a *API) adminUserTarget(w http.ResponseWriter, r *http.Request) (*postgres.AdminUser, bool) {
	id := r.PathValue("id")
	if !uuidPattern.MatchString(id) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "admin user not found", nil)
		return nil, false
	}
	user, err := a.repo.GetAdminUserByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "admin user not found", nil)
			return nil, false
		}
		a.internalError(w, r, "load admin user", err)
		return nil, false
	}
	return user, true
}

func (a *API) writeAdminUserError(w http.ResponseWriter, r *http.Request, op string, err error) {
	switch {
	case errors.Is(err, postgres.ErrNotFound):
		writeError(w, http.StatusNotFound, "NOT_FOUND", "admin user not found", nil)
	case errors.Is(err, postgres.ErrInvalidStatusTransition):
		writeError(w, http.StatusConflict, "INVALID_STATUS_TRANSITION", "operation is not allowed for the account's current status", nil)
	default:
		a.internalError(w, r, op, err)
	}
}

func (a *API) deleteUserSessions(r *http.Request, adminID string) {
	if err := a.sessions.DeleteOthers(r.Context(), adminID, ""); err != nil {
		a.logger.Warn("delete sessions of admin user failed", "admin_id", adminID, "error", err.Error())
	}
}

func (a *API) handleApproveAdminUser(w http.ResponseWriter, r *http.Request) {
	target, ok := a.adminUserTarget(w, r)
	if !ok {
		return
	}
	if target.IsRoot() {
		writeError(w, http.StatusConflict, "INVALID_STATUS_TRANSITION", "root account cannot be changed", nil)
		return
	}
	user, err := a.repo.ApproveAdminUser(r.Context(), target.ID)
	if err != nil {
		a.writeAdminUserError(w, r, "approve admin user", err)
		return
	}
	a.audit(r.Context(), adminAudit(r, "admin_user.approve", "admin_user", user.ID, map[string]any{
		"username":  user.Username,
		"status":    map[string]string{"from": postgres.AdminStatusPending, "to": user.Status},
		"can_read":  user.CanRead,
		"can_write": user.CanWrite,
	}))
	writeJSON(w, http.StatusOK, toAdminUser(user))
}

func (a *API) handleRejectAdminUser(w http.ResponseWriter, r *http.Request) {
	target, ok := a.adminUserTarget(w, r)
	if !ok {
		return
	}
	if target.IsRoot() {
		writeError(w, http.StatusConflict, "INVALID_STATUS_TRANSITION", "root account cannot be changed", nil)
		return
	}
	user, err := a.repo.DeletePendingAdminUser(r.Context(), target.ID)
	if err != nil {
		a.writeAdminUserError(w, r, "reject admin user", err)
		return
	}
	a.deleteUserSessions(r, user.ID)
	a.audit(r.Context(), adminAudit(r, "admin_user.reject", "admin_user", user.ID, map[string]any{
		"username": user.Username,
		"status":   postgres.AdminStatusPending,
		"deleted":  true,
	}))
	w.WriteHeader(http.StatusNoContent)
}

type permissionsRequest struct {
	CanRead  *bool `json:"can_read"`
	CanWrite *bool `json:"can_write"`
}

func (a *API) handleUpdateAdminPermissions(w http.ResponseWriter, r *http.Request) {
	obj, ok := decodeObject(w, r, "INVALID_JSON")
	if !ok {
		return
	}
	var req permissionsRequest
	for _, field := range []string{"can_read", "can_write"} {
		raw, present := obj[field]
		if !present || isNull(raw) {
			validationError(w, field, field+" is required")
			return
		}
		var value bool
		if err := json.Unmarshal(raw, &value); err != nil {
			validationError(w, field, field+" must be a boolean")
			return
		}
		if field == "can_read" {
			req.CanRead = &value
		} else {
			req.CanWrite = &value
		}
	}
	canRead, canWrite := *req.CanRead, *req.CanWrite
	if !canRead {
		validationError(w, "can_read", "admin accounts must have read permission")
		return
	}
	if canWrite {
		canRead = true
	}

	target, ok := a.adminUserTarget(w, r)
	if !ok {
		return
	}
	current := userFrom(r.Context())
	if current != nil && strings.EqualFold(current.ID, target.ID) {
		forbidden(w, "cannot change permissions of your own account")
		return
	}
	if target.IsRoot() {
		forbidden(w, "cannot change permissions of the root account")
		return
	}
	user, err := a.repo.UpdateAdminPermissions(r.Context(), target.ID, canRead, canWrite)
	if err != nil {
		a.writeAdminUserError(w, r, "update admin permissions", err)
		return
	}
	a.audit(r.Context(), adminAudit(r, "admin_user.permissions", "admin_user", user.ID, map[string]any{
		"username":  user.Username,
		"can_read":  map[string]bool{"from": target.CanRead, "to": user.CanRead},
		"can_write": map[string]bool{"from": target.CanWrite, "to": user.CanWrite},
	}))
	writeJSON(w, http.StatusOK, toAdminUser(user))
}

func (a *API) setAdminUserDisabled(w http.ResponseWriter, r *http.Request, disabled bool) {
	target, ok := a.adminUserTarget(w, r)
	if !ok {
		return
	}
	current := userFrom(r.Context())
	if target.IsRoot() || (current != nil && strings.EqualFold(current.ID, target.ID)) {
		forbidden(w, "cannot disable or enable the root account")
		return
	}
	user, err := a.repo.SetAdminUserDisabled(r.Context(), target.ID, disabled)
	if err != nil {
		a.writeAdminUserError(w, r, "update admin user status", err)
		return
	}
	action := "admin_user.enable"
	if disabled {
		action = "admin_user.disable"
		a.deleteUserSessions(r, user.ID)
	}
	a.audit(r.Context(), adminAudit(r, action, "admin_user", user.ID, map[string]any{
		"username": user.Username,
		"status":   map[string]string{"from": target.Status, "to": user.Status},
	}))
	writeJSON(w, http.StatusOK, toAdminUser(user))
}

func (a *API) handleDisableAdminUser(w http.ResponseWriter, r *http.Request) {
	a.setAdminUserDisabled(w, r, true)
}

func (a *API) handleEnableAdminUser(w http.ResponseWriter, r *http.Request) {
	a.setAdminUserDisabled(w, r, false)
}
