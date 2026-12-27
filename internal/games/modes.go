// Package games định nghĩa model Game, Mode và kiểm tra modes_json.
package games

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking/registry"
	"regexp"
	"time"
	"unicode/utf8"
)

var modeIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,63}$`)

// Mode là một phần tử của modes_json.
type Mode struct {
	ModeID               string          `json:"mode_id"`
	DisplayName          string          `json:"display_name"`
	Enabled              bool            `json:"enabled"`
	Algorithm            string          `json:"algorithm"`
	AlgorithmConfig      json.RawMessage `json:"algorithm_config"`
	ReadyCheckEnabled    bool            `json:"ready_check_enabled"`
	ReadyCheckTimeoutSec int             `json:"ready_check_timeout_sec"`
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

func (m Mode) Matcher() (matchmaking.Matcher, error) {
	algorithm, ok := registry.Lookup(m.Algorithm)
	if !ok {
		return nil, &matchmaking.ConfigError{Field: "algorithm", Message: "unsupported algorithm"}
	}
	return algorithm.ParseConfig(m.AlgorithmConfig)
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
	"algorithm",
	"algorithm_config",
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

// ParseModes giải mã và kiểm tra modes_json theo các ràng buộc trong docs/admin.md
// cùng các ràng buộc của thuật toán được chọn.
func ParseModes(data []byte) ([]Mode, error) {
	return parseModes(data, false)
}

func ParseCustomMatchModes(data []byte) ([]Mode, error) {
	return parseModes(data, true)
}

func parseModes(data []byte, room bool) ([]Mode, error) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		return nil, invalid("modes", "modes is required")
	}
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		if json.Unmarshal(data, new(any)) != nil {
			return nil, invalid("modes", "modes is not valid JSON")
		}
		return nil, invalid("modes", "modes must be an array")
	}
	if len(raw) > 50 {
		return nil, invalid("modes", "modes must contain at most 50 items")
	}

	modes := make([]Mode, 0, len(raw))
	seen := make(map[string]int, len(raw))
	for i, item := range raw {
		mode, err := parseMode(i, item, room)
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

func parseMode(i int, item json.RawMessage, room bool) (Mode, error) {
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
		// Mode phòng luôn hỏi ready: cả hai trường ready check đều không bắt buộc.
		if room && !ok && (name == "ready_check_timeout_sec" || name == "ready_check_enabled") {
			continue
		}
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
	if mode.Algorithm, err = readString(fields["algorithm"], modeField(i, "algorithm")); err != nil {
		return mode, err
	}
	mode.AlgorithmConfig = fields["algorithm_config"]
	var configErr error
	if room {
		_, configErr = mode.CustomMatchRules()
	} else {
		_, configErr = mode.Matcher()
	}
	if err := configErr; err != nil {
		field := "algorithm_config"
		var cfgErr *matchmaking.ConfigError
		if errors.As(err, &cfgErr) && cfgErr.Field != "" {
			if cfgErr.Field == "algorithm" {
				field = "algorithm"
			} else {
				field += "." + cfgErr.Field
			}
		}
		return mode, invalid(modeField(i, field), "%s", err)
	}
	if room {
		// Cấu hình cũ có thể còn ready_check_enabled=false; giá trị đó bị bỏ qua.
		mode.ReadyCheckEnabled = true
	} else if mode.ReadyCheckEnabled, err = readBool(fields["ready_check_enabled"], modeField(i, "ready_check_enabled")); err != nil {
		return mode, err
	}
	if raw := fields["ready_check_timeout_sec"]; room && len(raw) == 0 {
		mode.ReadyCheckTimeoutSec = 30
	} else if mode.ReadyCheckTimeoutSec, err = readInt(raw, modeField(i, "ready_check_timeout_sec")); err != nil {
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

func readInt(raw json.RawMessage, field string) (int, error) {
	var value int
	if err := json.Unmarshal(raw, &value); err != nil {
		return 0, invalid(field, "must be an integer")
	}
	return value, nil
}
