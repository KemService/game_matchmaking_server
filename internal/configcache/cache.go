// Package configcache giữ cache cấu hình game và máy chủ trong RAM cho frontend, mmf và director.
package configcache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/KemNetServices/game_matchmaking_server/internal/games"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

// Source đọc cấu hình từ PostgreSQL ở chế độ chỉ đọc khi Redis thiếu key.
type Source interface {
	ReadOnlyGames(ctx context.Context) ([]postgres.Game, error)
	ReadOnlyGameServers(ctx context.Context) ([]postgres.GameServer, error)
}

// Game là cấu hình game trong cache.
type Game struct {
	SoloMatchDisabled  bool            `json:"solo_match_disabled"`
	CustomMatchEnabled bool            `json:"custom_match_enabled"`
	TeamMatchModes     json.RawMessage `json:"team_match_modes"`
	CustomMatchModes   json.RawMessage `json:"custom_match_modes"`
	GameID             string          `json:"game_id"`
	GameCode           string          `json:"game_code"`
	Name               string          `json:"name"`
	Status             string          `json:"status"`
	Modes              []games.Mode    `json:"modes"`
	UpdatedAt          time.Time       `json:"updated_at"`
}

// FindMode tìm mode theo mode_id.
func (g Game) FindMode(modeID string) (games.Mode, bool) {
	for _, m := range g.Modes {
		if m.ModeID == modeID {
			return m, true
		}
	}
	return games.Mode{}, false
}

// Cache là bản sao cấu hình trong RAM.
type Cache struct {
	redis    *redisstore.Store
	source   Source
	interval time.Duration
	logger   *slog.Logger

	mu      sync.RWMutex
	games   map[string]Game
	servers map[string]redisstore.ServerConfig
	version int64
	loaded  bool
}

// New tạo cache. source có thể là nil nếu không có PostgreSQL; khi đó cache chỉ đọc Redis.
// interval tương ứng CONFIG_RESYNC_INTERVAL_SEC.
func New(store *redisstore.Store, source Source, interval time.Duration, logger *slog.Logger) *Cache {
	if interval <= 0 {
		interval = 30 * time.Second
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Cache{
		redis:    store,
		source:   source,
		interval: interval,
		logger:   logger,
		games:    map[string]Game{},
		servers:  map[string]redisstore.ServerConfig{},
	}
}

// Start nạp cache lần đầu, subscribe mm:events:config.changed và resync định kỳ.
// Các goroutine dừng khi ctx bị hủy.
func (c *Cache) Start(ctx context.Context) error {
	sub, err := c.redis.SubscribeConfigChanged(ctx)
	if err != nil {
		c.logger.Warn("subscribe config changes failed; periodic resync will retry", "error", err.Error())
	}
	if err := c.Reload(ctx); err != nil {
		if sub != nil {
			if closeErr := sub.Close(); closeErr != nil {
				c.logger.Warn("close config subscription failed", "error", closeErr.Error())
			}
		}
		return fmt.Errorf("load config cache: %w", err)
	}
	go c.run(ctx, sub)
	return nil
}

func (c *Cache) run(ctx context.Context, sub *redis.PubSub) {
	ticker := time.NewTicker(c.interval)
	defer ticker.Stop()
	defer func() {
		if sub != nil {
			if err := sub.Close(); err != nil && !errors.Is(err, redis.ErrClosed) {
				c.logger.Warn("close config subscription failed", "error", err.Error())
			}
		}
	}()

	var messages <-chan *redis.Message
	if sub != nil {
		messages = sub.Channel()
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if sub == nil {
				newSub, err := c.redis.SubscribeConfigChanged(ctx)
				if err == nil {
					sub = newSub
					messages = sub.Channel()
				} else if ctx.Err() == nil {
					c.logger.Warn("subscribe config changes failed", "error", err.Error())
				}
			}
			if err := c.Reload(ctx); err != nil && ctx.Err() == nil {
				c.logger.Warn("resync config cache failed", "error", err.Error())
			}
		case msg, ok := <-messages:
			if !ok {
				messages = nil
				sub = nil
				continue
			}
			var event redisstore.ConfigChangedEvent
			if err := json.Unmarshal([]byte(msg.Payload), &event); err != nil {
				c.logger.Warn("invalid config change event", "error", err.Error())
			}
			if err := c.Reload(ctx); err != nil && ctx.Err() == nil {
				c.logger.Warn("reload config cache after event failed", "error", err.Error())
			}
		}
	}
}

