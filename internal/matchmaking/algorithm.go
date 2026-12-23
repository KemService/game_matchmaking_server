package matchmaking

import (
	"encoding/json"
	"fmt"
)

// Ticket là dữ liệu ticket đã được tách khỏi protobuf để thuật toán không phụ thuộc mạng.
type Ticket struct {
	TeamEntry     string
	TeamMode      string
	TeamSize      int
	ID            string
	UserID        string
	GameID        string
	Mode          string
	Region        string
	Attributes    json.RawMessage
	QueuedAt      int64
	QueueSequence int64
}

// Member là một thành viên trong đội của kết quả ghép.
type Member struct {
	TicketID string `json:"ticket_id"`
	UserID   string `json:"user_id"`
	IsBot    bool   `json:"is_bot"`
}

// Team là một đội trong kết quả ghép.
type Team struct {
	Team    int      `json:"team"`
	Members []Member `json:"members"`
}

// Match là một lobby đã ghép.
type Match struct {
	GameID string `json:"game_id"`
	Mode   string `json:"mode"`
	Region string `json:"region"`
	Teams  []Team `json:"teams"`

	// Tickets giữ ticket gốc của người thật theo từng đội, cùng thứ tự với Teams.
	Tickets [][]*Ticket `json:"-"`
}

// Params xác định hàng đợi và thời điểm dùng để tính thời gian chờ.
type Params struct {
	GameID string
	Mode   string
	Region string
	Now    int64
}

type Algorithm interface {
	Schema() Schema
	ParseConfig(json.RawMessage) (Matcher, error)
	PlayerAttributes(json.RawMessage) (json.RawMessage, error)
}

type Matcher interface {
	QueuePolicy() QueuePolicy
	Match([]Ticket, Params) []Match
}

type QueuePolicy struct {
	MaxWaitSec int
}

func (p QueuePolicy) Expired(now, queuedAt int64) bool {
	return p.MaxWaitSec > 0 && now-queuedAt >= int64(p.MaxWaitSec)
}

type Schema struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Fields []Field `json:"fields"`
}

type Field struct {
	Key               string   `json:"key"`
	Label             string   `json:"label"`
	Group             string   `json:"group"`
	Type              string   `json:"type"`
	Default           any      `json:"default"`
	Min               *float64 `json:"min,omitempty"`
	Max               *float64 `json:"max,omitempty"`
	Options           []string `json:"options,omitempty"`
	ZeroOrGreaterThan string   `json:"zero_or_greater_than,omitempty"`
	EnabledBy         string   `json:"enabled_by,omitempty"`
}

type ConfigError struct {
	Field   string
	Message string
}

func (e *ConfigError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

func Older(a, b *Ticket) bool {
	if a.QueuedAt != b.QueuedAt {
		return a.QueuedAt < b.QueuedAt
	}
	if a.QueueSequence != b.QueueSequence {
		return a.QueueSequence < b.QueueSequence
	}
	return a.ID < b.ID
}
