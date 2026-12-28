package frontend

// Giao thức mm.v1 dùng chung quy ước dây với relay.v1 của Game Relay Server:
// frame nhị phân [opcode u8][peer_id u16 big-endian][payload].
// Đặc tả ở docs/game-client/protocol/README.md.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Subprotocol là phiên bản giao thức mà client phải đề nghị khi handshake.
const Subprotocol = "mm.v1"

const (
	headerSize   = 3
	maxJSONDepth = 16
	pingSize     = 8

	opResponse byte = 0x06
	opPing     byte = 0x30
	opPong     byte = 0x31
)

// commandOpcodes ánh xạ opcode client sang tên lệnh.
var commandOpcodes = map[byte]string{
	0x32: "authenticate",
	0x33: "list_games",

	0x40: "find_solo_match",
	0x41: "cancel_solo_match",

	0x42: "create_team_match",
	0x43: "join_team_match",
	0x44: "leave_team_match",
	0x45: "find_team_match",
	0x46: "cancel_team_match",
	0x47: "team_match_ready",
	0x48: "rotate_team_match_code",
	0x49: "team_match_return",
	0x4A: "kick_team_match_member",
	0x4B: "list_solo_match_modes",
	0x4C: "list_team_match_modes",

	0x50: "create_custom_match",
	0x51: "join_custom_match",
	0x52: "list_custom_matches",
	0x53: "leave_custom_match",
	0x54: "kick_custom_match_member",
	0x55: "rotate_custom_match_code",
	0x56: "change_custom_match_team",
	0x57: "add_custom_match_bot",
	0x58: "remove_custom_match_bot",
	0x59: "start_custom_match",
	0x5A: "custom_match_ready",
	0x5B: "custom_match_return",
	0x5C: "list_custom_match_modes",
}

// commandFields là các trường được phép trong data của mỗi lệnh.
var commandFields = map[string][]string{
	"authenticate": {"access_token"},
	"list_games":   {},

	"find_solo_match":   {"game_code", "mode", "region", "user_data"},
	"cancel_solo_match": {"ticket_id"},

	"list_solo_match_modes":   {"game_code"},
	"list_team_match_modes":   {"game_code"},
	"list_custom_match_modes": {"game_code"},

	"create_team_match":      {"game_code", "mode", "region", "user_data"},
	"join_team_match":        {"game_code", "invite_code", "user_data"},
	"leave_team_match":       {"game_code"},
	"find_team_match":        {"game_code"},
	"cancel_team_match":      {"game_code"},
	"team_match_ready":       {"game_code", "ready_id", "ready"},
	"rotate_team_match_code": {"game_code"},
	"team_match_return":      {"game_code"},
	"kick_team_match_member": {"game_code", "member_id"},

	"create_custom_match":      {"game_code", "mode", "region", "public", "user_data"},
	"join_custom_match":        {"game_code", "custom_match_id", "invite_code", "user_data"},
	"list_custom_matches":      {"game_code", "page", "page_size"},
	"leave_custom_match":       {"game_code", "custom_match_id"},
	"kick_custom_match_member": {"game_code", "custom_match_id", "member_id"},
	"rotate_custom_match_code": {"game_code", "custom_match_id"},
	"change_custom_match_team": {"game_code", "custom_match_id", "team"},
	"add_custom_match_bot":     {"game_code", "custom_match_id", "team"},
	"remove_custom_match_bot":  {"game_code", "custom_match_id", "member_id"},
	"start_custom_match":       {"game_code", "custom_match_id"},
	"custom_match_ready":       {"game_code", "custom_match_id", "ready_id", "ready"},
	"custom_match_return":      {"game_code", "custom_match_id"},
}

// eventOpcodes ánh xạ tên sự kiện sang opcode server.
var eventOpcodes = map[string]byte{
	"queued":       0x60,
	"canceled":     0x61,
	"match_found":  0x62,
	"match_failed": 0x63,

	"team_match_updated": 0x68,
	"team_match_invite":  0x69,
	"team_match_left":    0x6A,

	"custom_match_updated":      0x70,
	"custom_match_invite":       0x71,
	"custom_match_left":         0x72,
	"custom_match_start_failed": 0x73,
}

// command là lệnh đang được readLoop xử lý.
type command struct {
	requestID *uint32
	action    *string
	replied   bool
}

