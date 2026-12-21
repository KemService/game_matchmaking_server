package matchfunction

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/googleforgames/open-match2/v2/pkg/pb"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/KemNetServices/game_matchmaking_server/internal/configcache"
)

const (
	paramsExtension   = "mm.params"
	metaExtension     = "mm.meta"
	resultExtension   = "mm.result"
	userDataExtension = "mm.user_data"
)

// Service implement open_match2.MatchMakingFunctionService.
type Service struct {
	pb.UnimplementedMatchMakingFunctionServiceServer
	cache  *configcache.Cache
	logger *slog.Logger
	now    func() time.Time
}

// NewService tạo service dùng cache cấu hình.
func NewService(cache *configcache.Cache, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{cache: cache, logger: logger, now: time.Now}
}

type profileParams struct {
	GameID string `json:"game_id"`
	Mode   string `json:"mode"`
	Region string `json:"region"`
	Now    *int64 `json:"now"`
}

type ticketMeta struct {
	UserID   string   `json:"user_id"`
	GameID   string   `json:"game_id"`
	Mode     string   `json:"mode"`
	Region   string   `json:"region"`
	MMR      *float64 `json:"mmr"`
	QueuedAt *float64 `json:"queued_at"`
}

// Run nhận stream các chunk của profile, gom ticket theo pool rồi trả stream match.
func (s *Service) Run(stream pb.MatchMakingFunctionService_RunServer) error {
	chunks, err := receiveChunks(stream)
	if err != nil {
		return err
	}
	if len(chunks) == 0 {
		return nil
	}

	profile, pools := mergeChunks(chunks)
	params, err := readParams(profile)
	if err != nil {
		s.logger.Warn("invalid matchmaking profile params", "profile", profile.GetName(), "error", err.Error())
		return status.Error(codes.InvalidArgument, "invalid mm.params")
	}
	now := s.now().Unix()
	if params.Now != nil {
		now = *params.Now
	}

	game, found := s.cache.Game(params.GameID)
	if !found {
		return nil
	}
	mode, found := game.FindMode(params.Mode)
	if !found {
		return nil
	}

	original := map[string]*pb.Ticket{}
	poolNames := make([]string, 0, len(pools))
	for name := range pools {
		poolNames = append(poolNames, name)
	}
	sortStrings(poolNames)

	var tickets []Ticket
	for _, name := range poolNames {
		for _, t := range pools[name] {
			if t == nil {
				continue
			}
			if _, dup := original[t.GetId()]; dup {
				continue
			}
			original[t.GetId()] = t
			tickets = append(tickets, convertTicket(t))
		}
	}

	matches := MatchTickets(tickets, mode, game.Status == "enabled", Params{
		GameID: params.GameID,
		Mode:   params.Mode,
		Region: params.Region,
		Now:    now,
	})
	for _, m := range matches {
		out, err := toProtoMatch(m, original)
		if err != nil {
			return status.Error(codes.Internal, "encode match result")
		}
		if err := stream.Send(&pb.StreamedMmfResponse{Match: out}); err != nil {
			return err
		}
	}
	return nil
}

func receiveChunks(stream pb.MatchMakingFunctionService_RunServer) ([]*pb.ChunkedMmfRunRequest, error) {
	var chunks []*pb.ChunkedMmfRunRequest
	expected := int32(0)
	for {
		req, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if req == nil {
			continue
		}
		if req.GetNumChunks() > expected {
			expected = req.GetNumChunks()
		}
		chunks = append(chunks, req)
		// om-core không đóng phía gửi của stream sau khi gửi hết chunk, nên MMF
		// dừng nhận khi đã đủ num_chunks thay vì chờ EOF.
		if expected > 0 && int32(len(chunks)) >= expected {
			break
		}
	}
	if expected > 1 && int32(len(chunks)) < expected {
		return nil, status.Errorf(codes.InvalidArgument, "incomplete profile: received %d of %d chunks", len(chunks), expected)
	}
	return chunks, nil
}

// mergeChunks gom participant của các chunk theo tên pool.
func mergeChunks(chunks []*pb.ChunkedMmfRunRequest) (*pb.Profile, map[string][]*pb.Ticket) {
	profile := &pb.Profile{}
	pools := map[string][]*pb.Ticket{}
	for _, chunk := range chunks {
		p := chunk.GetProfile()
		if p == nil {
			continue
		}
		if profile.GetName() == "" {
			profile.Name = p.GetName()
		}
		if len(profile.Extensions) == 0 && len(p.GetExtensions()) > 0 {
			profile.Extensions = p.GetExtensions()
		}
		if len(profile.Pools) == 0 && len(p.GetPools()) > 0 {
			profile.Pools = p.GetPools()
		}
		for name, pool := range p.GetPools() {
			if pool == nil {
				continue
			}
			pools[name] = append(pools[name], pool.GetParticipants().GetTickets()...)
		}
	}
	return profile, pools
}

