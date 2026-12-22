package registry

import (
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking/algorithms/fifo"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking/algorithms/mmr"
)

var algorithms = []matchmaking.Algorithm{mmr.Algorithm{}, fifo.Algorithm{}}

func Lookup(id string) (matchmaking.Algorithm, bool) {
	for _, algorithm := range algorithms {
		if algorithm.Schema().ID == id {
			return algorithm, true
		}
	}
	return nil, false
}

func Schemas() []matchmaking.Schema {
	schemas := make([]matchmaking.Schema, 0, len(algorithms))
	for _, algorithm := range algorithms {
		schemas = append(schemas, algorithm.Schema())
	}
	return schemas
}
