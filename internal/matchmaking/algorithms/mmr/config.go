package mmr

import (
	"encoding/json"
	"math"
	"strconv"

	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking"
)

const ID = "mmr"

type Algorithm struct{}

type Config struct {
	TeamCount         int     `json:"team_count"`
	PlayersPerTeam    int     `json:"players_per_team"`
	TeamBalanceMethod string  `json:"team_balance_method"`
	InitialMMRRange   float64 `json:"initial_mmr_range"`
	ExpandStep        float64 `json:"expand_step"`
	ExpandIntervalSec int     `json:"expand_interval_sec"`
	MaxMMRRange       float64 `json:"max_mmr_range"`
	MaxWaitSec        int     `json:"max_wait_sec"`
	AllowBotFill      bool    `json:"allow_bot_fill"`
	BotFillAfterSec   int     `json:"bot_fill_after_sec"`
	MinRealPlayers    int     `json:"min_real_players"`
	BotDistribution   string  `json:"bot_distribution"`
	AllowFullBotTeam  bool    `json:"allow_full_bot_team"`
}

func bound(n float64) *float64 { return &n }

var schema = matchmaking.Schema{ID: ID, Name: "MMR", Fields: []matchmaking.Field{
	{Key: "team_count", Label: "Số đội", Group: "Đội", Type: "integer", Default: 2, Min: bound(1), Max: bound(100)},
	{Key: "players_per_team", Label: "Người mỗi đội", Group: "Đội", Type: "integer", Default: 1, Min: bound(1), Max: bound(100)},
	{Key: "team_balance_method", Label: "Phương pháp chia đội", Group: "Đội", Type: "select", Default: "round_robin", Options: []string{"round_robin", "snake_draft", "random"}},
	{Key: "initial_mmr_range", Label: "Khoảng MMR ban đầu", Group: "MMR", Type: "number", Default: 100, Min: bound(0)},
	{Key: "expand_step", Label: "Mức tăng khoảng MMR", Group: "MMR", Type: "number", Default: 50, Min: bound(0)},
	{Key: "expand_interval_sec", Label: "Chu kỳ mở rộng (giây)", Group: "MMR", Type: "integer", Default: 10, Min: bound(1), Max: bound(math.MaxInt32)},
	{Key: "max_mmr_range", Label: "Khoảng MMR tối đa", Group: "MMR", Type: "number", Default: 600, Min: bound(0)},
	{Key: "max_wait_sec", Label: "Chờ tối đa (giây, 0 là không giới hạn)", Group: "Thời gian và bot", Type: "integer", Default: 60, Min: bound(0), Max: bound(3600), ZeroOrGreaterThan: "bot_fill_after_sec"},
	{Key: "allow_bot_fill", Label: "Cho phép bổ sung bot", Group: "Thời gian và bot", Type: "boolean", Default: false},
	{Key: "bot_fill_after_sec", Label: "Thêm bot sau (giây)", Group: "Thời gian và bot", Type: "integer", Default: 30, Min: bound(0), Max: bound(3600), EnabledBy: "allow_bot_fill"},
	{Key: "min_real_players", Label: "Số người thật tối thiểu", Group: "Thời gian và bot", Type: "integer", Default: 1, Min: bound(1), Max: bound(200), EnabledBy: "allow_bot_fill"},
	{Key: "bot_distribution", Label: "Phân bổ bot", Group: "Thời gian và bot", Type: "select", Default: "balanced", Options: []string{"balanced", "random", "concentrated"}, EnabledBy: "allow_bot_fill"},
	{Key: "allow_full_bot_team", Label: "Cho phép đội toàn bot", Group: "Thời gian và bot", Type: "boolean", Default: true, EnabledBy: "allow_bot_fill"},
}}

func (Algorithm) Schema() matchmaking.Schema { return schema }

func invalid(field, message string) error {
	return &matchmaking.ConfigError{Field: field, Message: message}
}

func (Algorithm) ParseConfig(raw json.RawMessage) (matchmaking.Matcher, error) {
	var values map[string]any
	if err := json.Unmarshal(raw, &values); err != nil || values == nil {
		return nil, invalid("", "must be an object")
	}
	known := make(map[string]bool, len(schema.Fields))
	for _, field := range schema.Fields {
		known[field.Key] = true
		v, exists := values[field.Key]
		if !exists {
			v = field.Default
			values[field.Key] = v
		}
		switch field.Type {
		case "integer", "number":
			n, ok := v.(float64)
			if i, isInt := v.(int); isInt {
				n, ok = float64(i), true
			}
			if !ok || (field.Type == "integer" && math.Trunc(n) != n) || (field.Min != nil && n < *field.Min) || (field.Max != nil && n > *field.Max) {
				return nil, invalid(field.Key, "invalid numeric value")
			}
			if field.Type == "integer" {
				values[field.Key] = int(n)
			}
		case "boolean":
			if _, ok := v.(bool); !ok {
				return nil, invalid(field.Key, "must be a boolean")
			}
		case "select":
			valid := false
			for _, option := range field.Options {
				if v == option {
					valid = true
					break
				}
			}
			if !valid {
				return nil, invalid(field.Key, "unsupported option")
			}
		}
	}
	for k := range values {
		if !known[k] {
			return nil, invalid(k, "unknown field")
		}
	}
	data, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	size := cfg.TeamCount * cfg.PlayersPerTeam
	if size > 200 {
		return nil, invalid("players_per_team", "lobby size must not exceed 200")
	}
	if cfg.MaxMMRRange < cfg.InitialMMRRange {
		return nil, invalid("max_mmr_range", "must be >= initial_mmr_range")
	}
	if cfg.AllowBotFill && cfg.MinRealPlayers > size {
		return nil, invalid("min_real_players", "must not exceed lobby size")
	}
	if cfg.AllowBotFill && cfg.MaxWaitSec != 0 && cfg.MaxWaitSec <= cfg.BotFillAfterSec {
		return nil, invalid("max_wait_sec", "must be 0 or greater than bot_fill_after_sec")
	}
	return cfg, nil
}

func (c Config) QueuePolicy() matchmaking.QueuePolicy {
	return matchmaking.QueuePolicy{MaxWaitSec: c.MaxWaitSec}
}

func score(raw json.RawMessage) float64 {
	var data map[string]json.RawMessage
	if err := json.Unmarshal(raw, &data); err != nil {
		return 0
	}
	var value float64
	if err := json.Unmarshal(data["mmr"], &value); err != nil {
		return 0
	}
	return value
}

func (Algorithm) PlayerAttributes(raw json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage(`{"mmr":` + strconv.FormatFloat(score(raw), 'g', -1, 64) + `}`), nil
}
