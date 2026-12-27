package frontend

import (
	"strings"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

// adoptToken thay access token của kết nối đã xác thực khi lệnh mang token mới,
// để các bước sau của lệnh và của phòng dùng token đó. Trả false khi lệnh đã bị
// từ chối; token cũ được giữ nguyên.
func (c *conn) adoptToken(msg ClientMessage) bool {
	s := c.server
	token := msg.Token
	if !s.opts.AuthEnabled || !c.authenticated.Load() || s.auth == nil ||
		strings.TrimSpace(token) == "" || token == c.accessToken {
		return true
	}
	// Game lạ để handler của lệnh tự báo lỗi.
	game, ok := s.cache.Game(msg.GameID)
	if !ok {
		return true
	}
	gameCode := game.GameCode
	if gameCode == "" {
		gameCode = game.GameID
	}
	ctx, cancel := opContext()
	defer cancel()
	// Mỗi token mới là một lần gọi user_service nên tính vào hạn mức của người chơi.
	_, allowed, err := s.redis.RateLimit(ctx, redisstore.KeyRateLimitWSUser(c.userID, time.Now().Unix()), s.opts.RateLimitUserPerMin)
	if err != nil {
		s.logger.Error("user rate limit failed", "error", err.Error())
		c.sendError(CodeInternalError, "internal server error")
		return false
	}
	if !allowed {
		c.sendError(CodeRateLimited, "too many requests for this user")
		return false
	}
	info, err := s.auth.VerifyPlayer(ctx, token, gameCode, false)
	if err != nil {
		c.sendAuthError(err)
		return false
	}
	if info.UserID != c.userID {
		c.sendError(CodeInvalidToken, "access token belongs to another player")
		return false
	}
	c.accessToken = token
	if team := c.teamMatch.Load(); team != nil {
		team.token.Store(&token)
	}
	return true
}
