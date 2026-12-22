package fifo

import (
	"encoding/json"
	"slices"

	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking/lobby"
)

const ID = "fifo"

type Algorithm struct{}

type matcher struct {
	lobby.Config
}

var schema = matchmaking.Schema{
	ID:     ID,
	Name:   "FIFO",
	Fields: slices.Concat(lobby.TeamFields, lobby.WaitFields),
}

func (Algorithm) Schema() matchmaking.Schema { return schema }

func (Algorithm) ParseConfig(raw json.RawMessage) (matchmaking.Matcher, error) {
	var cfg lobby.Config
	if err := lobby.ParseConfig(raw, schema.Fields, &cfg); err != nil {
		return nil, err
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return matcher{Config: cfg}, nil
}

func (Algorithm) PlayerAttributes(json.RawMessage) (json.RawMessage, error) {
	return json.RawMessage("{}"), nil
}
