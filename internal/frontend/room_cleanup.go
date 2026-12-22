package frontend

import (
	"context"
	"slices"
	"time"
)

// RunRoomCleanup recovers rooms after a frontend process loses its connections
// before their normal WebSocket cleanup runs.
func (s *Server) RunRoomCleanup(ctx context.Context) {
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
				err := s.sweepRooms(sweepCtx, game.GameID)
				cancel()
				if err != nil && ctx.Err() == nil {
					s.logger.Warn("room cleanup failed", "game_id", game.GameID)
				}
			}
		}
	}
}

func (s *Server) sweepRooms(ctx context.Context, game string) error {
	client := s.redis.Client()
	rooms, err := readRooms(ctx, client, game)
	if err != nil {
		return err
	}
	sessions := make([]string, 0)
	for _, room := range rooms {
		for _, member := range room.Members {
			if !member.Bot {
				sessions = append(sessions, roomSessionKey(member.Session))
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
		missing := slices.ContainsFunc(candidate.Members, func(m roomMember) bool { return stale[roomSessionKey(m.Session)] })
		if !expired && !missing {
			continue
		}
		err := s.changeRoom(ctx, game, "", func(rooms *[]customRoom) (roomChange, error) {
			room := findRoom(*rooms, candidate.ID, "")
			if room == nil {
				return roomChange{}, nil
			}
			change := roomChange{room: room}
			if room.State == roomStarting && room.Deadline <= now {
				room.State = roomClosed
				change.release = room.Members
				for _, member := range room.Members {
					if !member.Bot {
						change.events = append(change.events, roomEvent{member.Session, map[string]any{
							"type": "room_start_failed", "code": "ROOM_ALLOCATION_UNKNOWN", "room_id": room.ID,
						}})
					}
				}
				return change, nil
			}
			if room.State == roomReady && room.Deadline <= now {
				room.resetReady()
			}
			for i := len(room.Members) - 1; i >= 0; i-- {
				if !stale[roomSessionKey(room.Members[i].Session)] {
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
