// Package tickets quản lý trạng thái ticket lưu trên Redis.
package tickets

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

// Các trạng thái của ticket.
const (
	StateQueued     = "queued"
	StateAllocating = "allocating"
	StateMatched    = "matched"
	StateClosed     = "closed"
)

// Tên field trong hash mm:ticket:{ticket_id}.
const (
	fieldOMTicketID    = "om_ticket_id"
	fieldUserID        = "user_id"
	fieldGameID        = "game_id"
	fieldMode          = "mode"
	fieldRegion        = "region"
	fieldMMR           = "mmr"
	fieldQueuedAt      = "queued_at"
	fieldQueueSequence = "queue_sequence"
	fieldFrontendID    = "frontend_id"
	fieldState         = "state"
	fieldNoServerSince = "no_server_since"
)

// ErrNotFound được trả về khi ticket không còn trên Redis.
var ErrNotFound = redisstore.ErrNotFound

// State là trạng thái ticket trên Redis.
type State struct {
	TeamEntry     string
	TeamMode      string
	TeamSize      int
	TicketID      string
	OMTicketID    string
	UserID        string
	GameID        string
	Mode          string
	Region        string
	MMR           float64
	QueuedAt      int64
	QueueSequence int64
	FrontendID    string
	State         string
	NoServerSince *int64
}

// Store đọc và ghi trạng thái ticket cùng ánh xạ hai chiều giữa public ticket_id và id của Open Match.
type Store struct {
	redis *redisstore.Store
	ttl   time.Duration
}

// NewStore tạo store ticket. ttl tương ứng TICKET_STATE_TTL_SEC.
func NewStore(redis *redisstore.Store, ttl time.Duration) *Store {
	return &Store{redis: redis, ttl: ttl}
}

func validState(state string) bool {
	return state == StateQueued || state == StateAllocating || state == StateMatched || state == StateClosed
}

// Save lưu trạng thái ticket và ánh xạ mm:ticket:om:{om_ticket_id}.
func (s *Store) Save(ctx context.Context, st State) error {
	if st.TicketID == "" {
		return fmt.Errorf("ticket_id is required")
	}
	if st.State == "" {
		st.State = StateQueued
	}
	if !validState(st.State) {
		return fmt.Errorf("invalid ticket state %q", st.State)
	}
	fields := map[string]string{
		fieldOMTicketID:    st.OMTicketID,
		fieldUserID:        st.UserID,
		fieldGameID:        st.GameID,
		fieldMode:          st.Mode,
		fieldRegion:        st.Region,
		fieldMMR:           strconv.FormatFloat(st.MMR, 'f', -1, 64),
		fieldQueuedAt:      strconv.FormatInt(st.QueuedAt, 10),
		fieldQueueSequence: strconv.FormatInt(st.QueueSequence, 10),
		fieldFrontendID:    st.FrontendID,
		fieldState:         st.State,
		"team_entry":       st.TeamEntry, "team_mode": st.TeamMode, "team_size": strconv.Itoa(st.TeamSize),
	}
	if st.NoServerSince != nil {
		fields[fieldNoServerSince] = strconv.FormatInt(*st.NoServerSince, 10)
	}
	if err := s.redis.SaveTicketHash(ctx, st.TicketID, fields, s.ttl); err != nil {
		return err
	}
	if st.OMTicketID != "" {
		if err := s.redis.SetOMTicketMapping(ctx, st.OMTicketID, st.TicketID, s.ttl); err != nil {
			return err
		}
	}
	return nil
}

// Get đọc trạng thái theo public ticket_id.
func (s *Store) Get(ctx context.Context, ticketID string) (*State, error) {
	fields, err := s.redis.GetTicketHash(ctx, ticketID)
	if err != nil {
		return nil, err
	}
	return decode(ticketID, fields)
}

// GetByOMTicketID đọc trạng thái theo id ticket của Open Match.
func (s *Store) GetByOMTicketID(ctx context.Context, omTicketID string) (*State, error) {
	ticketID, err := s.redis.GetTicketIDByOM(ctx, omTicketID)
	if err != nil {
		return nil, err
	}
	st, err := s.Get(ctx, ticketID)
	if err == nil && st.OMTicketID != omTicketID {
		return nil, ErrNotFound
	}
	return st, err
}

// TicketIDByOM trả về public ticket_id tương ứng id ticket của Open Match.
func (s *Store) TicketIDByOM(ctx context.Context, omTicketID string) (string, error) {
	return s.redis.GetTicketIDByOM(ctx, omTicketID)
}

// OMTicketIDByTicket trả về id ticket của Open Match tương ứng public ticket_id.
func (s *Store) OMTicketIDByTicket(ctx context.Context, ticketID string) (string, error) {
	st, err := s.Get(ctx, ticketID)
	if err != nil {
		return "", err
	}
	return st.OMTicketID, nil
}

// SetState đổi trạng thái ticket sang queued, matched hoặc closed.
func (s *Store) SetState(ctx context.Context, ticketID, state string) error {
	if !validState(state) {
		return fmt.Errorf("invalid ticket state %q", state)
	}
	if _, err := s.redis.GetTicketHash(ctx, ticketID); err != nil {
		return err
	}
	return s.redis.SetTicketFields(ctx, ticketID, map[string]string{fieldState: state})
}

// MarkNoServer đặt no_server_since nếu ticket chưa có giá trị này.
func (s *Store) MarkNoServer(ctx context.Context, ticketID string, since int64) error {
	_, err := s.redis.SetTicketFieldNX(ctx, ticketID, fieldNoServerSince, strconv.FormatInt(since, 10))
	return err
}

// ClearNoServer xóa no_server_since sau khi cấp phòng thành công.
func (s *Store) ClearNoServer(ctx context.Context, ticketID string) error {
	return s.redis.DeleteTicketFields(ctx, ticketID, fieldNoServerSince)
}

// Delete xóa trạng thái ticket và ánh xạ từ id ticket của Open Match.
func (s *Store) Delete(ctx context.Context, ticketID string) error {
	st, err := s.Get(ctx, ticketID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if st != nil && st.OMTicketID != "" {
		if err := s.redis.DeleteOMTicketMapping(ctx, st.OMTicketID); err != nil {
			return err
		}
	}
	return s.redis.DeleteTicket(ctx, ticketID)
}

func decode(ticketID string, fields map[string]string) (*State, error) {
	st := &State{
		TicketID:   ticketID,
		OMTicketID: fields[fieldOMTicketID],
		UserID:     fields[fieldUserID],
		GameID:     fields[fieldGameID],
		Mode:       fields[fieldMode],
		Region:     fields[fieldRegion],
		FrontendID: fields[fieldFrontendID],
		State:      fields[fieldState],
	}
	if v := fields[fieldMMR]; v != "" {
		mmr, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil, fmt.Errorf("parse ticket mmr: %w", err)
		}
		st.MMR = mmr
	}
	if v := fields[fieldQueuedAt]; v != "" {
		queuedAt, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse ticket queued_at: %w", err)
		}
		st.QueuedAt = queuedAt
	}
	st.TeamEntry = fields["team_entry"]
	st.TeamMode = fields["team_mode"]
	if raw := fields["team_size"]; raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil {
			return nil, err
		}
		st.TeamSize = value
	}

	if v := fields[fieldQueueSequence]; v != "" {
		sequence, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse ticket queue_sequence: %w", err)
		}
		st.QueueSequence = sequence
	}
	if v, ok := fields[fieldNoServerSince]; ok && v != "" {
		since, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse ticket no_server_since: %w", err)
		}
		st.NoServerSince = &since
	}
	return st, nil
}
