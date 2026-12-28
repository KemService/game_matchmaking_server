package frontend

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
	"github.com/KemNetServices/game_matchmaking_server/internal/tickets"
	"github.com/alicebob/miniredis/v2"
	"github.com/coder/websocket"
	"github.com/googleforgames/open-match2/v2/pkg/pb"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

func TestQueueSequenceOnAdmissionAndReplacement(t *testing.T) {
	redis := miniredis.RunT(t)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	om := &recordingTicketClient{}
	const ttl = time.Minute
	options := Options{TicketStateTTL: ttl, RateLimitIPPerMin: 10, RateLimitUserPerMin: 10}
	for i, mode := range []string{"fifo", "fifo", "mmr"} {
		rdb := redisstore.New(redisstore.Options{Addr: redis.Addr()})
		t.Cleanup(func() {
			if err := rdb.Close(); err != nil {
				t.Error(err)
			}
		})
		if i == 0 {
			cfg := redisstore.GameConfig{GameID: "game", Status: "enabled", UpdatedAt: time.Now(),
				Modes: json.RawMessage(`[
					{"mode_id":"fifo","display_name":"FIFO","enabled":true,"ready_check_enabled":false,"ready_check_timeout_sec":15,"algorithm":"fifo","algorithm_config":{}},
					{"mode_id":"mmr","display_name":"MMR","enabled":true,"ready_check_enabled":false,"ready_check_timeout_sec":15,"algorithm":"mmr","algorithm_config":{}}
				]`)}
			if _, err := rdb.SetGameConfig(ctx, cfg); err != nil {
				t.Fatal(err)
			}
		}
		cache := configcache.New(rdb, nil, time.Second, nil)
		if err := cache.Reload(ctx); err != nil {
			t.Fatal(err)
		}
		store := tickets.NewStore(rdb, ttl)
		server := NewServer(rdb, store, cache, om, nil, options, nil)
		httpServer := httptest.NewServer(http.HandlerFunc(server.handleWS))
		t.Cleanup(httpServer.Close)
		ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(httpServer.URL, "http"), testDialOptions())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := ws.CloseNow(); err != nil {
				t.Log(err)
			}
		})
		authenticate(t, ctx, ws, "")
		if err := writeTestCommand(ctx, ws, map[string]any{"type": "find_solo_match", "game_code": "game", "mode": mode, "user_data": json.RawMessage("{}")}); err != nil {
			t.Fatal(err)
		}
		var queued struct {
			QueuedMessage
			Code string `json:"code"`
		}
		if err := readTestMessage(ctx, ws, &queued); err != nil || queued.Type != "queued" {
			t.Fatalf("queue response: %+v, %v", queued, err)
		}
		want := int64(1)
		if i == 1 {
			want = 2
		}
		state, err := store.Get(ctx, queued.TicketID)
		if err != nil || state.QueueSequence != want {
			t.Fatalf("ticket state: %+v, %v, want sequence %d", state, err, want)
		}
		if got := om.sequence(t); got != want {
			t.Fatalf("Open Match ticket sequence = %d, want %d", got, want)
		}
		if i == 0 {
			server.mu.Lock()
			var conn *conn
			for c := range server.conns {
				conn = c
			}
			server.mu.Unlock()
			if conn == nil {
				t.Fatal("queued connection missing")
			}
			conn.mu.Lock()
			active := conn.ticket
			conn.mu.Unlock()
			id, err := conn.rotateTicket(ctx, active, ttl)
			if err != nil || id == "" || id == state.OMTicketID {
				t.Fatalf("replacement ID = %q, err = %v", id, err)
			}
			if got := om.sequence(t); got != want {
				t.Fatalf("replacement sequence = %d, want %d", got, want)
			}
		}
	}
}

type recordingTicketClient struct {
	mu      sync.Mutex
	created []*pb.Ticket
}

func (c *recordingTicketClient) CreateTicket(_ context.Context, ticket *pb.Ticket) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.created = append(c.created, ticket)
	return fmt.Sprint(len(c.created)), nil
}

func (*recordingTicketClient) ActivateTickets(context.Context, []string) error   { return nil }
func (*recordingTicketClient) DeactivateTickets(context.Context, []string) error { return nil }

func (c *recordingTicketClient) sequence(t *testing.T) int64 {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	ticket := c.created[len(c.created)-1]
	var payload wrapperspb.StringValue
	if err := ticket.GetExtensions()[metaExtension].UnmarshalTo(&payload); err != nil {
		t.Fatal(err)
	}
	var meta struct {
		QueueSequence int64 `json:"queue_sequence"`
	}
	if err := json.Unmarshal([]byte(payload.GetValue()), &meta); err != nil {
		t.Fatal(err)
	}
	return meta.QueueSequence
}
