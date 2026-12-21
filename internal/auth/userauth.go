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

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/KemNetServices/game_matchmaking_server/internal/servers"
	"github.com/KemNetServices/game_matchmaking_server/internal/userauthpb"
)

var (
	// ErrInvalidToken tương ứng token không hợp lệ từ user_service.
	ErrInvalidToken = errors.New("auth: invalid token")
	// ErrAuthUnavailable tương ứng lỗi hoặc timeout khi gọi user_service.
	ErrAuthUnavailable = errors.New("auth: user service unavailable")
)

// maxAuthResponseBytes giới hạn kích thước body phản hồi HTTP của user_service.
const maxAuthResponseBytes = 64 << 10

// HTTPAuthPath là đường dẫn HTTP API xác thực trên user_service.
const HTTPAuthPath = "/internal/users/authenticate"

// PlayerInfo là kết quả xác thực người chơi.
type PlayerInfo struct {
	Valid    bool
	UserID   string
	IsBanned bool
	// UserData là JSON object chứa dữ liệu tìm trận, ví dụ {"mmr": 1200}.
	UserData json.RawMessage
}

// UserAuthClient xác thực access token của người chơi cho một game và lấy user_data.
type UserAuthClient interface {
	VerifyPlayer(ctx context.Context, accessToken, gameCode string) (PlayerInfo, error)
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

// GrpcUserAuthClient gọi UserAuthService.VerifyPlayer trên user_service.
type GrpcUserAuthClient struct {
	conn    *grpc.ClientConn
	api     userauthpb.UserAuthServiceClient
	timeout time.Duration
	secret  string
}

// NewGrpcUserAuthClient kết nối tới USER_SERVICE_ADDR.
// useTLS=false dùng plaintext; useTLS=true dùng TLS hệ thống.
// secret là GAME_SERVER_SECRET, gửi trong metadata x-game-server-secret.
func NewGrpcUserAuthClient(addr string, useTLS bool, timeout time.Duration, secret string) (*GrpcUserAuthClient, error) {
	if addr == "" {
		return nil, errors.New("USER_SERVICE_ADDR is required")
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	creds := insecure.NewCredentials()
	if useTLS {
		creds = credentials.NewTLS(nil)
	}
	conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(creds))
	if err != nil {
		return nil, fmt.Errorf("connect user_service: %w", err)
	}
	return &GrpcUserAuthClient{
		conn:    conn,
		api:     userauthpb.NewUserAuthServiceClient(conn),
		timeout: timeout,
		secret:  secret,
	}, nil
}

// Close đóng kết nối gRPC.
func (c *GrpcUserAuthClient) Close() error {
	return c.conn.Close()
}

// VerifyPlayer gọi user_service và ánh xạ lỗi gRPC.
func (c *GrpcUserAuthClient) VerifyPlayer(ctx context.Context, accessToken, gameCode string) (PlayerInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	ctx = metadata.AppendToOutgoingContext(ctx, strings.ToLower(servers.SecretHeader), c.secret)
	resp, err := c.api.VerifyPlayer(ctx, &userauthpb.VerifyPlayerRequest{
		AccessToken: accessToken,
		GameCode:    gameCode,
	})
	if err != nil {
		if status.Code(err) == codes.Unauthenticated {
			return PlayerInfo{}, ErrInvalidToken
		}
		return PlayerInfo{}, fmt.Errorf("%w: %s", ErrAuthUnavailable, status.Code(err))
	}
	return PlayerInfo{
		Valid:    resp.GetValid(),
		UserID:   resp.GetUserId(),
		IsBanned: resp.GetIsBanned(),
		UserData: NormalizeUserData([]byte(resp.GetUserData())),
	}, nil
}

// HTTPUserAuthClient gọi POST /internal/users/authenticate trên user_service.
type HTTPUserAuthClient struct {
	endpoint string
	client   *http.Client
	timeout  time.Duration
	secret   string
}

// NewHTTPUserAuthClient tạo client HTTP tới USER_SERVICE_URL.
// secret là GAME_SERVER_SECRET, gửi trong header X-Game-Server-Secret.
func NewHTTPUserAuthClient(baseURL string, timeout time.Duration, secret string) (*HTTPUserAuthClient, error) {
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
	endpoint := strings.TrimRight(u.String(), "/") + HTTPAuthPath
	return &HTTPUserAuthClient{
		endpoint: endpoint,
		timeout:  timeout,
		secret:   secret,
		client: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

type httpAuthRequest struct {
	AccessToken string `json:"access_token"`
	GameCode    string `json:"game_code"`
}

type httpAuthResponse struct {
	Valid    bool            `json:"valid"`
	UserID   string          `json:"user_id"`
	IsBanned bool            `json:"is_banned"`
	UserData json.RawMessage `json:"user_data"`
}

// VerifyPlayer gọi HTTP API xác thực của user_service.
func (c *HTTPUserAuthClient) VerifyPlayer(ctx context.Context, accessToken, gameCode string) (PlayerInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	body, err := json.Marshal(httpAuthRequest{AccessToken: accessToken, GameCode: gameCode})
	if err != nil {
		return PlayerInfo{}, fmt.Errorf("%w: encode request", ErrAuthUnavailable)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return PlayerInfo{}, fmt.Errorf("%w: build request", ErrAuthUnavailable)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set(servers.SecretHeader, c.secret)

	resp, err := c.client.Do(req)
	if err != nil {
		return PlayerInfo{}, fmt.Errorf("%w: request failed", ErrAuthUnavailable)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		return PlayerInfo{}, ErrInvalidToken
	}
	if resp.StatusCode != http.StatusOK {
		return PlayerInfo{}, fmt.Errorf("%w: http status %d", ErrAuthUnavailable, resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxAuthResponseBytes+1))
	if err != nil {
		return PlayerInfo{}, fmt.Errorf("%w: read response", ErrAuthUnavailable)
	}
	if len(data) > maxAuthResponseBytes {
		return PlayerInfo{}, fmt.Errorf("%w: response too large", ErrAuthUnavailable)
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return PlayerInfo{}, fmt.Errorf("%w: invalid response json", ErrAuthUnavailable)
	}
	var out httpAuthResponse
	if err := json.Unmarshal(trimmed, &out); err != nil {
		return PlayerInfo{}, fmt.Errorf("%w: invalid response json", ErrAuthUnavailable)
	}
	userData := out.UserData
	if len(bytes.TrimSpace(userData)) > 0 {
		ud := bytes.TrimSpace(userData)
		if !bytes.Equal(ud, []byte("null")) && ud[0] != '{' {
			return PlayerInfo{}, fmt.Errorf("%w: user_data is not an object", ErrAuthUnavailable)
		}
	}
	return PlayerInfo{
		Valid:    out.Valid,
		UserID:   out.UserID,
		IsBanned: out.IsBanned,
		UserData: NormalizeUserData(userData),
	}, nil
}
