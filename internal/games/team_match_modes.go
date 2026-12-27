package games

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking/lobby"
	"github.com/KemNetServices/game_matchmaking_server/internal/matchmaking/teammatch"
)

type TeamMatchMode struct {
	ModeID          string          `json:"mode_id"`
	DisplayName     string          `json:"display_name"`
	Enabled         bool            `json:"enabled"`
	SoloModeID      string          `json:"solo_mode_id"`
	Algorithm       string          `json:"algorithm"`
	AlgorithmConfig json.RawMessage `json:"algorithm_config"`
	// ReadyCheckTimeoutSec là hạn ready check, mặc định 30 giây.
	ReadyCheckTimeoutSec int `json:"ready_check_timeout_sec"`
}

func (m Mode) TeamMatchShape() (lobby.Config, error) {
	shape := lobby.Config{TeamCount: 2, PlayersPerTeam: 1, MaxWaitSec: 60}
	err := json.Unmarshal(m.AlgorithmConfig, &shape)
	return shape, err
}

func ParseTeamMatchModes(raw json.RawMessage, linked []Mode) ([]TeamMatchMode, error) {
	modes := []TeamMatchMode{}
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return modes, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&modes); err != nil || modes == nil || dec.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("must be an array of Team Match modes")
	}
	if len(modes) > 100 {
		return nil, fmt.Errorf("too many Team Match modes")
	}
	seen := make(map[string]bool)
	for i, m := range modes {
		if !modeIDPattern.MatchString(m.ModeID) || seen[m.ModeID] || m.DisplayName == "" || len(m.DisplayName) > 255 || m.Algorithm != teammatch.Schema.ID {
			return nil, fmt.Errorf("invalid Team Match mode at index %d", i)
		}
		seen[m.ModeID] = true
		if m.ReadyCheckTimeoutSec == 0 {
			modes[i].ReadyCheckTimeoutSec = 30
		} else if m.ReadyCheckTimeoutSec < 5 || m.ReadyCheckTimeoutSec > 60 {
			return nil, fmt.Errorf("Team Match mode %s: ready_check_timeout_sec must be between 5 and 60", m.ModeID)
		}
		found := false
		for _, solo := range linked {
			if solo.ModeID != m.SoloModeID {
				continue
			}
			found = true
			shape, err := solo.TeamMatchShape()
			if err != nil {
				return nil, err
			}
			if _, err = teammatch.Parse(m.AlgorithmConfig, shape.PlayersPerTeam); err != nil {
				return nil, fmt.Errorf("Team Match mode %s: %w", m.ModeID, err)
			}
			break
		}
		if !found {
			return nil, fmt.Errorf("Team Match mode %s must link to an existing Solo Match mode", m.ModeID)
		}
	}
	return modes, nil
}
