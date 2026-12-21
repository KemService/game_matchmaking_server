// Package games định nghĩa model Game, Mode và kiểm tra modes_json.
package games

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"time"
	"unicode/utf8"
)

var modeIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,63}$`)

// Mode là một phần tử của modes_json.
type Mode struct {
	ModeID               string  `json:"mode_id"`
	DisplayName          string  `json:"display_name"`
	Enabled              bool    `json:"enabled"`
	TeamCount            int     `json:"team_count"`
	PlayersPerTeam       int     `json:"players_per_team"`
	InitialMMRRange      float64 `json:"initial_mmr_range"`
	ExpandStep           float64 `json:"expand_step"`
	ExpandIntervalSec    int     `json:"expand_interval_sec"`
	MaxMMRRange          float64 `json:"max_mmr_range"`
	MaxWaitSec           int     `json:"max_wait_sec"`
	AllowBotFill         bool    `json:"allow_bot_fill"`
	ReadyCheckEnabled    bool    `json:"ready_check_enabled"`
	ReadyCheckTimeoutSec int     `json:"ready_check_timeout_sec"`
}

// Game là cấu hình một game.
type Game struct {
	GameID      string    `json:"game_id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	Modes       []Mode    `json:"modes"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// LobbySize là số người tối đa trong một lobby.
func (m Mode) LobbySize() int {
	return m.TeamCount * m.PlayersPerTeam
}

// ValidationError chỉ ra trường không hợp lệ, ví dụ "modes[0].team_count".
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

// Details trả về nội dung details cho envelope lỗi VALIDATION_ERROR.
func (e *ValidationError) Details() map[string]string {
	return map[string]string{"field": e.Field}
}

func invalid(field, format string, args ...any) error {
	return &ValidationError{Field: field, Message: fmt.Sprintf(format, args...)}
}

var requiredModeFields = []string{
	"mode_id",
	"display_name",
	"enabled",
	"team_count",
	"players_per_team",
	"initial_mmr_range",
	"expand_step",
	"expand_interval_sec",
	"max_mmr_range",
	"max_wait_sec",
	"allow_bot_fill",
	"ready_check_enabled",
	"ready_check_timeout_sec",
}

var allowedModeFields = func() map[string]struct{} {
	m := make(map[string]struct{}, len(requiredModeFields))
	for _, f := range requiredModeFields {
		m[f] = struct{}{}
	}
	return m
}()

// ParseModes giải mã và kiểm tra modes_json theo JSON Schema ở DATABASE_AND_CONFIG.md mục 2.1
// cùng các ràng buộc bổ sung. ticketStateTTLSec là giá trị TICKET_STATE_TTL_SEC.
func ParseModes(data []byte, ticketStateTTLSec int) ([]Mode, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		return nil, invalid("modes", "modes is required")
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		var typeErr *json.UnmarshalTypeError
		if json.Unmarshal(data, new(any)) != nil {
			return nil, invalid("modes", "modes is not valid JSON")
		}
		_ = typeErr
		return nil, invalid("modes", "modes must be an array")
	}
	if len(raw) < 1 {
		return nil, invalid("modes", "modes must contain at least 1 item")
	}
	if len(raw) > 50 {
		return nil, invalid("modes", "modes must contain at most 50 items")
	}

	modes := make([]Mode, 0, len(raw))
	seen := make(map[string]int, len(raw))
	for i, item := range raw {
		mode, err := parseMode(i, item, ticketStateTTLSec)
		if err != nil {
			return nil, err
		}
		if prev, dup := seen[mode.ModeID]; dup {
			return nil, invalid(modeField(i, "mode_id"), "mode_id %q duplicates modes[%d].mode_id", mode.ModeID, prev)
		}
		seen[mode.ModeID] = i
		modes = append(modes, mode)
	}
	return modes, nil
}

func modeField(i int, name string) string {
	return fmt.Sprintf("modes[%d].%s", i, name)
}

