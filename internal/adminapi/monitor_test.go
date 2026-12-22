package adminapi

import (
	"encoding/json"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"strconv"
	"testing"
)

func TestMonitorIDs(t *testing.T) {
	ids := make([]string, 21)
	for i := range ids {
		ids[i] = "gs-" + strconv.Itoa(i)
	}
	for _, tc := range []struct {
		ids   any
		valid bool
	}{
		{ids[:1], true}, {ids[:20], true}, {ids, false}, {ids[:0], false}, {nil, false}, {"a", false}, {[]string{"a", "a"}, false}, {[]string{"bad/id"}, false},
	} {
		body, err := json.Marshal(tc.ids)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := monitorIDs(body); ok != tc.valid {
			t.Errorf("unexpected validation for %s", body)
		}
	}
}

func TestMonitoringReader(t *testing.T) {
	u := &postgres.AdminUser{Status: postgres.AdminStatusActive, CanRead: true}
	if ok, _ := hasAccess(u, accessRead); !ok {
		t.Error("reader denied")
	}
	if ok, _ := hasAccess(u, accessWrite); ok {
		t.Error("reader granted admin ping")
	}
	u.CanRead = false
	if ok, _ := hasAccess(u, accessRead); ok {
		t.Error("read permission required")
	}
}
