package auth

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	"github.com/KemNetServices/game_matchmaking_server/internal/userauthpb"
)

var (
	// ErrInvalidToken tương ứng gRPC status Unauthenticated từ user_service.
	ErrInvalidToken = errors.New("auth: invalid token")
	// ErrAuthUnavailable tương ứng lỗi gRPC khác hoặc timeout khi gọi user_service.
	ErrAuthUnavailable = errors.New("auth: user service unavailable")
)

var userIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// PlayerInfo là kết quả xác thực người chơi.
type PlayerInfo struct {
	Valid      bool
	UserID     string
	IsBanned   bool
	MMR        float64
	Attributes map[string]string
}

// UserAuthClient xác thực access token của người chơi cho một game.
type UserAuthClient interface {
	VerifyPlayer(ctx context.Context, accessToken, gameID string) (PlayerInfo, error)
}

// MockUserAuthClient phân tích token mock, không gọi mạng.
type MockUserAuthClient struct {
	defaultMMR float64
}

// NewMockUserAuthClient tạo client mock. defaultMMR tương ứng MOCK_AUTH_DEFAULT_MMR.
func NewMockUserAuthClient(defaultMMR float64) *MockUserAuthClient {
	return &MockUserAuthClient{defaultMMR: defaultMMR}
}

// VerifyPlayer phân tích các dạng token mock theo API_CONTRACTS.md mục 2.1.
func (m *MockUserAuthClient) VerifyPlayer(_ context.Context, accessToken, _ string) (PlayerInfo, error) {
	invalid := PlayerInfo{}
	if !strings.HasPrefix(accessToken, "mock:") {
		return invalid, nil
	}
	rest := strings.TrimPrefix(accessToken, "mock:")
	if rest == "invalid" {
		return invalid, nil
	}

	parts := strings.Split(rest, ":")
	banned := false
	// mock:banned:<user_id>[:<mmr>]. Riêng "mock:banned" là user_id "banned".
	if parts[0] == "banned" && len(parts) >= 2 {
		banned = true
		parts = parts[1:]
	}
	if len(parts) < 1 || len(parts) > 2 {
		return invalid, nil
	}
	userID := parts[0]
	if !userIDPattern.MatchString(userID) {
		return invalid, nil
	}
	mmr := m.defaultMMR
	if banned {
		mmr = 0
	}
	if len(parts) == 2 {
		parsed, err := strconv.ParseFloat(parts[1], 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return invalid, nil
		}
		mmr = parsed
	}
	return PlayerInfo{Valid: true, UserID: userID, IsBanned: banned, MMR: mmr}, nil
}

// GrpcUserAuthClient gọi UserAuthService.VerifyPlayer trên user_service.
type GrpcUserAuthClient struct {
	conn    *grpc.ClientConn
	api     userauthpb.UserAuthServiceClient
	timeout time.Duration
}

// NewGrpcUserAuthClient kết nối tới USER_SERVICE_ADDR.
// useTLS=false dùng plaintext; useTLS=true dùng TLS hệ thống.
func NewGrpcUserAuthClient(addr string, useTLS bool, timeout time.Duration) (*GrpcUserAuthClient, error) {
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
	}, nil
}

// Close đóng kết nối gRPC.
func (c *GrpcUserAuthClient) Close() error {
	return c.conn.Close()
}

// VerifyPlayer gọi user_service và ánh xạ lỗi gRPC.
func (c *GrpcUserAuthClient) VerifyPlayer(ctx context.Context, accessToken, gameID string) (PlayerInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	resp, err := c.api.VerifyPlayer(ctx, &userauthpb.VerifyPlayerRequest{
		AccessToken: accessToken,
		GameId:      gameID,
	})
	if err != nil {
		if status.Code(err) == codes.Unauthenticated {
			return PlayerInfo{}, ErrInvalidToken
		}
		return PlayerInfo{}, fmt.Errorf("%w: %s", ErrAuthUnavailable, status.Code(err))
	}
	return PlayerInfo{
		Valid:      resp.GetValid(),
		UserID:     resp.GetUserId(),
		IsBanned:   resp.GetIsBanned(),
		MMR:        resp.GetMmr(),
		Attributes: resp.GetAttributes(),
	}, nil
}
