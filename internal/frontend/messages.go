// Package frontend phục vụ WebSocket ghép trận cho Game Client.
package frontend

import (
	"bytes"
	"encoding/json"
)

// Mã lỗi WebSocket theo docs/error-codes.md.
const (
	CodeInvalidFrame       = "INVALID_FRAME"
	CodeInvalidRequest     = "INVALID_REQUEST"
	CodeUnsupportedVersion = "UNSUPPORTED_VERSION"
	CodeInvalidToken       = "INVALID_TOKEN"
	CodeUserBanned         = "USER_BANNED"
	CodeAlreadyInQueue     = "ALREADY_IN_QUEUE"
	CodeGameNotFound       = "GAME_NOT_FOUND"
	CodeGameDisabled       = "GAME_DISABLED"
	CodeInvalidMode        = "INVALID_MODE"
	CodeRateLimited        = "RATE_LIMITED"
	CodeTicketNotFound     = "TICKET_NOT_FOUND"
	CodeInternalError      = "INTERNAL_ERROR"

	CodeNotAuthenticated     = "NOT_AUTHENTICATED"
	CodeAlreadyAuthenticated = "ALREADY_AUTHENTICATED"
	CodeAccountArchived      = "ACCOUNT_ARCHIVED"
)

// ClientMessage là lệnh client gửi lên; Type là tên lệnh suy ra từ opcode.
type ClientMessage struct {
	Type        string
	AccessToken string
	GameCode    string // mã client gửi
	GameID      string // id nội bộ, tra từ GameCode
	Mode        string
	Region      string
	TicketID    string
	UserData    json.RawMessage

	hasTicketID bool
	hasUserData bool
}

// QueuedMessage là sự kiện queued.
type QueuedMessage struct {
	Type       string `json:"type"`
	TicketID   string `json:"ticket_id"`
	GameID     string `json:"game_id"`
	Mode       string `json:"mode"`
	Region     string `json:"region"`
	MaxWaitSec int    `json:"max_wait_sec"`
	QueuedAt   int64  `json:"queued_at"`
}

// CanceledMessage là sự kiện canceled.
type CanceledMessage struct {
	Type     string `json:"type"`
	TicketID string `json:"ticket_id"`
	Reason   string `json:"reason"`
}

// MatchFailedMessage là sự kiện match_failed cho ticket đã vào hàng đợi.
type MatchFailedMessage struct {
	Type         string `json:"type"`
	TicketID     string `json:"ticket_id"`
	ErrorCode    string `json:"error_code"`
	ErrorMessage string `json:"error_message"`
}

func stringField(fields map[string]json.RawMessage, name string) (string, bool, bool) {
	raw, ok := fields[name]
	if !ok {
		return "", false, true
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return "", true, true
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil || bytes.TrimSpace(raw)[0] != '"' {
		return "", true, false
	}
	return s, true, true
}

// newClientMessage đọc các trường chung từ data của một lệnh.
func newClientMessage(name string, fields map[string]json.RawMessage) ClientMessage {
	msg := ClientMessage{Type: name}
	msg.AccessToken, _, _ = stringField(fields, "access_token")
	msg.GameCode, _, _ = stringField(fields, "game_code")
	msg.Mode, _, _ = stringField(fields, "mode")
	msg.Region, _, _ = stringField(fields, "region")
	var present bool
	msg.TicketID, present, _ = stringField(fields, "ticket_id")
	msg.hasTicketID = present && msg.TicketID != ""
	if raw, present := fields["user_data"]; present {
		msg.hasUserData = true
		msg.UserData = raw
	}
	return msg
}

// userDataObject trả về user_data khi nó là JSON object.
func userDataObject(raw json.RawMessage) (json.RawMessage, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return nil, false
	}
	return json.RawMessage(trimmed), true
}

func fieldsAreStrings(fields map[string]json.RawMessage, names ...string) bool {
	for _, name := range names {
		if _, _, ok := stringField(fields, name); !ok {
			return false
		}
	}
	return true
}