func parseMode(i int, item json.RawMessage, ticketStateTTLSec int) (Mode, error) {
	var mode Mode
	prefix := fmt.Sprintf("modes[%d]", i)
	trimmed := bytes.TrimSpace(item)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return mode, invalid(prefix, "mode must be an object")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil {
		return mode, invalid(prefix, "mode must be an object")
	}

	for _, name := range sortedKeys(fields) {
		if _, ok := allowedModeFields[name]; !ok {
			return mode, invalid(modeField(i, name), "unknown field")
		}
	}
	for _, name := range requiredModeFields {
		value, ok := fields[name]
		if !ok || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return mode, invalid(modeField(i, name), "field is required")
		}
	}

	var err error
	if mode.ModeID, err = readString(fields["mode_id"], modeField(i, "mode_id")); err != nil {
		return mode, err
	}
	if !modeIDPattern.MatchString(mode.ModeID) {
		return mode, invalid(modeField(i, "mode_id"), "mode_id must match ^[a-z0-9][a-z0-9_-]{1,63}$")
	}

	if mode.DisplayName, err = readString(fields["display_name"], modeField(i, "display_name")); err != nil {
		return mode, err
	}
	if n := utf8.RuneCountInString(mode.DisplayName); n < 1 || n > 100 {
		return mode, invalid(modeField(i, "display_name"), "display_name length must be between 1 and 100")
	}

	if mode.Enabled, err = readBool(fields["enabled"], modeField(i, "enabled")); err != nil {
		return mode, err
	}
	if mode.TeamCount, err = readInt(fields["team_count"], modeField(i, "team_count")); err != nil {
		return mode, err
	}
	if mode.TeamCount < 1 || mode.TeamCount > 100 {
		return mode, invalid(modeField(i, "team_count"), "team_count must be between 1 and 100")
	}
	if mode.PlayersPerTeam, err = readInt(fields["players_per_team"], modeField(i, "players_per_team")); err != nil {
		return mode, err
	}
	if mode.PlayersPerTeam < 1 || mode.PlayersPerTeam > 100 {
		return mode, invalid(modeField(i, "players_per_team"), "players_per_team must be between 1 and 100")
	}
	if mode.TeamCount*mode.PlayersPerTeam > 200 {
		return mode, invalid(modeField(i, "players_per_team"), "team_count * players_per_team must not exceed 200")
	}

	if mode.InitialMMRRange, err = readNumber(fields["initial_mmr_range"], modeField(i, "initial_mmr_range")); err != nil {
		return mode, err
	}
	if mode.InitialMMRRange < 0 {
		return mode, invalid(modeField(i, "initial_mmr_range"), "initial_mmr_range must be >= 0")
	}
	if mode.ExpandStep, err = readNumber(fields["expand_step"], modeField(i, "expand_step")); err != nil {
		return mode, err
	}
	if mode.ExpandStep < 0 {
		return mode, invalid(modeField(i, "expand_step"), "expand_step must be >= 0")
	}
	if mode.ExpandIntervalSec, err = readInt(fields["expand_interval_sec"], modeField(i, "expand_interval_sec")); err != nil {
		return mode, err
	}
	if mode.ExpandIntervalSec < 1 {
		return mode, invalid(modeField(i, "expand_interval_sec"), "expand_interval_sec must be >= 1")
	}
	if mode.MaxMMRRange, err = readNumber(fields["max_mmr_range"], modeField(i, "max_mmr_range")); err != nil {
		return mode, err
	}
	if mode.MaxMMRRange < 0 {
		return mode, invalid(modeField(i, "max_mmr_range"), "max_mmr_range must be >= 0")
	}
	if mode.MaxMMRRange < mode.InitialMMRRange {
		return mode, invalid(modeField(i, "max_mmr_range"), "max_mmr_range must be >= initial_mmr_range")
	}

	if mode.MaxWaitSec, err = readInt(fields["max_wait_sec"], modeField(i, "max_wait_sec")); err != nil {
		return mode, err
	}
	if mode.MaxWaitSec < 5 || mode.MaxWaitSec > 3600 {
		return mode, invalid(modeField(i, "max_wait_sec"), "max_wait_sec must be between 5 and 3600")
	}
	if mode.MaxWaitSec >= ticketStateTTLSec {
		return mode, invalid(modeField(i, "max_wait_sec"), "max_wait_sec must be less than TICKET_STATE_TTL_SEC (%d)", ticketStateTTLSec)
	}

	if mode.AllowBotFill, err = readBool(fields["allow_bot_fill"], modeField(i, "allow_bot_fill")); err != nil {
		return mode, err
	}
	if mode.ReadyCheckEnabled, err = readBool(fields["ready_check_enabled"], modeField(i, "ready_check_enabled")); err != nil {
		return mode, err
	}
	if mode.ReadyCheckTimeoutSec, err = readInt(fields["ready_check_timeout_sec"], modeField(i, "ready_check_timeout_sec")); err != nil {
		return mode, err
	}
	if mode.ReadyCheckTimeoutSec < 5 || mode.ReadyCheckTimeoutSec > 60 {
		return mode, invalid(modeField(i, "ready_check_timeout_sec"), "ready_check_timeout_sec must be between 5 and 60")
	}
	return mode, nil
}

func sortedKeys(fields map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	return keys
}

func decodeNumber(raw json.RawMessage) (json.Number, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", false
	}
	n, ok := v.(json.Number)
	return n, ok
}

func readString(raw json.RawMessage, field string) (string, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil || bytes.TrimSpace(raw)[0] != '"' {
		return "", invalid(field, "must be a string")
	}
	return s, nil
}

func readBool(raw json.RawMessage, field string) (bool, error) {
	switch string(bytes.TrimSpace(raw)) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, invalid(field, "must be a boolean")
	}
}

func readNumber(raw json.RawMessage, field string) (float64, error) {
	n, ok := decodeNumber(raw)
	if !ok {
		return 0, invalid(field, "must be a number")
	}
	f, err := n.Float64()
	if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
		return 0, invalid(field, "must be a number")
	}
	return f, nil
}

func readInt(raw json.RawMessage, field string) (int, error) {
	n, ok := decodeNumber(raw)
	if !ok {
		return 0, invalid(field, "must be an integer")
	}
	if i, err := n.Int64(); err == nil {
		return int(i), nil
	}
	f, err := n.Float64()
	if err != nil || math.Trunc(f) != f || math.Abs(f) > math.MaxInt32 {
		return 0, invalid(field, "must be an integer")
	}
	return int(f), nil
}
