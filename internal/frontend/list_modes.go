package frontend

import (
	"bytes"
	"context"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/games"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

// modeItem là một mode trả cho client: mode_id để gửi lại server, display_name để hiển thị.
type modeItem struct {
	ModeID      string `json:"mode_id"`
	DisplayName string `json:"display_name"`
}

// handleListModes trả các mode đang bật của một game. Lệnh chỉ đọc nên được phép
// cả khi kết nối đang ở trong team, phòng hoặc hàng đợi.
func (c *conn) handleListModes(msg ClientMessage) {
	c.touchActivity()
	ctx, cancel := opContext()
	defer cancel()
	s := c.server
	if !c.allowList(ctx) {
		return
	}
	game, found := s.cache.Game(msg.GameID)
	if !found {
		c.sendError(CodeGameNotFound, "game not found")
		return
	}
	if game.Status != "enabled" {
		c.sendError(CodeGameDisabled, "game is disabled")
		return
	}

	var items []modeItem
	var err error
	switch msg.Type {
	case "list_solo_match_modes":
		items = soloModeItems(game)
	case "list_team_match_modes":
		items, err = teamModeItems(game)
	case "list_custom_match_modes":
		items, err = customModeItems(game)
	}
	if err != nil {
		// Cấu hình mode lỗi: giống Solo Match, coi như game không có mode nào.
		s.logger.Warn("game modes unavailable", "game_id", game.GameID, "command", msg.Type, "error", err.Error())
	}
	if items == nil {
		items = []modeItem{}
	}
	if err := c.respond(responseMessage{Success: true, Data: map[string]any{"game_code": game.GameCode, "items": items}}); err != nil {
		c.cancel()
	}
}

// allowList áp rate limit theo IP và user cho các lệnh list; false là đã trả lỗi.
func (c *conn) allowList(ctx context.Context) bool {
	s := c.server
	now := time.Now().Unix()
	for _, limit := range []struct {
		key string
		max int
	}{
		{redisstore.KeyRateLimitWSIP(c.ip, now), s.opts.RateLimitIPPerMin},
		{redisstore.KeyRateLimitWSUser(c.userID, now), s.opts.RateLimitUserPerMin},
	} {
		_, allowed, err := s.redis.RateLimit(ctx, limit.key, limit.max)
		if err != nil {
			s.logger.Error("list command rate limit failed", "error", err.Error())
			c.sendError(CodeInternalError, "internal server error")
			return false
		}
		if !allowed {
			c.sendError(CodeRateLimited, "too many requests")
			return false
		}
	}
	return true
}

func soloModeItems(game configcache.Game) []modeItem {
	var items []modeItem
	for _, m := range game.Modes {
		if m.Enabled {
			items = append(items, modeItem{m.ModeID, m.DisplayName})
		}
	}
	return items
}

// teamModeItems bỏ cả mode trỏ tới Solo Match mode đã tắt, vì create_team_match từ chối chúng.
func teamModeItems(game configcache.Game) ([]modeItem, error) {
	modes, err := games.ParseTeamMatchModes(game.TeamMatchModes, game.Modes)
	if err != nil {
		return nil, err
	}
	var items []modeItem
	for _, m := range modes {
		if solo, ok := game.FindMode(m.SoloModeID); m.Enabled && ok && solo.Enabled {
			items = append(items, modeItem{m.ModeID, m.DisplayName})
		}
	}
	return items, nil
}

func customModeItems(game configcache.Game) ([]modeItem, error) {
	raw := bytes.TrimSpace(game.CustomMatchModes)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	modes, err := games.ParseCustomMatchModes(raw)
	if err != nil {
		return nil, err
	}
	var items []modeItem
	for _, m := range modes {
		if m.Enabled {
			items = append(items, modeItem{m.ModeID, m.DisplayName})
		}
	}
	return items, nil
}
