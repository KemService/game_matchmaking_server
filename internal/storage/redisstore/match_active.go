package redisstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// matchActiveTTL chỉ để dọn khóa của những trận không bao giờ được báo kết thúc.
const matchActiveTTL = 30 * 24 * time.Hour

// ActiveMatch là trận đang diễn ra trên một Game Server.
type ActiveMatch struct {
	ServerID string
	// GameCode và Versions dùng để ghi user_data khi trận kết thúc; Versions theo user_id
	// và rỗng khi không xác thực người chơi.
	GameCode string
	Versions map[string]int64
}

type matchData struct {
	GameCode string           `json:"game_code"`
	Versions map[string]int64 `json:"versions"`
}

// endMatchScript trả 0 khi trận thuộc máy chủ khác, ngược lại xóa trận và trả dữ liệu của nó.
const endMatchScript = `
local owner = redis.call("GET", KEYS[1])
if owner and owner ~= ARGV[1] then return 0 end
if not owner then return "" end
local data = redis.call("GET", KEYS[2])
redis.call("DEL", KEYS[1], KEYS[2])
return data or ""
`

// KeyMatchActive giữ server_id của trận đang diễn ra.
func KeyMatchActive(matchID string) string { return "mm:match_active:" + matchID }

// keyMatchData giữ dữ liệu ghi user_data của trận đang diễn ra.
func keyMatchData(matchID string) string { return "mm:match_data:" + matchID }

// SetMatchActive ghi nhận trận matchID, thay bản ghi cũ nếu có.
func (s *Store) SetMatchActive(ctx context.Context, matchID string, match ActiveMatch) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	var data []byte
	if len(match.Versions) > 0 {
		var err error
		data, err = json.Marshal(matchData{GameCode: match.GameCode, Versions: match.Versions})
		if err != nil {
			return fmt.Errorf("encode match data: %w", err)
		}
	}
	_, err := s.client.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.Set(ctx, KeyMatchActive(matchID), match.ServerID, matchActiveTTL)
		if data == nil {
			p.Del(ctx, keyMatchData(matchID))
		} else {
			p.Set(ctx, keyMatchData(matchID), data, matchActiveTTL)
		}
		return nil
	})
	if err != nil {
		return redisErr("set active match", err)
	}
	return nil
}

// ClearMatchActive xóa trận chưa được máy chủ nào nhận.
func (s *Store) ClearMatchActive(ctx context.Context, matchID string) error {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	if err := s.client.Del(ctx, KeyMatchActive(matchID), keyMatchData(matchID)).Err(); err != nil {
		return redisErr("clear active match", err)
	}
	return nil
}

// EndMatch kết thúc trận do serverID giữ. Trả false khi trận thuộc máy chủ khác;
// trận không còn được ghi nhận coi như đã kết thúc. Dữ liệu trận chỉ trả về một lần,
// ở lần gọi kết thúc trận.
func (s *Store) EndMatch(ctx context.Context, matchID, serverID string) (ActiveMatch, bool, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	result, err := s.client.Eval(ctx, endMatchScript, []string{KeyMatchActive(matchID), keyMatchData(matchID)}, serverID).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return ActiveMatch{}, false, redisErr("end match", err)
	}
	raw, ok := result.(string)
	if !ok {
		return ActiveMatch{}, false, nil
	}
	match := ActiveMatch{ServerID: serverID}
	if raw != "" {
		var data matchData
		if err := json.Unmarshal([]byte(raw), &data); err != nil {
			return ActiveMatch{}, false, fmt.Errorf("decode match data: %w", err)
		}
		match.GameCode, match.Versions = data.GameCode, data.Versions
	}
	return match, true, nil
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
