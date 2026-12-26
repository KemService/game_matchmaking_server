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

	"github.com/KemNetServices/game_matchmaking_server/internal/httpx"
)

var (
	ErrUserBanned   = errors.New("auth: user banned")
	ErrInvalidToken = errors.New("auth: invalid token")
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

// defaultMaxResponseBytes giới hạn body phản hồi của user_service khi không cấu hình.
const defaultMaxResponseBytes = 2 << 20

// HTTPAuthPath là đường dẫn HTTP API xác thực trên user_service.
const HTTPAuthPath = "/internal/users/authenticate"

// DataToken cho Game Server đọc user_data của một người chơi và ghi một lần.
// Không gửi cho Game Client.
type DataToken struct {
	Token     string `json:"data_token,omitempty"`
	ExpiresAt string `json:"data_token_expires_at,omitempty"`
}

// PlayerInfo là kết quả xác thực người chơi.
type PlayerInfo struct {
	UserID string
	// UserData là JSON object chứa dữ liệu tìm trận, ví dụ {"mmr": 1200}.
	UserData  json.RawMessage
	DataToken DataToken
}

// UserAuthClient xác thực access token của người chơi cho một game.
// withData lấy thêm user_data và data token; không có thì chỉ trả UserID.
type UserAuthClient interface {
	VerifyPlayer(ctx context.Context, accessToken, gameCode string, withData bool) (PlayerInfo, error)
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

// HTTPUserAuthClient gọi POST /internal/users/authenticate trên user_service.
type HTTPUserAuthClient struct {
	endpoint string
	client   *http.Client
	timeout  time.Duration
	secret   string
	maxBytes int
	tokenTTL time.Duration
}

// defaultDataTokenTTL là thời hạn data token khi không cấu hình.
const defaultDataTokenTTL = time.Hour

// NewHTTPUserAuthClient tạo client HTTP tới USER_SERVICE_URL. maxBytes giới hạn body phản hồi,
// tokenTTL là thời hạn data token xin từ user_service.
func NewHTTPUserAuthClient(baseURL string, timeout time.Duration, secret string, maxBytes int, tokenTTL time.Duration) (*HTTPUserAuthClient, error) {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return nil, errors.New("USER_SERVICE_URL is required")
	}
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("USER_SERVICE_URL must be an http or https URL")
	}
	if u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return nil, errors.New("USER_SERVICE_URL must not contain userinfo, query or fragment")
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxResponseBytes
	}
	if tokenTTL <= 0 {
		tokenTTL = defaultDataTokenTTL
	}
	endpoint := strings.TrimRight(u.String(), "/") + HTTPAuthPath
	return &HTTPUserAuthClient{
		endpoint: endpoint,
		timeout:  timeout,
		secret:   secret,
		maxBytes: maxBytes,
		tokenTTL: tokenTTL,
		client: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

type httpAuthRequest struct {
	AccessToken        string `json:"access_token"`
	GameCode           string `json:"game_code"`
	ReadUserData       bool   `json:"read_user_data,omitempty"`
	CreateDataToken    bool   `json:"create_data_token,omitempty"`
	DataTokenExpiresIn int    `json:"data_token_expires_in,omitempty"`
}

type httpAuthResponse struct {
	UserID   string          `json:"user_id"`
	UserData json.RawMessage `json:"user_data"`
	DataToken
}

// VerifyPlayer gọi HTTP API xác thực của user_service.
func (c *HTTPUserAuthClient) VerifyPlayer(ctx context.Context, accessToken, gameCode string, withData bool) (PlayerInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	request := httpAuthRequest{AccessToken: accessToken, GameCode: gameCode}
	if withData {
		request.ReadUserData, request.CreateDataToken = true, true
		request.DataTokenExpiresIn = int(c.tokenTTL / time.Second)
	}
	body, err := json.Marshal(request)
	if err != nil {
		return PlayerInfo{}, fmt.Errorf("%w: encode request", ErrAuthUnavailable)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return PlayerInfo{}, fmt.Errorf("%w: build request", ErrAuthUnavailable)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.secret)

	resp, err := c.client.Do(req)
	if err != nil {
		return PlayerInfo{}, fmt.Errorf("%w: request failed", ErrAuthUnavailable)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(c.maxBytes)+1))
	if err != nil {
		return PlayerInfo{}, fmt.Errorf("%w: read response", ErrAuthUnavailable)
	}
	if len(data) > c.maxBytes {
		return PlayerInfo{}, fmt.Errorf("%w: response too large", ErrAuthUnavailable)
	}
	r, ok := httpx.DecodeServiceResponse(resp.StatusCode, data)
	if !ok {
		return PlayerInfo{}, ErrAuthUnavailable
	}
	switch r.Code {
	case httpx.CodeInvalidToken:
		return PlayerInfo{}, rejection(ErrInvalidToken, r.Message, accessToken, c.secret)
	case httpx.CodeUserBanned:
		return PlayerInfo{}, rejection(ErrUserBanned, r.Message, accessToken, c.secret)
	case httpx.CodeOK:
		var out httpAuthResponse
		if json.Unmarshal(r.Data, &out) != nil || strings.TrimSpace(out.UserID) == "" {
			return PlayerInfo{}, ErrAuthUnavailable
		}
		if !withData {
			return PlayerInfo{UserID: out.UserID}, nil
		}
		if len(out.UserData) == 0 || out.UserData[0] != '{' {
			return PlayerInfo{}, ErrAuthUnavailable
		}
		return PlayerInfo{UserID: out.UserID, UserData: NormalizeUserData(out.UserData), DataToken: out.DataToken}, nil
	default:
		return PlayerInfo{}, ErrAuthUnavailable
	}
}
