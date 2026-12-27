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

// defaultMaxResponseBytes giới hạn body phản hồi của user_service cho mỗi người chơi khi không cấu hình.
const defaultMaxResponseBytes = 2 << 20

// HTTPAuthPath là đường dẫn HTTP API xác thực trên user_service.
const HTTPAuthPath = "/internal/users/authenticate"

// PlayerInfo là kết quả xác thực người chơi.
type PlayerInfo struct {
	UserID string
	// UserData là JSON object chứa dữ liệu tìm trận, ví dụ {"mmr": 1200}.
	UserData json.RawMessage
	// DataVersion là version của UserData trên user_service, dùng khi ghi lại cuối trận.
	// nil khi dữ liệu không đọc từ user_service.
	DataVersion *int64
}

// PlayerResult là kết quả của một người chơi khi xác thực nhiều người.
type PlayerResult struct {
	PlayerInfo
	Err error
}

// PlayerToken là access token kèm user_id của người chơi được mong đợi.
type PlayerToken struct {
	UserID      string
	AccessToken string
}

// UserAuthClient xác thực access token của người chơi cho một game.
type UserAuthClient interface {
	// VerifyPlayer chỉ trả UserID; withData đọc thêm user_data và version.
	VerifyPlayer(ctx context.Context, accessToken, gameCode string, withData bool) (PlayerInfo, error)
	// VerifyPlayers xác thực và đọc user_data của nhiều người, kết quả cùng thứ tự players.
	VerifyPlayers(ctx context.Context, players []PlayerToken, gameCode string) []PlayerResult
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
	baseURL  string
	client   *http.Client
	timeout  time.Duration
	secret   string
	maxBytes int
}

// NewHTTPUserAuthClient tạo client HTTP tới USER_SERVICE_URL. timeout áp dụng cho từng request,
// maxBytes giới hạn body phản hồi tính trên mỗi người chơi.
func NewHTTPUserAuthClient(baseURL string, timeout time.Duration, secret string, maxBytes int) (*HTTPUserAuthClient, error) {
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
	return &HTTPUserAuthClient{
		baseURL:  strings.TrimRight(u.String(), "/"),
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

// serviceError giữ error_code của user_service để ghi log; người chơi chỉ nhận lỗi chung.
type serviceError struct{ code string }

func (e *serviceError) Error() string { return ErrAuthUnavailable.Error() + ": " + e.code }
func (e *serviceError) Unwrap() error { return ErrAuthUnavailable }

// maxErrorCodeLen chặn error_code lạ làm phình log.
const maxErrorCodeLen = 64

func newServiceError(code string) error {
	if code == "" || len(code) > maxErrorCodeLen {
		return ErrAuthUnavailable
	}
	return &serviceError{code: code}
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
func (c *HTTPUserAuthClient) call(ctx context.Context, method, path string, body []byte, maxBytes int, token string) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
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

// authenticate xác thực một access token và trả user_id.
func (c *HTTPUserAuthClient) authenticate(ctx context.Context, accessToken, gameCode string) (string, error) {
	body, err := json.Marshal(struct {
		AccessToken string `json:"access_token"`
		GameCode    string `json:"game_code"`
	}{accessToken, gameCode})
	if err != nil {
		return "", fmt.Errorf("%w: encode request", ErrAuthUnavailable)
	}
	data, err := c.call(ctx, http.MethodPost, HTTPAuthPath, body, c.maxBytes, accessToken)
	if err != nil {
		return "", err
	}
	return decodeUserID(data)
}

func decodeUserID(data []byte) (string, error) {
	var out struct {
		UserID string `json:"user_id"`
	}
	if json.Unmarshal(data, &out) != nil || strings.TrimSpace(out.UserID) == "" {
		return "", ErrAuthUnavailable
	}
	return out.UserID, nil
}

// VerifyPlayer xác thực người chơi, rồi đọc user_data khi withData.
func (c *HTTPUserAuthClient) VerifyPlayer(ctx context.Context, accessToken, gameCode string, withData bool) (PlayerInfo, error) {
	userID, err := c.authenticate(ctx, accessToken, gameCode)
	if err != nil {
		return PlayerInfo{}, err
	}
	if !withData {
		return PlayerInfo{UserID: userID}, nil
	}
	data, err := c.call(ctx, http.MethodGet, userDataPath(userID, gameCode), nil, c.maxBytes, "")
	if err != nil {
		return PlayerInfo{}, err
	}
	info, err := decodeSnapshot(data)
	if err != nil {
		return PlayerInfo{}, err
	}
	info.UserID = userID
	return info, nil
}

func userDataPath(userID, gameCode string) string {
	return "/internal/users/" + url.PathEscape(userID) + "/data/" + url.PathEscape(gameCode)
}

// decodeSnapshot đọc {user_data, version}.
func decodeSnapshot(data []byte) (PlayerInfo, error) {
	var out struct {
		UserData json.RawMessage `json:"user_data"`
		Version  *int64          `json:"version"`
	}
	if json.Unmarshal(data, &out) != nil || len(out.UserData) == 0 || out.UserData[0] != '{' || out.Version == nil || *out.Version < 0 {
		return PlayerInfo{}, ErrAuthUnavailable
	}
	return PlayerInfo{UserData: NormalizeUserData(out.UserData), DataVersion: out.Version}, nil
}
