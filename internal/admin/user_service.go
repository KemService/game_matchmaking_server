package admin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
)

// maxHealthBytes giới hạn body đọc từ healthz của user_service.
const maxHealthBytes = 64 << 10

type userServiceEndpoint struct {
	Name   string `json:"name"`
	Env    string `json:"env"`
	Method string `json:"method"`
	URL    string `json:"url"`
}

type userServiceHealth struct {
	Healthy    bool   `json:"healthy"`
	StatusCode int    `json:"status_code"`
	ErrorCode  string `json:"error_code"`
	Error      string `json:"error"`
	LatencyMS  int64  `json:"latency_ms"`
	CheckedAt  string `json:"checked_at"`
}

// handleUserService trả cấu hình kết nối user_service. Không bao giờ trả secret.
func (a *API) handleUserService(w http.ResponseWriter, _ *http.Request) {
	urls := a.cfg.UserServiceURLs
	var endpoints []userServiceEndpoint
	for _, e := range urls.Endpoints() {
		endpoints = append(endpoints, userServiceEndpoint{e.Name, e.Env, e.Method, *e.URL})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"auth_enabled":      a.cfg.AuthMode == "enabled",
		"secret_configured": a.cfg.UserServiceSecret != "",
		"timeout_ms":        a.cfg.UserServiceTimeoutMS,
		"max_response_kb":   a.cfg.UserServiceMaxResponseKB,
		"endpoints":         endpoints,
	})
}

// handleUserServiceCheck gọi healthz của user_service. Lỗi của user_service nằm trong kết quả.
func (a *API) handleUserServiceCheck(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, checkUserService(r.Context(), a.cfg.UserServiceURLs.Healthz,
		time.Duration(a.cfg.UserServiceTimeoutMS)*time.Millisecond))
}

// checkUserService coi là khỏe khi healthz trả HTTP 200 với success=true. Không gửi secret.
func checkUserService(ctx context.Context, target string, timeout time.Duration) (result userServiceHealth) {
	start := time.Now()
	result.CheckedAt = start.UTC().Format(timeLayout)
	if err := auth.ValidateServiceURL("USER_SERVICE_HEALTHZ_URL", target); err != nil {
		result.Error = err.Error()
		return result
	}
	defer func() { result.LatencyMS = time.Since(start).Milliseconds() }()

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	defer resp.Body.Close()
	result.StatusCode = resp.StatusCode

	var body struct {
		Success      bool   `json:"success"`
		ErrorCode    string `json:"error_code"`
		ErrorMessage string `json:"error_message"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxHealthBytes)).Decode(&body); err != nil {
		result.Error = "response is not a valid health response"
		return result
	}
	result.ErrorCode, result.Error = body.ErrorCode, body.ErrorMessage
	result.Healthy = resp.StatusCode == http.StatusOK && body.Success
	if !result.Healthy && result.Error == "" {
		result.Error = "user service is not healthy"
	}
	return result
}
