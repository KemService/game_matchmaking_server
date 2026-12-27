package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/config"
	"github.com/KemNetServices/game_matchmaking_server/internal/httpx"
)

var (
	ErrUserBanned   = errors.New("auth: user banned")
	ErrInvalidToken = errors.New("auth: invalid token")
	// ErrAccountRemoved: người chơi không còn tồn tại hoặc đã yêu cầu xóa tài khoản.
	ErrAccountRemoved = errors.New("auth: account removed")
	// ErrGameDisabled: game bị tắt trên user_service.
	ErrGameDisabled = errors.New("auth: game disabled")
	// ErrAuthUnavailable tương ứng lỗi hoặc timeout khi gọi user_service.
	ErrAuthUnavailable = errors.New("auth: user service unavailable")
)

// Keep public rejection text separate from Error() and server logs.
type playerRejection struct {
	cause   error
	message string
}

func (e *playerRejection) Error() string { return e.cause.Error() }
func (e *playerRejection) Unwrap() error { return e.cause }

func rejection(cause error, message, token, secret string) error {
	if strings.TrimSpace(message) == "" || (token != "" && strings.Contains(message, token)) || (secret != "" && strings.Contains(message, secret)) {
		return cause
	}
	return &playerRejection{cause: cause, message: message}
}

// PlayerMessage returns only the public message of a validated player rejection.
func PlayerMessage(err error, fallback string) string {
	var r *playerRejection
	if errors.As(err, &r) {
		return r.message
	}
	return fallback
}

// defaultMaxResponseBytes giới hạn body phản hồi của user_service cho mỗi người chơi khi không cấu hình.
const defaultMaxResponseBytes = 2 << 20

// Identity là người chơi đã xác thực. Hai giá trị do user_service trả về khi xác thực
// và được dùng lại cho mọi lần kiểm tra trạng thái.
type Identity struct {
	UserID    string
	SessionID string
}

// PlayerInfo là dữ liệu của người chơi trong một game.
type PlayerInfo struct {
	UserID string
	// UserData là JSON object chứa dữ liệu tìm trận, ví dụ {"mmr": 1200}.
	UserData json.RawMessage
	// DataVersion là version của UserData trên user_service, dùng khi ghi lại cuối trận.
	// nil khi dữ liệu không đọc từ user_service.
	DataVersion *int64
}

// PlayerResult là kết quả của một người chơi khi kiểm tra nhiều người.
type PlayerResult struct {
	PlayerInfo
	Err error
}

// UserAuthClient xác thực và kiểm tra trạng thái người chơi trên user_service.
type UserAuthClient interface {
	// Authenticate đổi access token lấy Identity, không gắn với game nào.
	Authenticate(ctx context.Context, accessToken string) (Identity, error)
	// CheckStatus kiểm tra người chơi còn được chơi game và đọc user_data.
	CheckStatus(ctx context.Context, player Identity, gameCode string) (PlayerInfo, error)
	// CheckStatuses như CheckStatus cho nhiều người, kết quả cùng thứ tự players.
	CheckStatuses(ctx context.Context, players []Identity, gameCode string) []PlayerResult
}

// NormalizeUserData trả về user_data nếu là JSON object; ngược lại trả object rỗng.
func NormalizeUserData(raw []byte) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return json.RawMessage(`{}`)
	}
	return json.RawMessage(append([]byte(nil), trimmed...))
}

// MMRFromUserData đọc mmr từ user_data. Thiếu mmr hoặc mmr không phải số hữu hạn thì trả 0.
func MMRFromUserData(userData []byte) float64 {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(userData, &obj); err != nil {
		return 0
	}
	raw, ok := obj["mmr"]
	if !ok {
		return 0
	}
	var mmr float64
	if err := json.Unmarshal(raw, &mmr); err != nil {
		return 0
	}
	if math.IsNaN(mmr) || math.IsInf(mmr, 0) {
		return 0
	}
	return mmr
}

// HTTPUserAuthClient gọi API nội bộ của user_service.
type HTTPUserAuthClient struct {
	urls     config.UserServiceURLs
	client   *http.Client
	timeout  time.Duration
	secret   string
	maxBytes int
}

