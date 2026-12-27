package frontend

import (
	"testing"
	"time"

	"github.com/coder/websocket"
)

// newReadyTeam tạo đội hai người trên một server.
func newReadyTeam(t *testing.T) (h *roomHarness, host, guest *websocket.Conn, code string) {
	t.Helper()
	h = newRoomHarness(t, Options{TeamMatchSearchTimeout: time.Minute})
	host, guest = h.dial(), h.dial()
	h.send(host, map[string]any{"type": "create_team_match", "mode": "party"})
	code = h.until(host, "team_match_invite", nil)["invite_code"].(string)
	h.send(guest, map[string]any{"type": "join_team_match", "invite_code": code})
	h.until(guest, "team_match_updated", members(2))
	h.until(host, "team_match_updated", members(2))
	return h, host, guest, code
}

func inState(state string) func(map[string]any) bool {
	return func(m map[string]any) bool { return m["state"] == state }
}

// openReady cho trưởng đội mở lượt ready và trả ready_id cả hai nhận được.
func openReady(h *roomHarness, host, guest *websocket.Conn) any {
	h.t.Helper()
	h.send(host, map[string]any{"type": "find_team_match"})
	id := h.until(host, "team_match_updated", inState("ready"))["ready_id"]
	h.until(guest, "team_match_updated", inState("ready"))
	return id
}

func TestTeamMatchReadyCancelled(t *testing.T) {
	h, host, guest, _ := newReadyTeam(t)

	id := openReady(h, host, guest)
	h.rejected(host, map[string]any{"type": "find_team_match"}, "TEAM_MATCH_BUSY")
	h.send(guest, map[string]any{"type": "team_match_ready", "ready_id": id, "ready": false})
	h.until(host, "team_match_updated", inState("waiting"))
	h.rejected(host, map[string]any{"type": "team_match_ready", "ready_id": id, "ready": true}, "TEAM_MATCH_READY_EXPIRED")
	h.until(guest, "team_match_updated", inState("waiting"))

	openReady(h, host, guest)
	h.send(guest, map[string]any{"type": "cancel_team_match"})
	h.until(host, "team_match_updated", inState("waiting"))
	h.until(guest, "team_match_updated", inState("waiting"))

	openReady(h, host, guest)
	h.send(guest, map[string]any{"type": "leave_team_match"})
	h.until(host, "team_match_updated", func(m map[string]any) bool { return m["state"] == "waiting" && members(1)(m) })
}

func TestTeamMatchReadyExpires(t *testing.T) {
	h, host, guest, code := newReadyTeam(t)
	openReady(h, host, guest)
	// Thời hạn ngắn nhất cấu hình được là 5 giây nên test kéo hạn về hiện tại.
	team := &teamMatch{game: "game", roomID: code}
	if err := team.update(h.ctx, h.server, func(room *teamMatchRoom) (bool, error) {
		room.Deadline = time.Now().UnixMilli()
		return true, nil
	}); err != nil {
		t.Fatal(err)
	}
	h.until(host, "team_match_updated", inState("waiting"))
	h.until(guest, "team_match_updated", inState("waiting"))
}

func TestTeamMatchKick(t *testing.T) {
	h, host, guest, _ := newReadyTeam(t)
	h.send(host, map[string]any{"type": "find_team_match"})
	update := h.until(host, "team_match_updated", inState("ready"))
	list := update["members"].([]any)
	leaderID := list[0].(map[string]any)["member_id"]
	guestID := list[1].(map[string]any)["member_id"]

	h.rejected(guest, map[string]any{"type": "kick_team_match_member", "member_id": leaderID}, "TEAM_MATCH_LEADER_REQUIRED")
	h.rejected(host, map[string]any{"type": "kick_team_match_member", "member_id": leaderID}, "INVALID_TEAM_MATCH_MEMBER")
	h.send(host, map[string]any{"type": "kick_team_match_member", "member_id": guestID})
	if reason := h.until(guest, "team_match_left", nil)["reason"]; reason != "kicked" {
		t.Fatal(reason)
	}
	h.until(host, "team_match_updated", func(m map[string]any) bool { return m["state"] == "waiting" && members(1)(m) })
}
