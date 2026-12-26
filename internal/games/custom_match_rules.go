package games

import (
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking/lobby"
)

type CustomMatchRules struct {
	TeamCount      int              `json:"team_count"`
	PlayersPerTeam int              `json:"players_per_team"`
	AllowBots      bool             `json:"allow_bots"`
	ValidateStart  func([]int) bool `json:"-"`
}

type customMatchAlgorithm struct {
	schema   matchmaking.Schema
	validate func([]int) bool
}

var customMatchAlgorithms = []customMatchAlgorithm{{
	schema: matchmaking.Schema{ID: "each_team_occupied", Name: "Each team has a member", Fields: append(
		append([]matchmaking.Field{}, lobby.TeamFields[:2]...),
		matchmaking.Field{Key: "allow_bots", Label: "Allow bots", Group: "Teams", Type: "boolean", Default: false},
	)},
	validate: func(counts []int) bool {
		for _, count := range counts {
			if count == 0 {
				return false
			}
		}
		return true
	},
}}

func CustomMatchSchemas() []matchmaking.Schema {
	schemas := make([]matchmaking.Schema, 0, len(customMatchAlgorithms))
	for _, algorithm := range customMatchAlgorithms {
		schemas = append(schemas, algorithm.schema)
	}
	return schemas
}

func (m Mode) CustomMatchRules() (CustomMatchRules, error) {
	for _, algorithm := range customMatchAlgorithms {
		if algorithm.schema.ID != m.Algorithm {
			continue
		}
		var rules CustomMatchRules
		if err := lobby.ParseConfig(m.AlgorithmConfig, algorithm.schema.Fields, &rules); err != nil {
			return rules, err
		}
		if rules.TeamCount*rules.PlayersPerTeam > 200 {
			return rules, &matchmaking.ConfigError{Field: "players_per_team", Message: "room size must not exceed 200"}
		}
		rules.ValidateStart = algorithm.validate
		return rules, nil
	}
	return CustomMatchRules{}, &matchmaking.ConfigError{Field: "algorithm", Message: "unsupported room algorithm"}
}