// ValidateServiceURL kiểm tra URL đầy đủ của một API; env là tên biến để báo lỗi.
func ValidateServiceURL(env, raw string) error {
	if raw == "" {
		return errors.New(env + " is required")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New(env + " must be an http or https URL")
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.User != nil {
		return errors.New(env + " must not contain userinfo, query or fragment")
	}
	return nil
}

// NewHTTPUserAuthClient tạo client HTTP tới các URL của user_service. timeout áp dụng cho từng request,
// maxBytes giới hạn body phản hồi tính trên mỗi người chơi.
func NewHTTPUserAuthClient(urls config.UserServiceURLs, timeout time.Duration, secret string, maxBytes int) (*HTTPUserAuthClient, error) {
	for _, e := range urls.Endpoints() {
		*e.URL = strings.TrimSpace(*e.URL)
		if err := ValidateServiceURL(e.Env, *e.URL); err != nil {
			return nil, err
		}
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxResponseBytes
	}
	return &HTTPUserAuthClient{
		urls:     urls,
		timeout:  timeout,
		secret:   secret,
		maxBytes: maxBytes,
		client: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// serviceError giữ error_code của user_service để ghi log; cause quyết định cách xử lý.
type serviceError struct {
	code  string
	cause error
}

func (e *serviceError) Error() string { return e.cause.Error() + ": " + e.code }
func (e *serviceError) Unwrap() error { return e.cause }

// maxErrorCodeLen chặn error_code lạ làm phình log.
const maxErrorCodeLen = 64

func newServiceError(code string) error {
	if code == "" || len(code) > maxErrorCodeLen {
		return ErrAuthUnavailable
	}
	return &serviceError{code: code, cause: ErrAuthUnavailable}
}

// statusError đổi mã riêng của API kiểm tra trạng thái thành lỗi từ chối người chơi.
func statusError(err error) error {
	var e *serviceError
	if errors.As(err, &e) {
		switch e.code {
		case codeAccountArchived, codeNotFound:
			return &serviceError{code: e.code, cause: ErrAccountRemoved}
		case codeGameDisabled:
			return &serviceError{code: e.code, cause: ErrGameDisabled}
		}
	}
	return err
}

// ErrorCode trả mã lỗi để ghi log.
func ErrorCode(err error) string {
	var e *serviceError
	switch {
	case errors.As(err, &e):
		return e.code
	case errors.Is(err, ErrInvalidToken):
		return httpx.CodeInvalidToken
	case errors.Is(err, ErrUserBanned):
		return httpx.CodeUserBanned
	default:
		return httpx.CodeServiceUnavailable
	}
}

// playerError dịch error_code của một người chơi. token rỗng khi lời gọi không kèm access token.
func (c *HTTPUserAuthClient) playerError(code, message, token string) error {
	switch code {
	case httpx.CodeInvalidToken:
		return rejection(ErrInvalidToken, message, token, c.secret)
	case httpx.CodeUserBanned:
		return rejection(ErrUserBanned, message, token, c.secret)
	default:
		return newServiceError(code)
	}
}

// call gửi một request và trả data khi thành công.
func (c *HTTPUserAuthClient) call(ctx context.Context, method, target string, body []byte, maxBytes int, token string) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("%w: build request", ErrAuthUnavailable)
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.secret)

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: request failed", ErrAuthUnavailable)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(maxBytes)+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read response", ErrAuthUnavailable)
	}
	if len(data) > maxBytes {
		return nil, fmt.Errorf("%w: response too large", ErrAuthUnavailable)
	}
	r, ok := httpx.DecodeServiceResponse(resp.StatusCode, data)
	if ok {
		if r.Code == httpx.CodeOK {
			return r.Data, nil
		}
		return nil, c.playerError(r.Code, r.Message, token)
	}
	// Mã riêng của user_service (NOT_FOUND, DATA_CONFLICT...) không có trong envelope chung.
	var failure struct {
		Success   *bool  `json:"success"`
		ErrorCode string `json:"error_code"`
	}
	if resp.StatusCode != http.StatusOK && json.Unmarshal(data, &failure) == nil && failure.Success != nil && !*failure.Success {
		return nil, newServiceError(failure.ErrorCode)
	}
	return nil, ErrAuthUnavailable
}

// Authenticate gọi user_service không kèm game_code: chỉ kiểm tra token và ban toàn cục.
func (c *HTTPUserAuthClient) Authenticate(ctx context.Context, accessToken string) (Identity, error) {
	body, err := json.Marshal(struct {
		AccessToken string `json:"access_token"`
	}{accessToken})
	if err != nil {
		return Identity{}, fmt.Errorf("%w: encode request", ErrAuthUnavailable)
	}
	data, err := c.call(ctx, http.MethodPost, c.urls.Authenticate, body, c.maxBytes, accessToken)
	if err != nil {
		return Identity{}, err
	}
	var out struct {
		UserID    string `json:"user_id"`
		SessionID string `json:"session_id"`
	}
	if json.Unmarshal(data, &out) != nil || strings.TrimSpace(out.UserID) == "" || strings.TrimSpace(out.SessionID) == "" {
		return Identity{}, ErrAuthUnavailable
	}
	return Identity{UserID: out.UserID, SessionID: out.SessionID}, nil
}

// CheckStatus kiểm tra phiên, ban và game của người chơi, kèm user_data.
func (c *HTTPUserAuthClient) CheckStatus(ctx context.Context, player Identity, gameCode string) (PlayerInfo, error) {
	body, err := json.Marshal(struct {
		UserID       string `json:"user_id"`
		SessionID    string `json:"session_id"`
		GameCode     string `json:"game_code"`
		ReadUserData bool   `json:"read_user_data"`
	}{player.UserID, player.SessionID, gameCode, true})
	if err != nil {
		return PlayerInfo{}, fmt.Errorf("%w: encode request", ErrAuthUnavailable)
	}
	data, err := c.call(ctx, http.MethodPost, c.urls.Status, body, c.maxBytes, "")
	if err != nil {
		return PlayerInfo{}, statusError(err)
	}
	info, err := decodeStatus(data)
	if err != nil {
		return PlayerInfo{}, err
	}
	info.UserID = player.UserID
	return info, nil
}

// decodeStatus đọc {user_data, user_data_version} của API kiểm tra trạng thái.
func decodeStatus(data []byte) (PlayerInfo, error) {
	var out struct {
		UserData json.RawMessage `json:"user_data"`
		Version  *int64          `json:"user_data_version"`
	}
	if json.Unmarshal(data, &out) != nil || len(out.UserData) == 0 || out.UserData[0] != '{' || out.Version == nil || *out.Version < 0 {
		return PlayerInfo{}, ErrAuthUnavailable
	}
	return PlayerInfo{UserData: NormalizeUserData(out.UserData), DataVersion: out.Version}, nil
}
