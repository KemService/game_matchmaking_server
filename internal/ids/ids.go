// Package ids sinh ticket id, match id, join_token và Registration Key.
package ids

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/oklog/ulid/v2"
)

const (
	registrationKeyPrefix = "mm_reg_"
	randomTokenBytes      = 32
)

func newULID() (string, error) {
	id, err := ulid.New(ulid.Now(), rand.Reader)
	if err != nil {
		return "", fmt.Errorf("generate ulid: %w", err)
	}
	return id.String(), nil
}

// NewGameID trả về game_id dạng "game_" + ULID viết thường.
func NewGameID() (string, error) {
	id, err := newULID()
	if err != nil {
		return "", err
	}
	return "game_" + strings.ToLower(id), nil
}

// NewServerID trả về server_id dạng "srv_" + ULID viết thường.
func NewServerID() (string, error) {
	id, err := newULID()
	if err != nil {
		return "", err
	}
	return "srv_" + strings.ToLower(id), nil
}

// NewAnonymousUserID trả về user_id dạng "anon_" + ULID viết thường cho kết nối khi AUTH_MODE=disabled.
func NewAnonymousUserID() (string, error) {
	id, err := newULID()
	if err != nil {
		return "", err
	}
	return "anon_" + strings.ToLower(id), nil
}

// NewTicketID trả về ticket_id công khai dạng "tkt_" + ULID.
func NewTicketID() (string, error) {
	id, err := newULID()
	if err != nil {
		return "", err
	}
	return "tkt_" + id, nil
}

// NewMatchID trả về match_id dạng "m_" + ULID.
func NewMatchID() (string, error) {
	id, err := newULID()
	if err != nil {
		return "", err
	}
	return "m_" + id, nil
}

func randomBase64URL(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("read random bytes: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// NewJoinToken trả về 32 byte ngẫu nhiên, mã hóa base64url không padding.
func NewJoinToken() (string, error) {
	return randomBase64URL(randomTokenBytes)
}

// NewRegistrationKey trả về Registration Key dạng "mm_reg_" + 43 ký tự base64url.
func NewRegistrationKey() (string, error) {
	token, err := randomBase64URL(randomTokenBytes)
	if err != nil {
		return "", err
	}
	return registrationKeyPrefix + token, nil
}

// HashRegistrationKey trả về hex(SHA-256(key)), viết bằng chữ thường.
func HashRegistrationKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// RegistrationKeyPrefix trả về 16 ký tự đầu của key để nhận diện.
func RegistrationKeyPrefix(key string) string {
	if len(key) < 16 {
		return key
	}
	return key[:16]
}

// RegistrationKeyLast4 trả về 4 ký tự cuối của key.
func RegistrationKeyLast4(key string) string {
	if len(key) < 4 {
		return key
	}
	return key[len(key)-4:]
}
