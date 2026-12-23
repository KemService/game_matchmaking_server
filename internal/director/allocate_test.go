package director

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/matchfunction"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

func TestRoster(t *testing.T) {
	bot := lobbyPlayer{member: matchfunction.Member{UserID: "bot_1", IsBot: true}, team: 1}
	a := lobbyPlayer{member: matchfunction.Member{UserID: "A"}, team: 2}
	b := lobbyPlayer{member: matchfunction.Member{UserID: "B"}, team: 1}
	if _, err := acceptPlayers([]lobbyPlayer{bot}); err == nil {
		t.Fatal("no human")
	}
	for _, members := range [][]lobbyPlayer{{a, b}, {bot, a, b}, {bot, a}, {a}} {
		roster, err := acceptPlayers(members)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]bool{}
		for i, p := range roster {
			m := members[i]
			if p.IsRoomMaster != (m.member.UserID == "A") || p.Team != m.team || p.IsBot != m.member.IsBot {
				t.Fatal("incorrect roster")
			}
			if p.JoinToken == "" || seen[p.JoinToken] || p.JoinToken != m.token {
				t.Fatal("incorrect token assignment")
			}
			seen[p.JoinToken] = true
			if p.IsBot && (p.PlayerID != "" || p.BotID != m.member.UserID) || !p.IsBot && (p.PlayerID != m.member.UserID || p.BotID != "") {
				t.Fatal("incorrect member ID")
			}
		}
	}
}
func TestAcceptHTTP(t *testing.T) {
	key := t.Name()
	members := []lobbyPlayer{
		{member: matchfunction.Member{UserID: "b", IsBot: true}, team: 1},
		{member: matchfunction.Member{UserID: "a"}, team: 2, ticketID: "first"},
		{member: matchfunction.Member{UserID: "c"}, team: 1, ticketID: "second"},
	}
	roster, err := acceptPlayers(members)
	if err != nil {
		t.Fatal(err)
	}
	req := AllocateRequest{MatchID: "m", GameID: "g", Mode: "mode", Region: "r", Players: roster}
	a := Allocator{acceptTimeout: time.Second}
	for _, tc := range []struct {
		status  int
		body    string
		outcome acceptOutcome
	}{
		{409, `{"success":false,"code":"SERVER_FULL","message":"","data":null}`, acceptSkipped},
		{409, `{"success":false,"code":"DRAINING","message":"","data":null}`, acceptSkipped},
		{200, `{"success":true,"code":"OK","message":"","data":{"client_host":"game","client_port":1234,"token_ttl_seconds":60}}`, acceptAccepted},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			if err != nil || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+key {
				t.Error("incorrect accept request")
			}
			for _, field := range []string{"region", "player_count", "user_id", "bots"} {
				if bytes.Contains(body, []byte(`"`+field+`"`)) {
					t.Error("unexpected field", field)
				}
			}
			var wire struct {
				Players []map[string]any `json:"players"`
			}
			if json.Unmarshal(body, &wire) != nil || len(wire.Players) != len(members) {
				t.Error("bad roster")
				return
			}
			for i, entry := range wire.Players {
				if entry["join_token"] != members[i].token || entry["is_room_master"] != (i == 1) {
					t.Error("roster changed between attempts")
				}
			}
			bot, human := wire.Players[0], wire.Players[1]
			if bot["bot_id"] != "b" || bot["player_id"] != nil || bot["is_room_master"] != false || human["player_id"] != "a" || human["bot_id"] != nil || human["is_bot"] != false || human["is_room_master"] != true {
				t.Error("bad wire fields")
			}
			w.WriteHeader(tc.status)
			if _, err := io.WriteString(w, tc.body); err != nil {
				t.Error(err)
			}
		}))
		got := a.postAcceptWithSecret(t.Context(), redisstore.ServerConfig{AcceptURL: srv.URL}, req, key)
		srv.Close()
		if got.outcome != tc.outcome {
			t.Fatal("incorrect outcome", got.detail)
		}
		if got.outcome == acceptAccepted && (got.host != "game" || got.port != 1234 || got.ttl == nil || *got.ttl != 60) {
			t.Fatal("bad allocation")
		}
		if got.outcome == acceptAccepted {
			d := Director{}
			alloc := &Allocation{Host: got.host, Port: got.port, AcceptedAt: got.acceptedAt, TokenTTLSeconds: got.ttl}
			event := d.matchNotification(matchResult{Region: req.Region}, req.MatchID, alloc, members)
			for _, p := range members[1:] {
				payload, err := event.forPlayer(p)
				if err != nil {
					t.Fatal(err)
				}
				var msg matchFound
				if json.Unmarshal(payload, &msg) != nil || msg.JoinToken != p.token || msg.TicketID != p.ticketID || msg.ServerHost != got.host || msg.ServerPort != got.port || msg.ExpiresAt == nil || *msg.ExpiresAt != got.acceptedAt.Unix()+60 || msg.Region != req.Region {
					t.Fatal("invalid match_found")
				}
				for _, other := range members {
					if other.token != p.token && bytes.Contains(payload, []byte(other.token)) {
						t.Fatal("another member token exposed")
					}
				}
			}
			alloc.TokenTTLSeconds = nil
			if d.matchNotification(matchResult{}, req.MatchID, alloc, members).ExpiresAt != nil {
				t.Fatal("unexpected expiry")
			}
		}
	}
}
func TestAcceptValidation(t *testing.T) {
	for _, body := range []string{`{"accepted":true,"client_host":"g","client_port":1}`, `{"success":false,"code":"SERVER_FULL","message":"","data":null}`, `{"success":true,"code":"OK","message":"","data":{"client_host":"g","client_port":65536}}`} {
		res := classifyAccept(200, []byte(body))
		if res.outcome == acceptAccepted || res.outcome == acceptSkipped {
			t.Fatal("invalid reply accepted")
		}
	}
	res := classifyAccept(200, []byte(`{"success":true,"code":"OK","message":"","data":{"client_host":"g","client_port":1}}`))
	if res.outcome != acceptAccepted || res.ttl != nil {
		t.Fatal("optional TTL")
	}
}