func readParams(profile *pb.Profile) (profileParams, error) {
	var params profileParams
	raw, ok := profile.GetExtensions()[paramsExtension]
	if ok && raw != nil {
		value, err := stringValue(raw)
		if err != nil {
			return params, err
		}
		if err := json.Unmarshal([]byte(value), &params); err != nil {
			return params, fmt.Errorf("decode mm.params: %w", err)
		}
	}
	if params.GameID == "" && strings.HasPrefix(profile.GetName(), "mm.") {
		params.GameID = strings.TrimPrefix(profile.GetName(), "mm.")
	}
	for _, pool := range profile.GetPools() {
		for _, f := range pool.GetTagPresentFilters() {
			tag := f.GetTag()
			switch {
			case params.GameID == "" && strings.HasPrefix(tag, "game:"):
				params.GameID = strings.TrimPrefix(tag, "game:")
			case params.Mode == "" && strings.HasPrefix(tag, "mode:"):
				params.Mode = strings.TrimPrefix(tag, "mode:")
			case params.Region == "" && strings.HasPrefix(tag, "region:"):
				params.Region = strings.TrimPrefix(tag, "region:")
			}
		}
	}
	if params.GameID == "" || params.Mode == "" {
		return params, errors.New("mm.params is missing game_id or mode")
	}
	return params, nil
}

func stringValue(raw *anypb.Any) (string, error) {
	var sv wrapperspb.StringValue
	if err := raw.UnmarshalTo(&sv); err != nil {
		return "", fmt.Errorf("extension is not a StringValue: %w", err)
	}
	return sv.GetValue(), nil
}

func convertTicket(t *pb.Ticket) Ticket {
	out := Ticket{ID: t.GetId()}
	attrs := t.GetAttributes()
	args := attrs.GetStringArgs()
	out.GameID = args["game_id"]
	out.Mode = args["mode"]
	out.Region = args["region"]
	out.UserID = args["user_id"]
	hasUserData := false
	if raw, ok := t.GetExtensions()[userDataExtension]; ok && raw != nil {
		if value, err := stringValue(raw); err == nil {
			hasUserData = true
			out.MMR = mmrFromUserData(value)
		}
	}
	if !hasUserData {
		if mmr, ok := attrs.GetDoubleArgs()["mmr"]; ok {
			out.MMR = mmr
		}
	}
	hasQueuedAt := false

	if raw, ok := t.GetExtensions()[metaExtension]; ok && raw != nil {
		if value, err := stringValue(raw); err == nil {
			var meta ticketMeta
			if err := json.Unmarshal([]byte(value), &meta); err == nil {
				if out.UserID == "" {
					out.UserID = meta.UserID
				}
				if out.GameID == "" {
					out.GameID = meta.GameID
				}
				if out.Mode == "" {
					out.Mode = meta.Mode
				}
				if out.Region == "" {
					out.Region = meta.Region
				}
				if _, hasMMR := attrs.GetDoubleArgs()["mmr"]; !hasUserData && !hasMMR && meta.MMR != nil {
					out.MMR = *meta.MMR
				}
				if meta.QueuedAt != nil {
					out.QueuedAt = int64(*meta.QueuedAt)
					hasQueuedAt = true
				}
			}
		}
	}
	for _, tag := range attrs.GetTags() {
		switch {
		case out.GameID == "" && strings.HasPrefix(tag, "game:"):
			out.GameID = strings.TrimPrefix(tag, "game:")
		case out.Mode == "" && strings.HasPrefix(tag, "mode:"):
			out.Mode = strings.TrimPrefix(tag, "mode:")
		case out.Region == "" && strings.HasPrefix(tag, "region:"):
			out.Region = strings.TrimPrefix(tag, "region:")
		}
	}
	if !hasQueuedAt && attrs.GetCreationTime() != nil {
		out.QueuedAt = attrs.GetCreationTime().GetSeconds()
	}
	return out
}

// mmrFromUserData đọc mmr từ chuỗi JSON user_data.
// Thiếu mmr, user_data không phải object hoặc mmr không phải số hữu hạn thì trả 0.
func mmrFromUserData(userData string) float64 {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(userData), &obj); err != nil {
		return 0
	}
	raw, ok := obj["mmr"]
	if !ok {
		return 0
	}
	var mmr float64
	if err := json.Unmarshal(raw, &mmr); err != nil || math.IsNaN(mmr) || math.IsInf(mmr, 0) {
		return 0
	}
	return mmr
}

func toProtoMatch(m Match, original map[string]*pb.Ticket) (*pb.Match, error) {
	payload, err := json.Marshal(struct {
		GameID string `json:"game_id"`
		Mode   string `json:"mode"`
		Region string `json:"region"`
		Teams  []Team `json:"teams"`
	}{m.GameID, m.Mode, m.Region, m.Teams})
	if err != nil {
		return nil, err
	}
	ext, err := anypb.New(&wrapperspb.StringValue{Value: string(payload)})
	if err != nil {
		return nil, err
	}

	out := &pb.Match{
		Rosters:    make(map[string]*pb.Roster, len(m.Teams)),
		Extensions: map[string]*anypb.Any{resultExtension: ext},
	}
	for i, team := range m.Teams {
		name := "team_" + strconv.Itoa(team.Team)
		roster := &pb.Roster{Name: name}
		if i < len(m.Tickets) {
			for _, t := range m.Tickets[i] {
				if src, ok := original[t.ID]; ok {
					roster.Tickets = append(roster.Tickets, proto.Clone(src).(*pb.Ticket))
				}
			}
		}
		out.Rosters[name] = roster
	}
	return out, nil
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