// Reload đọc lại toàn bộ cấu hình từ Redis.
// Khi Redis thiếu key, cache đọc PostgreSQL ở chế độ chỉ đọc rồi ghi lại cache Redis.
func (c *Cache) Reload(ctx context.Context) error {
	version, err := c.redis.ConfigVersion(ctx)
	if err != nil {
		return err
	}

	redisGames, err := c.redis.ListGameConfigs(ctx)
	if err != nil {
		return err
	}
	redisServers, serversFound, err := c.redis.ListServers(ctx)
	if err != nil {
		return err
	}

	gamesMissing := len(redisGames) == 0
	if c.source != nil && (gamesMissing || !serversFound) {
		if gamesMissing {
			dbGames, err := c.source.ReadOnlyGames(ctx)
			if err != nil {
				return fmt.Errorf("read games from postgres: %w", err)
			}
			for _, g := range dbGames {
				cfg := redisstore.GameConfig{
					GameID: g.GameID, SoloMatchDisabled: g.SoloMatchDisabled, CustomMatchEnabled: g.CustomMatchEnabled, CustomMatchModes: g.CustomMatchModes, TeamMatchModes: g.TeamMatchModes,
					GameCode:  g.GameCode,
					Name:      g.Name,
					Status:    g.Status,
					Modes:     g.Modes,
					UpdatedAt: g.UpdatedAt,
				}
				if err := c.redis.RestoreGameConfig(ctx, cfg); err != nil {
					return err
				}
				redisGames = append(redisGames, cfg)
			}
		}
		if !serversFound {
			dbServers, err := c.source.ReadOnlyGameServers(ctx)
			if err != nil {
				return fmt.Errorf("read game servers from postgres: %w", err)
			}
			for _, s := range dbServers {
				redisServers = append(redisServers, redisstore.ServerConfig{
					ServerID:        s.ServerID,
					GameID:          s.GameID,
					Region:          s.Region,
					IsApproved:      s.IsApproved,
					AdmissionPaused: s.AdmissionPaused,
					HealthURL:       s.HealthURL,
					AcceptURL:       s.AcceptURL,
					Status:          s.Status,
				})
			}
			if err := c.redis.RestoreServers(ctx, redisServers); err != nil {
				return err
			}
		}
	}

	gameMap := make(map[string]Game, len(redisGames))
	for _, g := range redisGames {
		var modes []games.Mode
		if !g.SoloMatchDisabled {
			var err error
			modes, err = games.ParseModes(g.Modes)
			if err != nil {
				// Keep the game visible while invalid modes stay unavailable.
				c.logger.Warn("game modes unavailable", "game_id", g.GameID, "error", err.Error())
			}
		}
		gameCode := g.GameCode
		if gameCode == "" {
			gameCode = g.GameID
		}
		gameMap[g.GameID] = Game{
			GameID: g.GameID, SoloMatchDisabled: g.SoloMatchDisabled, CustomMatchEnabled: g.CustomMatchEnabled, CustomMatchModes: g.CustomMatchModes, TeamMatchModes: g.TeamMatchModes,
			GameCode:  gameCode,
			Name:      g.Name,
			Status:    g.Status,
			Modes:     modes,
			UpdatedAt: g.UpdatedAt,
		}
	}
	serverMap := make(map[string]redisstore.ServerConfig, len(redisServers))
	for _, s := range redisServers {
		serverMap[s.ServerID] = s
	}

	c.mu.Lock()
	c.games = gameMap
	c.servers = serverMap
	c.version = version
	c.loaded = true
	c.mu.Unlock()
	return nil
}

// Loaded cho biết cache đã được nạp ít nhất một lần.
func (c *Cache) Loaded() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.loaded
}

// Version trả về mm:cfg:version tại lần nạp gần nhất.
func (c *Cache) Version() int64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.version
}

// Game trả về cấu hình game theo game_id.
func (c *Cache) Game(gameID string) (Game, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	g, ok := c.games[gameID]
	if !ok {
		return Game{}, false
	}
	g.Modes = append([]games.Mode(nil), g.Modes...)
	return g, true
}

// Games trả về toàn bộ game, sắp theo game_id.
func (c *Cache) Games() []Game {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]Game, 0, len(c.games))
	for _, g := range c.games {
		g.Modes = append([]games.Mode(nil), g.Modes...)
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].GameID < out[j].GameID })
	return out
}

// EnabledGameIDs trả về game_id có status=enabled.
func (c *Cache) EnabledGameIDs() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]string, 0, len(c.games))
	for id, g := range c.games {
		if g.Status == "enabled" {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// Server trả về cấu hình máy chủ theo server_id.
func (c *Cache) Server(serverID string) (redisstore.ServerConfig, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	s, ok := c.servers[serverID]
	return s, ok
}

// Servers trả về toàn bộ máy chủ, sắp theo server_id.
func (c *Cache) Servers() []redisstore.ServerConfig {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]redisstore.ServerConfig, 0, len(c.servers))
	for _, s := range c.servers {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ServerID < out[j].ServerID })
	return out
}
