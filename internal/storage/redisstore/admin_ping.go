package redisstore

import (
	"context"
	"time"
)

const adminPingSlotScript = `
if redis.call('SET', KEYS[1], '1', 'NX', 'PX', ARGV[1]) then
	return 0
end
return math.max(1, redis.call('PTTL', KEYS[1]))
`

// TakeAdminPingSlot starts the cooldown or returns the remaining wait.
func (s *Store) TakeAdminPingSlot(ctx context.Context, adminID string, interval time.Duration) (time.Duration, error) {
	key := Prefix + "admin:ping:" + adminID
	ms, err := s.client.Eval(ctx, adminPingSlotScript, []string{key}, interval.Milliseconds()).Int64()
	return time.Duration(ms) * time.Millisecond, err
}
