package admin

import (
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"unicode"

	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
)

const (
	maxDisplayNameLen = 64
	maxEmailLen       = 254
)

type profileRequest struct {
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
}

// normalize cắt khoảng trắng và trả về field cùng thông báo lỗi đầu tiên, hoặc chuỗi rỗng nếu hợp lệ.
func (p *profileRequest) normalize() (string, string) {
	p.DisplayName = strings.TrimSpace(p.DisplayName)
	p.Email = strings.TrimSpace(p.Email)
	if n := runeLen(p.DisplayName); n < 1 || n > maxDisplayNameLen || strings.ContainsFunc(p.DisplayName, unicode.IsControl) {
		return "display_name", "display_name must be 1-64 characters without control characters"
	}
	// ParseAddress cũng nhận dạng "Tên <a@b>", nên chỉ chấp nhận khi địa chỉ trùng nguyên chuỗi nhập.
	addr, err := mail.ParseAddress(p.Email)
	if err != nil || addr.Address != p.Email || len(p.Email) > maxEmailLen {
		return "email", "email must be a valid email address"
	}
	return "", ""
}

// profileConflict trả lỗi 409 tương ứng với ràng buộc unique bị vi phạm.
func profileConflict(w http.ResponseWriter, err error) {
	if strings.Contains(err.Error(), "admin_users_email_lower_uq") {
		writeError(w, http.StatusConflict, "CONFLICT", "email already exists", map[string]string{"field": "email"})
		return
	}
	writeError(w, http.StatusConflict, "CONFLICT", "username already exists", map[string]string{"field": "username"})
}

// handleUpdateProfile đổi tên hiển thị và email của chính tài khoản đang đăng nhập.
func (a *API) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	var req profileRequest
	if !decodeJSON(w, r, &req, "INVALID_JSON") {
		return
	}
	if field, message := req.normalize(); field != "" {
		validationError(w, field, message)
		return
	}
	current := userFrom(r.Context())
	user, err := a.repo.UpdateAdminProfile(r.Context(), current.ID, req.DisplayName, req.Email)
	if err != nil {
		if errors.Is(err, postgres.ErrConflict) {
			profileConflict(w, err)
			return
		}
		a.internalError(w, r, "update admin profile", err)
		return
	}
	// Audit log hiển thị cho mọi tài khoản có quyền read, nên không ghi giá trị email.
	a.audit(r.Context(), adminAudit(r, "auth.update_profile", "admin_user", user.ID, map[string]any{
		"display_name":  map[string]string{"from": current.DisplayName, "to": user.DisplayName},
		"email_changed": current.Email != user.Email,
	}))
	writeJSON(w, http.StatusOK, toAdminUser(user))
}
