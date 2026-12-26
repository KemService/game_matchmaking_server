package redisstore

import (
	"context"
	"time"
)

// matchActiveTTL chỉ để dọn khóa của những trận không bao giờ được báo kết thúc.
const matchActiveTTL = 30 * 24 * time.Hour

const endMatchScript = `
local owner = redis.call("GET", KEYS[1])
if not owner then return 1 end
if owner ~= ARGV[1] then return 0 end
redis.call("DEL", KEYS[1])
return 1
`

// KeyMatchActive giữ server_id của trận đang diễn ra mà phòng còn chờ.
func KeyMatchActive(matchID string) string { return "mm:match_active:" + matchID }

// SetMatchActive ghi nhận serverID đang giữ trận matchID.
func (s *Store) SetMatchActive(ctx context.Context, matchID, serverID string) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if err := s.client.Set(ctx, KeyMatchActive(matchID), serverID, matchActiveTTL).Err(); err != nil {
		return redisErr("set active match", err)
	}
	return nil
}

// ClearMatchActive xóa trận chưa được máy chủ nào nhận.
func (s *Store) ClearMatchActive(ctx context.Context, matchID string) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if err := s.client.Del(ctx, KeyMatchActive(matchID)).Err(); err != nil {
		return redisErr("clear active match", err)
	}
	return nil
}

// EndMatch kết thúc trận do serverID giữ. Trả false khi trận thuộc máy chủ khác;
// trận không còn được ghi nhận coi như đã kết thúc.
func (s *Store) EndMatch(ctx context.Context, matchID, serverID string) (bool, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	n, err := s.client.Eval(ctx, endMatchScript, []string{KeyMatchActive(matchID)}, serverID).Int64()
	if err != nil {
		return false, redisErr("end match", err)
	}
	return n == 1, nil
}

// MatchActive cho biết trận còn đang diễn ra hay không.
func (s *Store) MatchActive(ctx context.Context, matchID string) (bool, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	n, err := s.client.Exists(ctx, KeyMatchActive(matchID)).Result()
	if err != nil {
		return false, redisErr("read active match", err)
	}
	return n == 1, nil
}
