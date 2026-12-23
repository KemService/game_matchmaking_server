package redisstore

import (
	"context"
	"time"
)

// RotateQueuedTicket replaces an Open Match ID while preserving the public ticket and its owner.
func (s *Store) RotateQueuedTicket(ctx context.Context, id, game, user, oldOM, newOM string, ttl time.Duration) (bool, error) {
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	const script = `
 if redis.call('HGET', KEYS[1], 'state') ~= 'queued' or
    redis.call('HGET', KEYS[1], 'om_ticket_id') ~= ARGV[2] or
    redis.call('GET', KEYS[2]) ~= ARGV[1] then return 0 end
 redis.call('HSET', KEYS[1], 'om_ticket_id', ARGV[3])
 redis.call('PEXPIRE', KEYS[1], ARGV[4])
 redis.call('PEXPIRE', KEYS[2], ARGV[4])
 redis.call('SET', KEYS[4], ARGV[1], 'PX', ARGV[4])
 redis.call('DEL', KEYS[3])
 return 1
 `
	n, err := s.client.Eval(ctx, script, []string{KeyTicket(id), KeyUserTicket(game, user), KeyTicketOM(oldOM), KeyTicketOM(newOM)}, id, oldOM, newOM, ttl.Milliseconds()).Int64()
	return n == 1, err
}

type TicketRef struct {
	ID   string
	OMID string
}

// TransitionTickets changes the entire group only when every ticket still has the expected status and OM ID.
func (s *Store) TransitionTickets(ctx context.Context, refs []TicketRef, from, to string) (bool, error) {
	if len(refs) == 0 {
		return false, nil
	}
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	keys := make([]string, 0, len(refs))
	args := make([]any, 0, len(refs)+2)
	args = append(args, from, to)
	for _, ref := range refs {
		keys = append(keys, KeyTicket(ref.ID))
		args = append(args, ref.OMID)
	}
	const script = `
 for i,key in ipairs(KEYS) do
   if redis.call('HGET', key, 'state') ~= ARGV[1] or
      redis.call('HGET', key, 'om_ticket_id') ~= ARGV[i+2] then return 0 end
 end
 for _,key in ipairs(KEYS) do redis.call('HSET', key, 'state', ARGV[2]) end
 return 1
 `
	n, err := s.client.Eval(ctx, script, keys, args...).Int64()
	return n == 1, err
}

// CloseQueuedTeamMatch atomically closes every surviving ticket of the search.
// A ticket may have rotated its Open Match ID since the search started.
func (s *Store) CloseQueuedTeamMatch(ctx context.Context, ids []string, entry string) (bool, error) {
	if len(ids) == 0 {
		return true, nil
	}
	ctx, cancel := withTimeout(ctx, defaultTimeout)
	defer cancel()
	keys := make([]string, 0, len(ids))
	for _, id := range ids {
		keys = append(keys, KeyTicket(id))
	}
	const script = `
 for _,key in ipairs(KEYS) do
   local status=redis.call('HGET',key,'state')
   if status and ((status~='queued' and status~='closed') or redis.call('HGET',key,'team_entry')~=ARGV[1]) then return 0 end
 end
 for _,key in ipairs(KEYS) do
   if redis.call('EXISTS',key)==1 then redis.call('HSET',key,'state','closed') end
 end
 return 1
 `
	n, err := s.client.Eval(ctx, script, keys, entry).Int64()
	return n == 1, err
}
