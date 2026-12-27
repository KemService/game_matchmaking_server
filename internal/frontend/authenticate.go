package frontend

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/ids"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

// handleAuthenticate xác thực kết nối, đúng một lần. Khi không bật xác thực, server
// cấp user_id ẩn danh.
func (c *conn) handleAuthenticate(msg ClientMessage, fields map[string]json.RawMessage) {
	if c.authenticated.Load() {
		c.sendError(CodeAlreadyAuthenticated, "connection is already authenticated")
		return
	}
	if !fieldsAreStrings(fields, "access_token") {
		c.sendError(CodeInvalidRequest, "access_token must be a string")
		return
	}
	s := c.server
	var player auth.Identity
	if s.opts.AuthEnabled {
		if strings.TrimSpace(msg.AccessToken) == "" {
			c.sendError(CodeInvalidRequest, "authenticate requires access_token")
			return
		}
		if s.auth == nil {
			s.logger.Error("user_service client is not configured")
			c.sendError(CodeInternalError, "internal server error")
			return
		}
		ctx, cancel := opContext()
		defer cancel()
		_, allowed, err := s.redis.RateLimit(ctx, redisstore.KeyRateLimitWSIP(c.ip, time.Now().Unix()), s.opts.RateLimitIPPerMin)
		if err != nil {
			s.logger.Error("ip rate limit failed", "error", err.Error())
			c.sendError(CodeInternalError, "internal server error")
			return
		}
		if !allowed {
			c.sendError(CodeRateLimited, "too many authenticate requests from this address")
			return
		}
		if player, err = s.auth.Authenticate(ctx, msg.AccessToken); err != nil {
			c.sendAuthError(err)
			return
		}
	} else {
		userID, err := ids.NewAnonymousUserID()
		if err != nil {
			s.logger.Error("generate anonymous user id failed", "error", err.Error())
			c.sendError(CodeInternalError, "internal server error")
			return
		}
		player.UserID = userID
	}
	c.userID, c.sessionID = player.UserID, player.SessionID
	c.touchActivity()
	c.authenticated.Store(true)
	if err := c.respond(responseMessage{Success: true, Data: map[string]string{"user_id": c.userID}}); err != nil {
		s.logger.Debug("write authenticate response failed", "error", err.Error())
	}
}

// rejectionCode đổi lỗi từ chối người chơi của user_service thành mã gửi cho client,
// rỗng khi lỗi không phải do người chơi hay game.
func rejectionCode(err error) (code, message string) {
	switch {
	case errors.Is(err, auth.ErrInvalidToken):
		return CodeInvalidToken, "invalid access token"
	case errors.Is(err, auth.ErrUserBanned):
		return CodeUserBanned, "user is banned"
	case errors.Is(err, auth.ErrAccountRemoved):
		return CodeAccountArchived, "account is not available"
	case errors.Is(err, auth.ErrGameDisabled):
		return CodeGameDisabled, "game is disabled"
	}
	return "", ""
}

// disconnects cho biết mã lỗi từ chối có đóng kết nối không. Game bị tắt thì giữ,
// vì kết nối còn dùng được cho game khác.
func disconnects(code string) bool {
	return code == CodeInvalidToken || code == CodeUserBanned || code == CodeAccountArchived
}

// reject đóng kết nối. Gọi được từ mọi goroutine.
func (c *conn) reject(reason string) {
	if err := c.ws.Close(websocket.StatusPolicyViolation, reason); err != nil {
		c.server.logger.Debug("close rejected connection failed", "reason", reason)
	}
	c.cancel()
}

// sendAuthError trả lỗi cho lệnh đang xử lý; chỉ gọi từ readLoop.
func (c *conn) sendAuthError(err error) {
	code, message := rejectionCode(err)
	if code == "" {
		c.server.logger.Warn("verify player failed", "error", err.Error())
		c.sendError(CodeInternalError, "internal server error")
		return
	}
	c.sendError(code, auth.PlayerMessage(err, message))
	if disconnects(code) {
		c.reject(code)
	}
}
