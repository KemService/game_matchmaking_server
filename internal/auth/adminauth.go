// Package auth xử lý mật khẩu và session của Admin.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

const (
	// SessionCookieName là tên cookie session của Admin.
	SessionCookieName = "mm_admin_session"
	// SessionCookiePath là Path của cookie session.
	SessionCookiePath = "/api/admin"
	// CSRFHeader là header bắt buộc với request thay đổi dữ liệu.
	CSRFHeader = "X-Requested-With"
	// CSRFHeaderValue là giá trị bắt buộc của CSRFHeader.
	CSRFHeaderValue = "XMLHttpRequest"

	argonMemory      = 64 * 1024
	argonIterations  = 3
	argonParallelism = 2
	argonSaltLength  = 16
	argonKeyLength   = 32

	sessionTokenBytes = 32
)

var (
	// ErrInvalidHash được trả về khi chuỗi hash không đúng định dạng PHC của Argon2id.
	ErrInvalidHash = errors.New("auth: invalid argon2id hash")
	// ErrSessionNotFound được trả về khi session không tồn tại hoặc đã hết hạn.
	ErrSessionNotFound = redisstore.ErrNotFound
)

// HashPassword băm mật khẩu bằng Argon2id và trả về chuỗi PHC.
func HashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate password salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, argonIterations, argonMemory, argonParallelism, argonKeyLength)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonIterations, argonParallelism,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

type argonParams struct {
	memory      uint32
	iterations  uint32
	parallelism uint8
	salt        []byte
	key         []byte
}

func parsePHC(encoded string) (argonParams, error) {
	var p argonParams
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return p, ErrInvalidHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return p, ErrInvalidHash
	}
	var memory, iterations uint32
	var parallelism uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &iterations, &parallelism); err != nil {
		return p, ErrInvalidHash
	}
	if memory == 0 || iterations == 0 || parallelism == 0 || memory > 1024*1024 || iterations > 20 {
		return p, ErrInvalidHash
	}
	if parts[3] != "m="+strconv.FormatUint(uint64(memory), 10)+",t="+strconv.FormatUint(uint64(iterations), 10)+",p="+strconv.FormatUint(uint64(parallelism), 10) {
		return p, ErrInvalidHash
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return p, ErrInvalidHash
	}
	key, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(key) < 16 || len(key) > 64 {
		return p, ErrInvalidHash
	}
	p.memory = memory
	p.iterations = iterations
	p.parallelism = parallelism
	p.salt = salt
	p.key = key
	return p, nil
}

// VerifyPassword kiểm tra mật khẩu với chuỗi PHC Argon2id.
// Chuỗi hash sai định dạng trả về ErrInvalidHash.
func VerifyPassword(password, encoded string) (bool, error) {
	p, err := parsePHC(encoded)
	if err != nil {
		return false, err
	}
	candidate := argon2.IDKey([]byte(password), p.salt, p.iterations, p.memory, p.parallelism, uint32(len(p.key)))
	return subtle.ConstantTimeCompare(candidate, p.key) == 1, nil
}

// ValidNewPassword cho biết mật khẩu mới có độ dài từ 8 đến 128 ký tự.
func ValidNewPassword(password string) bool {
	n := utf8.RuneCountInString(password)
	return n >= 8 && n <= 128
}

// NewSessionToken sinh token session gồm 32 byte ngẫu nhiên, mã hóa base64url không padding.
func NewSessionToken() (string, error) {
	buf := make([]byte, sessionTokenBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate session token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// HasCSRFHeader cho biết request có header X-Requested-With: XMLHttpRequest.
func HasCSRFHeader(r *http.Request) bool {
	return r.Header.Get(CSRFHeader) == CSRFHeaderValue
}

// IsStateChanging cho biết method có thay đổi dữ liệu và cần header CSRF.
func IsStateChanging(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

// Sessions quản lý session Admin trên Redis. Redis chỉ lưu SHA-256 của token.
type Sessions struct {
	redis  *redisstore.Store
	ttl    time.Duration
	secure bool
}

// NewSessions tạo bộ quản lý session. ttl tương ứng ADMIN_SESSION_TTL_MIN.
func NewSessions(redis *redisstore.Store, ttl time.Duration, secure bool) *Sessions {
	return &Sessions{redis: redis, ttl: ttl, secure: secure}
}

// TTL trả về thời hạn session.
func (s *Sessions) TTL() time.Duration {
	return s.ttl
}

// Create lưu session mới và trả về token để đặt vào cookie.
func (s *Sessions) Create(ctx context.Context, session redisstore.AdminSession) (string, error) {
	token, err := NewSessionToken()
	if err != nil {
		return "", err
	}
	if session.CreatedAt.IsZero() {
		session.CreatedAt = time.Now().UTC()
	}
	if err := s.redis.SaveAdminSession(ctx, token, session, s.ttl); err != nil {
		return "", err
	}
	return token, nil
}

// Get đọc session theo token và gia hạn thời hạn khi session còn hiệu lực.
func (s *Sessions) Get(ctx context.Context, token string) (*redisstore.AdminSession, error) {
	if token == "" {
		return nil, ErrSessionNotFound
	}
	return s.redis.GetAdminSession(ctx, token, s.ttl)
}

// Delete xóa session của token.
func (s *Sessions) Delete(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.redis.DeleteAdminSession(ctx, token)
}

// DeleteOthers xóa các session khác của tài khoản và giữ session của keepToken.
func (s *Sessions) DeleteOthers(ctx context.Context, adminID, keepToken string) error {
	return s.redis.DeleteOtherAdminSessions(ctx, adminID, keepToken)
}

// TokenFromRequest lấy token session từ cookie.
func TokenFromRequest(r *http.Request) string {
	c, err := r.Cookie(SessionCookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

// SetCookie ghi cookie session mới hoặc gia hạn cookie hiện tại.
func (s *Sessions) SetCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     SessionCookiePath,
		MaxAge:   int(s.ttl / time.Second),
		HttpOnly: true,
		Secure:   s.secure,
		SameSite: http.SameSiteStrictMode,
	})
}

// ClearCookie ghi cookie xóa session với Max-Age=0.
func (s *Sessions) ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     SessionCookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.secure,
		SameSite: http.SameSiteStrictMode,
	})
}
