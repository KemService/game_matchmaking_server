package mockgs

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/httpx"
)

const secretHeader = "X-Game-Server-Secret"

// Options là cấu hình của mock-game-server.
type Options struct {
	ServerID          string
	GameID            string
	Region            string
	ClientHost        string
	ClientPort        int
	ControlURL        string
	MaxRooms          int
	Secret            string
	ForceHealthStatus string

	RegisterURL     string
	RegistrationKey string
	RetryMax        int
	RetryInterval   time.Duration

	Logger *slog.Logger
	Now    func() time.Time
	Client *http.Client
}

// Server phục vụ Control API và Client API giả lập.
type Server struct {
	opts       Options
	store      *Store
	logger     *slog.Logger
	client     *http.Client
	registered atomic.Bool
}

// New tạo mock-game-server với trạng thái phòng trong RAM.
func New(opts Options) *Server {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.RetryInterval <= 0 {
		opts.RetryInterval = 2 * time.Second
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{
			Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	return &Server{
		opts:   opts,
		store:  newStore(opts.MaxRooms, opts.Now),
		logger: logger,
		client: client,
	}
}

func (s *Server) secretOK(r *http.Request) bool {
	got := r.Header.Get(secretHeader)
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.opts.Secret)) == 1
}

func (s *Server) requireSecret(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.secretOK(r) {
			if err := httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid or missing game server secret", nil); err != nil {
				s.logger.Error("write unauthorized response failed")
			}
			return
		}
		next(w, r)
	}
}

// ControlHandler trả về handler của cổng control.
func (s *Server) ControlHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /internal/health", s.requireSecret(s.handleHealth))
	mux.HandleFunc("POST /internal/rooms/allocate", s.requireSecret(s.handleAllocate))
	return httpx.Middleware(mux)
}

// ClientHandler trả về handler của cổng client giả lập.
func (s *Server) ClientHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /join", s.handleJoin)
	mux.HandleFunc("GET /rooms", s.handleRooms)
	mux.HandleFunc("POST /debug/rooms/{match_id}/close", s.handleCloseRoom)
	return httpx.Middleware(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	status := "ready"
	if s.opts.ForceHealthStatus != "" {
		status = s.opts.ForceHealthStatus
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"server_id":     s.opts.ServerID,
		"game_id":       s.opts.GameID,
		"status":        status,
		"current_rooms": s.store.CurrentRooms(),
		"max_rooms":     s.opts.MaxRooms,
		"cpu_percent":   0.5,
	})
}

// Registered cho biết lần tự đăng ký đã thành công.
func (s *Server) Registered() bool {
	return s.registered.Load()
}

func (s *Server) registrationEnabled() bool {
	return s.opts.RegisterURL != "" && s.opts.RegistrationKey != ""
}

func (s *Server) endpoint(path string) string {
	return strings.TrimRight(s.opts.RegisterURL, "/") + path
}

type registerResponse struct {
	ServerID string `json:"server_id"`
	Status   string `json:"status"`
}

type errorResponse struct {
	Error struct {
		Code string `json:"code"`
	} `json:"error"`
}

func readBody(resp *http.Response) []byte {
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return nil
	}
	return body
}

// Register tự đăng ký một lần khi khởi động, có thử lại theo quy tắc.
// Trả về true khi đăng ký thành công.
func (s *Server) Register(ctx context.Context) bool {
	if !s.registrationEnabled() {
		s.logger.Info("self registration skipped")
		return false
	}
	payload, err := json.Marshal(map[string]any{
		"server_id":   s.opts.ServerID,
		"game_id":     s.opts.GameID,
		"region":      s.opts.Region,
		"client_host": s.opts.ClientHost,
		"client_port": s.opts.ClientPort,
		"control_url": s.opts.ControlURL,
		"max_rooms":   s.opts.MaxRooms,
	})
	if err != nil {
		s.logger.Error("encode registration request failed")
		return false
	}

	retries := s.opts.RetryMax
	for attempt := 0; ; attempt++ {
		retry, ok := s.registerOnce(ctx, payload, attempt+1)
		if ok {
			s.registered.Store(true)
			return true
		}
		if !retry {
			return false
		}
		if attempt >= retries {
			s.logger.Error("registration failed after retries", "server_id", s.opts.ServerID, "retries", retries)
			return false
		}
		timer := time.NewTimer(s.opts.RetryInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			s.logger.Warn("registration stopped during shutdown", "server_id", s.opts.ServerID)
			return false
		case <-timer.C:
		}
	}
}

// registerOnce trả về retry=true nếu lỗi cho phép thử lại.
func (s *Server) registerOnce(ctx context.Context, payload []byte, attempt int) (retry bool, ok bool) {
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, s.endpoint("/api/internal/servers/register"), bytes.NewReader(payload))
	if err != nil {
		s.logger.Error("create registration request failed", "error", err.Error())
		return false, false
	}
	req.Header.Set("Authorization", "Bearer "+s.opts.RegistrationKey)
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return false, false
		}
		s.logger.Warn("registration request failed", "attempt", attempt, "server_id", s.opts.ServerID)
		return true, false
	}
	defer resp.Body.Close()
	body := readBody(resp)

	switch {
	case resp.StatusCode == http.StatusOK || resp.StatusCode == http.StatusCreated:
		var out registerResponse
		if err := json.Unmarshal(body, &out); err != nil {
			s.logger.Warn("registration response is not valid JSON", "status_code", resp.StatusCode)
		}
		serverID := out.ServerID
		if serverID == "" {
			serverID = s.opts.ServerID
		}
		s.logger.Info("registered", "server_id", serverID, "status", out.Status)
		return false, true
	case resp.StatusCode == http.StatusUnprocessableEntity:
		var out errorResponse
		if err := json.Unmarshal(body, &out); err != nil && !errors.Is(err, io.EOF) {
			out.Error.Code = ""
		}
		if out.Error.Code == "SERVER_HEALTHCHECK_FAILED" {
			s.logger.Warn("registration healthcheck failed", "attempt", attempt, "server_id", s.opts.ServerID)
			return true, false
		}
		s.logger.Error("registration rejected", "status_code", resp.StatusCode, "code", out.Error.Code, "server_id", s.opts.ServerID)
		return false, false
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden, resp.StatusCode == http.StatusConflict:
		var out errorResponse
		if err := json.Unmarshal(body, &out); err != nil {
			out.Error.Code = ""
		}
		s.logger.Error("registration rejected", "status_code", resp.StatusCode, "code", out.Error.Code, "server_id", s.opts.ServerID)
		return false, false
	default:
		var out errorResponse
		if err := json.Unmarshal(body, &out); err != nil {
			out.Error.Code = ""
		}
		s.logger.Error("registration failed", "status_code", resp.StatusCode, "code", out.Error.Code, "server_id", s.opts.ServerID)
		return false, false
	}
}

// Deregister báo admin-api rằng máy chủ tắt, timeout 3 giây.
func (s *Server) Deregister(ctx context.Context) error {
	if !s.registrationEnabled() || !s.Registered() {
		return nil
	}
	payload, err := json.Marshal(map[string]string{"server_id": s.opts.ServerID})
	if err != nil {
		return fmt.Errorf("encode deregister request: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint("/api/internal/servers/deregister"), bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("create deregister request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.opts.RegistrationKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("deregister request failed")
	}
	defer resp.Body.Close()
	if _, err := io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyBytes)); err != nil {
		return fmt.Errorf("read deregister response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("deregister returned status %d", resp.StatusCode)
	}
	s.logger.Info("deregistered", "server_id", s.opts.ServerID)
	return nil
}
