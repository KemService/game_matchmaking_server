package mmr

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"

	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking/lobby"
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

var schema = matchmaking.Schema{ID: ID, Name: "MMR", Fields: slices.Concat(
	lobby.TeamFields,
	[]matchmaking.Field{
		{Key: "initial_mmr_range", Label: "Khoảng MMR ban đầu", Group: "MMR", Type: "number", Default: 100, Min: bound(0)},
		{Key: "expand_step", Label: "Mức tăng khoảng MMR", Group: "MMR", Type: "number", Default: 50, Min: bound(0)},
		{Key: "expand_interval_sec", Label: "Chu kỳ mở rộng (giây)", Group: "MMR", Type: "integer", Default: 10, Min: bound(1), Max: bound(math.MaxInt32)},
		{Key: "max_mmr_range", Label: "Khoảng MMR tối đa", Group: "MMR", Type: "number", Default: 600, Min: bound(0)},
	},
	lobby.WaitFields,
)}

func (Algorithm) Schema() matchmaking.Schema { return schema }

func (Algorithm) ParseConfig(raw json.RawMessage) (matchmaking.Matcher, error) {
	var cfg Config
	if err := lobby.ParseConfig(raw, schema.Fields, &cfg); err != nil {
		return nil, err
	}
	if err := cfg.lobbyConfig().Validate(); err != nil {
		return nil, err
	}
	if cfg.MaxMMRRange < cfg.InitialMMRRange {
		return nil, &matchmaking.ConfigError{Field: "max_mmr_range", Message: "must be >= initial_mmr_range"}
	}
	return cfg, nil
}

func (c Config) lobbyConfig() lobby.Config {
	return lobby.Config{
		TeamCount:         c.TeamCount,
		PlayersPerTeam:    c.PlayersPerTeam,
		TeamBalanceMethod: c.TeamBalanceMethod,
		MaxWaitSec:        c.MaxWaitSec,
		AllowBotFill:      c.AllowBotFill,
		BotFillAfterSec:   c.BotFillAfterSec,
		MinRealPlayers:    c.MinRealPlayers,
		BotDistribution:   c.BotDistribution,
		AllowFullBotTeam:  c.AllowFullBotTeam,
	}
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
