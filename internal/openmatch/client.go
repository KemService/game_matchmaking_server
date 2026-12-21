// Package openmatch cung cấp client gRPC tới om-core cho frontend và director.
package openmatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/googleforgames/open-match2/v2/pkg/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

const (
	defaultTimeout  = 10 * time.Second
	paramsExtension = "mm.params"
)

// Client gọi OpenMatchService của om-core.
type Client struct {
	conn    *grpc.ClientConn
	api     pb.OpenMatchServiceClient
	mmf     *pb.MatchmakingFunctionSpec
	timeout time.Duration
}

// Dial kết nối tới OM_CORE_ADDR và chuẩn bị thông tin MMF từ MMF_ADDR.
func Dial(omCoreAddr, mmfAddr string) (*Client, error) {
	if omCoreAddr == "" {
		return nil, errors.New("OM_CORE_ADDR is required")
	}
	mmf, err := MMFSpec(mmfAddr)
	if err != nil {
		return nil, err
	}
	conn, err := grpc.NewClient(omCoreAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return nil, fmt.Errorf("connect om-core: %w", err)
	}
	return &Client{
		conn:    conn,
		api:     pb.NewOpenMatchServiceClient(conn),
		mmf:     mmf,
		timeout: defaultTimeout,
	}, nil
}

// MMFSpec tách host và port từ MMF_ADDR thành cấu hình MMF cho om-core.
func MMFSpec(addr string) (*pb.MatchmakingFunctionSpec, error) {
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("MMF_ADDR must be host:port")
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return nil, fmt.Errorf("MMF_ADDR has an invalid port")
	}
	if host == "" {
		return nil, fmt.Errorf("MMF_ADDR must include a host")
	}
	// om-core phân tích địa chỉ MMF bằng url.Parse("<host>:<port>"). Nếu host
	// không có scheme, "mmf" bị hiểu là scheme và phần host thành rỗng, nên
	// om-core không kết nối được tới MMF. Thêm "http://" để giữ kết nối gRPC
	// không TLS và có host hợp lệ, giống ví dụ trong tài liệu API của Open Match 2.
	if !strings.Contains(host, "://") {
		host = "http://" + host
	}
	return &pb.MatchmakingFunctionSpec{
		Name: "mmf",
		Host: host,
		Port: int32(port),
		Type: pb.MatchmakingFunctionSpec_GRPC,
	}, nil
}

// Close đóng kết nối gRPC.
func (c *Client) Close() error {
	return c.conn.Close()
}

func (c *Client) callContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return context.WithCancel(ctx)
	}
	return context.WithTimeout(ctx, c.timeout)
}

// CreateTicket tạo ticket trên om-core. Ticket mới ở trạng thái inactive.
func (c *Client) CreateTicket(ctx context.Context, ticket *pb.Ticket) (string, error) {
	ctx, cancel := c.callContext(ctx)
	defer cancel()
	resp, err := c.api.CreateTicket(ctx, &pb.CreateTicketRequest{Ticket: ticket})
	if err != nil {
		return "", fmt.Errorf("create ticket: %w", err)
	}
	if resp.GetTicketId() == "" {
		return "", errors.New("create ticket: om-core returned an empty ticket id")
	}
	return resp.GetTicketId(), nil
}

// ActivateTickets chuyển các ticket của Open Match sang trạng thái active.
func (c *Client) ActivateTickets(ctx context.Context, ticketIDs []string) error {
	if len(ticketIDs) == 0 {
		return nil
	}
	ctx, cancel := c.callContext(ctx)
	defer cancel()
	if _, err := c.api.ActivateTickets(ctx, &pb.ActivateTicketsRequest{TicketIds: ticketIDs}); err != nil {
		return fmt.Errorf("activate tickets: %w", err)
	}
	return nil
}

// DeactivateTickets chuyển các ticket của Open Match sang trạng thái inactive.
func (c *Client) DeactivateTickets(ctx context.Context, ticketIDs []string) error {
	if len(ticketIDs) == 0 {
		return nil
	}
	ctx, cancel := c.callContext(ctx)
	defer cancel()
	if _, err := c.api.DeactivateTickets(ctx, &pb.DeactivateTicketsRequest{TicketIds: ticketIDs}); err != nil {
		return fmt.Errorf("deactivate tickets: %w", err)
	}
	return nil
}

// BuildProfile tạo profile cho một tổ hợp (game_id, mode, region).
func BuildProfile(gameID, mode, region string, now int64) (*pb.Profile, error) {
	params, err := json.Marshal(struct {
		GameID string `json:"game_id"`
		Mode   string `json:"mode"`
		Region string `json:"region"`
		Now    int64  `json:"now"`
	}{gameID, mode, region, now})
	if err != nil {
		return nil, fmt.Errorf("encode mm.params: %w", err)
	}
	ext, err := anypb.New(&wrapperspb.StringValue{Value: string(params)})
	if err != nil {
		return nil, fmt.Errorf("encode mm.params extension: %w", err)
	}
	return &pb.Profile{
		Name: "mm." + gameID,
		Pools: map[string]*pb.Pool{
			"all": {
				Name: "all",
				TagPresentFilters: []*pb.Pool_TagPresentFilter{
					{Tag: "game:" + gameID},
					{Tag: "mode:" + mode},
					{Tag: "region:" + region},
				},
			},
		},
		Extensions: map[string]*anypb.Any{paramsExtension: ext},
	}, nil
}

// InvokeMatchmakingFunctions gọi MMF qua om-core cho một tổ hợp và đọc toàn bộ stream match.
func (c *Client) InvokeMatchmakingFunctions(ctx context.Context, gameID, mode, region string, now int64) ([]*pb.Match, error) {
	profile, err := BuildProfile(gameID, mode, region, now)
	if err != nil {
		return nil, err
	}
	ctx, cancel := c.callContext(ctx)
	defer cancel()
	stream, err := c.api.InvokeMatchmakingFunctions(ctx, &pb.MmfRequest{
		Profile: profile,
		Mmfs:    []*pb.MatchmakingFunctionSpec{c.mmf},
	})
	if err != nil {
		return nil, fmt.Errorf("invoke matchmaking functions: %w", err)
	}
	var matches []*pb.Match
	for {
		resp, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return matches, fmt.Errorf("receive matchmaking result: %w", err)
		}
		if resp.GetMatch() != nil {
			matches = append(matches, resp.GetMatch())
		}
	}
	return matches, nil
}
