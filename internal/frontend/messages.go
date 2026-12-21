// Package frontend phục vụ WebSocket ghép trận cho Game Client.
package frontend

import (
	"bytes"
	"encoding/json"
)

// Mã lỗi WebSocket theo API_CONTRACTS.md mục 1.4.
const (
	CodeInvalidPayload = "INVALID_PAYLOAD"
	CodeInvalidToken   = "INVALID_TOKEN"
	CodeUserBanned     = "USER_BANNED"
	CodeAlreadyInQueue = "ALREADY_IN_QUEUE"
	CodeGameNotFound   = "GAME_NOT_FOUND"
	CodeGameDisabled   = "GAME_DISABLED"
	CodeInvalidMode    = "INVALID_MODE"
	CodeRateLimited    = "RATE_LIMITED"
	CodeTicketNotFound = "TICKET_NOT_FOUND"
	CodeInternalError  = "INTERNAL_ERROR"
)

// ClientMessage là message JSON client gửi lên.
type ClientMessage struct {
	Type     string
	Token    string
	GameID   string
	Mode     string
	Region   string
	TicketID string
	UserData json.RawMessage

	hasTicketID bool
	hasUserData bool
}

// QueuedMessage là phản hồi queued.
type QueuedMessage struct {
	Type       string `json:"type"`
	TicketID   string `json:"ticket_id"`
	GameID     string `json:"game_id"`
	Mode       string `json:"mode"`
	Region     string `json:"region"`
	MaxWaitSec int    `json:"max_wait_sec"`
	QueuedAt   int64  `json:"queued_at"`
}

// CanceledMessage là phản hồi canceled.
type CanceledMessage struct {
	Type     string `json:"type"`
	TicketID string `json:"ticket_id"`
	Reason   string `json:"reason"`
}

// PongMessage là phản hồi pong.
type PongMessage struct {
	Type       string `json:"type"`
	ServerTime int64  `json:"server_time"`
}

// ErrorMessage là phản hồi lỗi. TicketID bằng nil được ghi thành null.
type ErrorMessage struct {
	Type     string  `json:"type"`
	Code     string  `json:"code"`
	Message  string  `json:"message"`
	TicketID *string `json:"ticket_id"`
}

func newError(code, message string, ticketID *string) ErrorMessage {
	return ErrorMessage{Type: "error", Code: code, Message: message, TicketID: ticketID}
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

// parseClientMessage giải mã một frame JSON. ok=false khi JSON không phải object.
func parseClientMessage(data []byte) (ClientMessage, map[string]json.RawMessage, bool) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return ClientMessage{}, nil, false
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil {
		return ClientMessage{}, nil, false
	}
	var msg ClientMessage
	var valid bool
	msg.Type, _, valid = stringField(fields, "type")
	if !valid {
		return msg, fields, false
	}
	msg.Token, _, _ = stringField(fields, "token")
	msg.GameID, _, _ = stringField(fields, "game_id")
	msg.Mode, _, _ = stringField(fields, "mode")
	msg.Region, _, _ = stringField(fields, "region")
	var present bool
	msg.TicketID, present, _ = stringField(fields, "ticket_id")
	msg.hasTicketID = present && msg.TicketID != ""
	if raw, present := fields["user_data"]; present {
		msg.hasUserData = true
		msg.UserData = raw
	}
	return msg, fields, true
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
