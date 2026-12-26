package frontend

import (
	"context"
	"slices"
	"time"
)

// RunCustomMatchCleanup recovers rooms after a frontend process loses its connections
// before their normal WebSocket cleanup runs.
func (s *Server) RunCustomMatchCleanup(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for _, game := range s.cache.Games() {
				if ctx.Err() != nil {
					return
				}
				sweepCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
				err := s.sweepCustomMatches(sweepCtx, game.GameID)
				cancel()
				if err != nil && ctx.Err() == nil {
					s.logger.Warn("room cleanup failed", "game_id", game.GameID)
				}
			}
		}
	}
}

func (s *Server) sweepCustomMatches(ctx context.Context, game string) error {
	client := s.redis.Client()
	rooms, err := readCustomMatches(ctx, client, game)
	if err != nil {
		return err
	}
	sessions := make([]string, 0)
	for _, room := range rooms {
		for _, member := range room.Members {
			if !member.Bot {
				sessions = append(sessions, customMatchSessionKey(member.Session))
			}
		}
	}
	stale := make(map[string]bool)
	if len(sessions) > 0 {
		values, err := client.MGet(ctx, sessions...).Result()
		if err != nil {
			return err
		}
		for i, value := range values {
			if value == nil {
				stale[sessions[i]] = true
			}
		}
	}
	now := time.Now().UnixMilli()
	for _, candidate := range rooms {
		expired := candidate.Deadline > 0 && candidate.Deadline <= now
		missing := slices.ContainsFunc(candidate.Members, func(m customMatchMember) bool { return stale[customMatchSessionKey(m.Session)] })
		if !expired && !missing {
			continue
		}
		err := s.changeCustomMatch(ctx, game, "", func(rooms *[]customMatch) (customMatchChange, error) {
			room := findCustomMatch(*rooms, candidate.ID, "")
			if room == nil {
				return customMatchChange{}, nil
			}
			change := customMatchChange{room: room}
			if room.State == customMatchStarting && room.Deadline <= now {
				room.State = customMatchClosed
				change.release = room.Members
				for _, member := range room.Members {
					if !member.Bot {
						change.events = append(change.events, customMatchEvent{member.Session, map[string]any{
							"type": "custom_match_start_failed", "error_code": "CUSTOM_MATCH_ALLOCATION_UNKNOWN", "error_message": customMatchStartFailedMessage, "custom_match_id": room.ID,
						}})
					}
				}
				return change, nil
			}
			if room.State == customMatchReady && room.Deadline <= now {
				room.resetReady()
			}
			for i := len(room.Members) - 1; i >= 0; i-- {
				if !stale[customMatchSessionKey(room.Members[i].Session)] {
					continue
				}
				removed := room.remove(i, "disconnected")
				change.events = append(change.events, removed.events...)
				change.release = append(change.release, removed.release...)
			}
			return change, nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
