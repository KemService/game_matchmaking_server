package auth

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/KemNetServices/game_matchmaking_server/internal/userauthpb"
)

func TestMockUserAuthTokens(t *testing.T) {
	client := NewMockUserAuthClient(1000)
	tests := []struct {
		name   string
		token  string
		valid  bool
		userID string
		banned bool
		mmr    float64
	}{
		{"with mmr", "mock:u_101:1200", true, "u_101", false, 1200},
		{"decimal mmr", "mock:player-7:987.5", true, "player-7", false, 987.5},
		{"zero mmr", "mock:u_101:0", true, "u_101", false, 0},
		{"default mmr", "mock:u_101", true, "u_101", false, 1000},
		{"banned default", "mock:banned:u_9", true, "u_9", true, 0},
		{"banned with mmr", "mock:banned:u_9:50", true, "u_9", true, 50},
		{"user id banned", "mock:banned:banned", true, "banned", true, 0},
		{"user id named banned without prefix", "mock:banned", true, "banned", false, 1000},
		{"invalid literal", "mock:invalid", false, "", false, 0},
		{"other string", "token", false, "", false, 0},
		{"empty", "", false, "", false, 0},
		{"bad user id", "mock:bad user", false, "", false, 0},
		{"user id with colon too many parts", "mock:a:b:c", false, "", false, 0},
		{"non numeric mmr", "mock:u_1:abc", false, "", false, 0},
		{"nan mmr", "mock:u_1:NaN", false, "", false, 0},
		{"inf mmr", "mock:u_1:Inf", false, "", false, 0},
		{"empty user", "mock:", false, "", false, 0},
		{"banned empty user", "mock:banned:", false, "", false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := client.VerifyPlayer(context.Background(), tt.token, "game_demo_1v1")
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Valid != tt.valid || got.UserID != tt.userID || got.IsBanned != tt.banned || got.MMR != tt.mmr {
				t.Fatalf("got %+v, want valid=%v user=%q banned=%v mmr=%v", got, tt.valid, tt.userID, tt.banned, tt.mmr)
			}
		})
	}
}

func TestMockUserAuthRejectsLongUserID(t *testing.T) {
	id := ""
	for i := 0; i < 65; i++ {
		id += "a"
	}
	got, err := NewMockUserAuthClient(1000).VerifyPlayer(context.Background(), "mock:"+id, "g")
	if err != nil {
		t.Fatal(err)
	}
	if got.Valid {
		t.Fatalf("user id longer than 64 must be invalid")
	}
}

type fakeAuthServer struct {
	userauthpb.UnimplementedUserAuthServiceServer
	resp  *userauthpb.VerifyPlayerResponse
	err   error
	delay time.Duration
	req   chan *userauthpb.VerifyPlayerRequest
}

func (f *fakeAuthServer) VerifyPlayer(ctx context.Context, req *userauthpb.VerifyPlayerRequest) (*userauthpb.VerifyPlayerResponse, error) {
	if f.req != nil {
		f.req <- req
	}
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if f.err != nil {
		return nil, f.err
	}
	return f.resp, nil
}

func startAuthServer(t *testing.T, srv *fakeAuthServer) string {
	t.Helper()
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gs := grpc.NewServer()
	userauthpb.RegisterUserAuthServiceServer(gs, srv)
	go func() { _ = gs.Serve(lis) }()
	t.Cleanup(gs.Stop)
	return lis.Addr().String()
}

func TestGrpcUserAuthSuccess(t *testing.T) {
	reqs := make(chan *userauthpb.VerifyPlayerRequest, 1)
	addr := startAuthServer(t, &fakeAuthServer{
		req: reqs,
		resp: &userauthpb.VerifyPlayerResponse{
			Valid:      true,
			UserId:     "u_101",
			Mmr:        0,
			Attributes: map[string]string{"role": "player"},
		},
	})
	client, err := NewGrpcUserAuthClient(addr, false, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	got, err := client.VerifyPlayer(context.Background(), "tok", "game_demo_1v1")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Valid || got.UserID != "u_101" || got.MMR != 0 || got.Attributes["role"] != "player" {
		t.Fatalf("unexpected result %+v", got)
	}
	req := <-reqs
	if req.GetAccessToken() != "tok" || req.GetGameId() != "game_demo_1v1" {
		t.Fatalf("request not forwarded: %+v", req)
	}
}

func TestGrpcUserAuthErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want error
	}{
		{"unauthenticated", status.Error(codes.Unauthenticated, "no"), ErrInvalidToken},
		{"unavailable", status.Error(codes.Unavailable, "down"), ErrAuthUnavailable},
		{"internal", status.Error(codes.Internal, "boom"), ErrAuthUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			addr := startAuthServer(t, &fakeAuthServer{err: tt.err})
			client, err := NewGrpcUserAuthClient(addr, false, 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			_, err = client.VerifyPlayer(context.Background(), "tok", "game")
			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestGrpcUserAuthTimeout(t *testing.T) {
	addr := startAuthServer(t, &fakeAuthServer{
		delay: 500 * time.Millisecond,
		resp:  &userauthpb.VerifyPlayerResponse{Valid: true, UserId: "u"},
	})
	client, err := NewGrpcUserAuthClient(addr, false, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_, err = client.VerifyPlayer(context.Background(), "tok", "game")
	if !errors.Is(err, ErrAuthUnavailable) {
		t.Fatalf("error = %v, want %v", err, ErrAuthUnavailable)
	}
}

func TestGrpcUserAuthRequiresAddress(t *testing.T) {
	if _, err := NewGrpcUserAuthClient("", false, time.Second); err == nil {
		t.Fatal("expected error for empty USER_SERVICE_ADDR")
	}
}
