package games

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParseModesAlgorithmConfig(t *testing.T) {
	data := `[
  {"mode_id":"ranked","display_name":"Ranked","enabled":true,"ready_check_enabled":true,"ready_check_timeout_sec":15,
   "algorithm":"mmr","algorithm_config":{"max_wait_sec":60}},
  {"mode_id":"duel","display_name":"Duel","enabled":true,"ready_check_enabled":false,"ready_check_timeout_sec":30,
   "algorithm":"mmr","algorithm_config":{"max_wait_sec":0}}
 ]`
	modes, err := ParseModes([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(modes)
	if err != nil {
		t.Fatal(err)
	}
	modes, err = ParseModes(encoded)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []int{60, 0} {
		matcher, err := modes[i].Matcher()
		if err != nil || matcher.QueuePolicy().MaxWaitSec != want {
			t.Fatalf("mode %d lost its queue policy: %v", i, err)
		}
	}
	if !modes[0].ReadyCheckEnabled || modes[1].ReadyCheckEnabled {
		t.Fatal("ready check fields changed")
	}
	if _, err := ParseModes([]byte(strings.Replace(data, `"mmr"`, `"unknown"`, 1))); err == nil {
		t.Fatal("unknown algorithm accepted")
	}
	legacy := strings.Replace(data, `"algorithm":"mmr","algorithm_config":{"max_wait_sec":60}`, `"max_wait_sec":60`, 1)
	if _, err := ParseModes([]byte(legacy)); err == nil {
		t.Fatal("legacy format accepted")
	}
}

func TestRoomModesAlwaysUseReadyCheck(t *testing.T) {
	for _, stored := range []string{``, `"ready_check_enabled":false,`} {
		modes, err := ParseCustomMatchModes([]byte(`[{"mode_id":"duel","display_name":"Duel","enabled":true,` + stored + `"algorithm":"each_team_occupied","algorithm_config":{"players_per_team":2}}]`))
		if err != nil {
			t.Fatal(err)
		}
		if !modes[0].ReadyCheckEnabled || modes[0].ReadyCheckTimeoutSec != 30 {
			t.Fatalf("room mode: %+v", modes[0])
		}
	}
}
