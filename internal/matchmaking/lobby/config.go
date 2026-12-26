package lobby

import (
	"encoding/json"
	"math"

	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking"
)

type Config struct {
	TeamCount         int    `json:"team_count"`
	PlayersPerTeam    int    `json:"players_per_team"`
	TeamBalanceMethod string `json:"team_balance_method"`
	MaxWaitSec        int    `json:"max_wait_sec"`
	AllowBotFill      bool   `json:"allow_bot_fill"`
	BotFillAfterSec   int    `json:"bot_fill_after_sec"`
	MinRealPlayers    int    `json:"min_real_players"`
	BotDistribution   string `json:"bot_distribution"`
	AllowFullBotTeam  bool   `json:"allow_full_bot_team"`
}

func bound(n float64) *float64 { return &n }

var TeamFields = []matchmaking.Field{
	{Key: "team_count", Label: "Number of teams", Group: "Teams", Type: "integer", Default: 2, Min: bound(1), Max: bound(100)},
	{Key: "players_per_team", Label: "Players per team", Group: "Teams", Type: "integer", Default: 1, Min: bound(1), Max: bound(100)},
	{Key: "team_balance_method", Label: "Team balance method", Group: "Teams", Type: "select", Default: "round_robin", Options: []string{"round_robin", "snake_draft", "random"}},
}

var WaitFields = []matchmaking.Field{
	{Key: "max_wait_sec", Label: "Max wait (seconds, 0 = unlimited)", Group: "Timing and bots", Type: "integer", Default: 60, Min: bound(0), Max: bound(3600), ZeroOrGreaterThan: "bot_fill_after_sec"},
	{Key: "allow_bot_fill", Label: "Allow bot fill", Group: "Timing and bots", Type: "boolean", Default: false},
	{Key: "bot_fill_after_sec", Label: "Add bots after (seconds)", Group: "Timing and bots", Type: "integer", Default: 30, Min: bound(0), Max: bound(3600), EnabledBy: "allow_bot_fill"},
	{Key: "min_real_players", Label: "Minimum real players", Group: "Timing and bots", Type: "integer", Default: 1, Min: bound(1), Max: bound(200), EnabledBy: "allow_bot_fill"},
	{Key: "bot_distribution", Label: "Bot distribution", Group: "Timing and bots", Type: "select", Default: "balanced", Options: []string{"balanced", "random", "concentrated"}, EnabledBy: "allow_bot_fill"},
	{Key: "allow_full_bot_team", Label: "Allow all-bot teams", Group: "Timing and bots", Type: "boolean", Default: true, EnabledBy: "allow_bot_fill"},
}

func invalid(field, message string) error {
	return &matchmaking.ConfigError{Field: field, Message: message}
}

func ParseConfig(raw json.RawMessage, fields []matchmaking.Field, target any) error {
	var values map[string]any
	if err := json.Unmarshal(raw, &values); err != nil || values == nil {
		return invalid("", "must be an object")
	}
	known := make(map[string]bool, len(fields))
	for _, field := range fields {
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
				return invalid(field.Key, "invalid numeric value")
			}
			if field.Type == "integer" {
				values[field.Key] = int(n)
			}
		case "boolean":
			if _, ok := v.(bool); !ok {
				return invalid(field.Key, "must be a boolean")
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
				return invalid(field.Key, "unsupported option")
			}
		}
	}
	for k := range values {
		if !known[k] {
			return invalid(k, "unknown field")
		}
	}
	data, err := json.Marshal(values)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

func (cfg Config) Validate() error {
	size := cfg.TeamCount * cfg.PlayersPerTeam
	if size > 200 {
		return invalid("players_per_team", "lobby size must not exceed 200")
	}
	if cfg.AllowBotFill && cfg.MinRealPlayers > size {
		return invalid("min_real_players", "must not exceed lobby size")
	}
	if cfg.AllowBotFill && cfg.MaxWaitSec != 0 && cfg.MaxWaitSec <= cfg.BotFillAfterSec {
		return invalid("max_wait_sec", "must be 0 or greater than bot_fill_after_sec")
	}
	return nil
}

func (cfg Config) QueuePolicy() matchmaking.QueuePolicy {
	return matchmaking.QueuePolicy{MaxWaitSec: cfg.MaxWaitSec}
}