// responseMessage là payload của frame Response (0x06).
type responseMessage struct {
	RequestID    *uint32 `json:"request_id"`
	Action       *string `json:"action"`
	Success      bool    `json:"success"`
	ErrorCode    *string `json:"error_code"`
	ErrorMessage *string `json:"error_message"`
	Data         any     `json:"data"`
}

func encodeFrame(opcode byte, payload []byte) []byte {
	frame := make([]byte, headerSize, headerSize+len(payload))
	frame[0] = opcode // peer_id luôn là 0 ở matchmaking.
	return append(frame, payload...)
}

// encodeEvent đổi một sự kiện JSON nội bộ {"type":...} thành frame {"data":{...}}.
func encodeEvent(event []byte) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(event, &fields); err != nil {
		return nil, fmt.Errorf("decode event: %w", err)
	}
	var kind string
	if err := json.Unmarshal(fields["type"], &kind); err != nil {
		return nil, fmt.Errorf("decode event type: %w", err)
	}
	opcode, ok := eventOpcodes[kind]
	if !ok {
		return nil, fmt.Errorf("unknown event type %q", kind)
	}
	delete(fields, "type")
	payload, err := json.Marshal(map[string]any{"data": fields})
	if err != nil {
		return nil, fmt.Errorf("encode event: %w", err)
	}
	return encodeFrame(opcode, payload), nil
}

// decodeError mô tả vì sao một frame lệnh bị từ chối.
type decodeError struct {
	command
	code    string
	message string
}

func within(payload []byte, depth int) bool {
	level, inString, escaped := 0, false, false
	for _, b := range payload {
		switch {
		case escaped:
			escaped = false
		case inString:
			escaped = b == '\\'
			inString = b != '"'
		case b == '"':
			inString = true
		case b == '{' || b == '[':
			if level++; level > depth {
				return false
			}
		case b == '}' || b == ']':
			level--
		}
	}
	return true
}

// requestEnvelope đọc {request_id, data}; trường lạ bị bỏ qua, khóa trùng bị từ chối.
func requestEnvelope(payload []byte) (requestID *uint32, data json.RawMessage, ok bool) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return nil, nil, false
	}
	seen := map[string]bool{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return requestID, nil, false
		}
		key, _ := token.(string)
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return requestID, nil, false
		}
		if key != "request_id" && key != "data" {
			continue
		}
		if seen[key] {
			return nil, nil, false
		}
		seen[key] = true
		if key == "data" {
			data = value
			continue
		}
		if n, err := strconv.ParseUint(string(value), 10, 32); err == nil && n > 0 && n <= math.MaxUint32 {
			id := uint32(n)
			requestID = &id
		}
	}
	if _, err := decoder.Token(); err != nil {
		return requestID, nil, false
	}
	if _, err := decoder.Token(); err != io.EOF {
		return requestID, nil, false
	}
	return requestID, data, true
}

// decodeCommand giải mã một frame lệnh (mọi opcode trừ PING).
func decodeCommand(frame []byte) (command, ClientMessage, map[string]json.RawMessage, *decodeError) {
	var cmd command
	var name string
	reject := func(code, message string) (command, ClientMessage, map[string]json.RawMessage, *decodeError) {
		return cmd, ClientMessage{}, nil, &decodeError{command: cmd, code: code, message: message}
	}
	if len(frame) > 0 {
		if known, ok := commandOpcodes[frame[0]]; ok {
			name = known
			action := strings.ToUpper(name)
			cmd.action = &action
		}
	}
	if len(frame) < headerSize || name == "" {
		return reject(CodeInvalidFrame, "invalid frame")
	}
	payload := bytes.TrimSpace(frame[headerSize:])
	if !utf8.Valid(payload) || !within(payload, maxJSONDepth) {
		return reject(CodeInvalidRequest, "invalid request")
	}
	requestID, data, ok := requestEnvelope(payload)
	cmd.requestID = requestID
	if !ok {
		return reject(CodeInvalidRequest, "invalid request")
	}
	if binary.BigEndian.Uint16(frame[1:headerSize]) != 0 {
		return reject(CodeInvalidFrame, "peer_id must be 0")
	}
	data = bytes.TrimSpace(data)
	if requestID == nil || len(data) == 0 || data[0] != '{' {
		return reject(CodeInvalidRequest, "request_id and a data object are required")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return reject(CodeInvalidRequest, "invalid request")
	}
	for field := range fields {
		if !slices.Contains(commandFields[name], field) {
			return reject(CodeInvalidRequest, "data has an unknown field")
		}
	}
	return cmd, newClientMessage(name, fields), fields, nil
}
