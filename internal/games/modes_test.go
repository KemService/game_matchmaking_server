package games

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

const validModes = `[
  {
    "mode_id": "duel",
    "display_name": "Duel 1v1",
    "enabled": true,
    "team_count": 2,
    "players_per_team": 1,
    "initial_mmr_range": 100,
    "expand_step": 50,
    "expand_interval_sec": 10,
    "max_mmr_range": 600,
    "max_wait_sec": 60,
    "allow_bot_fill": false,
    "ready_check_enabled": false,
    "ready_check_timeout_sec": 15
  },
  {
    "mode_id": "squad_5v5",
    "display_name": "Squad 5v5",
    "enabled": true,
    "team_count": 2,
    "players_per_team": 5,
    "initial_mmr_range": 150,
    "expand_step": 50,
    "expand_interval_sec": 15,
    "max_mmr_range": 800,
    "max_wait_sec": 120,
    "allow_bot_fill": true,
    "ready_check_enabled": true,
    "ready_check_timeout_sec": 15
  }
]`

func mutate(t *testing.T, index int, field string, value any) []byte {
	t.Helper()
	var modes []map[string]any
	if err := json.Unmarshal([]byte(validModes), &modes); err != nil {
		t.Fatal(err)
	}
	if value == nil {
		delete(modes[index], field)
	} else {
		modes[index][field] = value
	}
	out, err := json.Marshal(modes)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestParseModesValid(t *testing.T) {
	modes, err := ParseModes([]byte(validModes), 900)
	if err != nil {
		t.Fatalf("valid modes rejected: %v", err)
	}
	if len(modes) != 2 {
		t.Fatalf("got %d modes, want 2", len(modes))
	}
	if modes[0].ModeID != "duel" || modes[0].TeamCount != 2 || modes[1].ReadyCheckEnabled != true {
		t.Errorf("unexpected modes: %+v", modes)
	}
}

func TestParseModesInvalid(t *testing.T) {
	duplicate := strings.Replace(validModes, `"squad_5v5"`, `"duel"`, 1)

	cases := []struct {
		name  string
		data  []byte
		ttl   int
		field string
	}{
		{"duplicate mode_id", []byte(duplicate), 900, "modes[1].mode_id"},
		{"max_mmr_range below initial", mutate(t, 0, "max_mmr_range", 50), 900, "modes[0].max_mmr_range"},
		{"players exceed 200", mutate(t, 1, "players_per_team", 100), 900, "modes[1].players_per_team"},
		{"max_wait_sec equals ttl", mutate(t, 0, "max_wait_sec", 900), 900, "modes[0].max_wait_sec"},
		{"unknown field", mutate(t, 0, "extra", 1), 900, "modes[0].extra"},
		{"missing field", mutate(t, 1, "enabled", nil), 900, "modes[1].enabled"},
		{"fractional integer", mutate(t, 0, "team_count", 1.5), 900, "modes[0].team_count"},
		{"bad mode_id", mutate(t, 0, "mode_id", "Duel"), 900, "modes[0].mode_id"},
		{"empty array", []byte(`[]`), 900, "modes"},
		{"not array", []byte(`{}`), 900, "modes"},
		{"expand interval", mutate(t, 0, "expand_interval_sec", 0), 900, "modes[0].expand_interval_sec"},
		{"ready check timeout", mutate(t, 0, "ready_check_timeout_sec", 61), 900, "modes[0].ready_check_timeout_sec"},
	}

	// team_count=2, players_per_team=100 gives 200, which is allowed; use team_count to exceed.
	var modes []map[string]any
	if err := json.Unmarshal(mutate(t, 1, "players_per_team", 50), &modes); err != nil {
		t.Fatal(err)
	}
	modes[1]["team_count"] = 5
	exceed, err := json.Marshal(modes)
	if err != nil {
		t.Fatal(err)
	}
	cases[2].data = exceed
	cases[2].field = "modes[1].players_per_team"

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseModes(tc.data, tc.ttl)
			if err == nil {
				t.Fatal("expected validation error")
			}
			var verr *ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("error type %T, want *ValidationError", err)
			}
			if verr.Field != tc.field {
				t.Errorf("field = %q, want %q (%v)", verr.Field, tc.field, err)
			}
		})
	}
}

func TestParseModesMaxWaitBelowTTLAllowed(t *testing.T) {
	if _, err := ParseModes(mutate(t, 0, "max_wait_sec", 899), 900); err != nil {
		t.Fatalf("max_wait_sec below ttl rejected: %v", err)
	}
}
