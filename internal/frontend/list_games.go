package frontend

import (
	"cmp"
	"slices"
)

// gameItem là một game trả cho client; game_id nội bộ không được lộ ra.
type gameItem struct {
	GameCode string `json:"game_code"`
	Name     string `json:"name"`
}

// handleListGames trả các game đang bật, sắp theo game_code. Lệnh chỉ đọc nên được
// phép cả khi kết nối đang ở trong team, phòng hoặc hàng đợi.
func (c *conn) handleListGames() {
	c.touchActivity()
	ctx, cancel := opContext()
	defer cancel()
	if !c.allowList(ctx) {
		return
	}

	items := []gameItem{}
	for _, game := range c.server.cache.Games() {
		if game.Status == "enabled" {
			items = append(items, gameItem{game.GameCode, game.Name})
		}
	}
	slices.SortFunc(items, func(a, b gameItem) int { return cmp.Compare(a.GameCode, b.GameCode) })
	if err := c.respond(responseMessage{Success: true, Data: map[string]any{"items": items}}); err != nil {
		c.cancel()
	}
}
