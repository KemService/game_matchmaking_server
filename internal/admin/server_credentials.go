package admin

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/auth"
	"github.com/KemNetServices/game_matchmaking_server/internal/servers"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

var credentialPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
var errVerificationPending = errors.New("game server verification not acknowledged")

func (a *API) approveRegistration(ctx context.Context, id string) (*postgres.GameServer, error) {
	current, err := a.repo.GetGameServer(ctx, id)
	if err != nil {
		return nil, err
	}
	if !current.Verified && current.ServerSecret == "" {
		for {
			var random [32]byte
			if _, err := rand.Read(random[:]); err != nil {
				return nil, err
			}
			_, err := a.repo.ReserveServerSecret(ctx, id, base64.RawURLEncoding.EncodeToString(random[:]))
			if !errors.Is(err, postgres.ErrConflict) {
				if err != nil {
					return nil, err
				}
				break
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
	}
	timeout := time.Duration(a.cfg.HealthcheckTimeoutMS) * time.Millisecond
	var failed *postgres.GameServer
	saved, err := a.repo.VerifyServer(ctx, id, timeout, func(ctx context.Context, s *postgres.GameServer) error {
		if err := a.health.Verify(ctx, s.HealthURL, s.VerificationCode, s.ServerSecret); err != nil {
			if errors.Is(err, servers.ErrUnresponsive) {
				failed = s
			}
			return errVerificationPending
		}
		return nil
	})
	if err != nil {
		if failed != nil {
			if stateErr := a.setUnresponsive(ctx, failed, true); stateErr != nil {
				return nil, stateErr
			}
		}
		return nil, err
	}
	if err := a.syncServers(ctx, id); err != nil {
		return nil, err
	}
	return saved, nil
}

func (a *API) handleDeregister(w http.ResponseWriter, r *http.Request) {
	a.updateRegistration(w, r, "deregister")
}

func (a *API) handleServerOnline(w http.ResponseWriter, r *http.Request) {
	a.updateRegistration(w, r, "online")
}

func (a *API) handleServerOffline(w http.ResponseWriter, r *http.Request) {
	a.updateRegistration(w, r, "offline")
}

// handleMatchEnd nhận báo kết thúc trận từ máy chủ đang giữ trận. Chỉ request sai
// secret bị tính rate limit vì một máy chủ có thể kết thúc nhiều trận mỗi phút.
func (a *API) handleMatchEnd(w http.ResponseWriter, r *http.Request) {
	reject := func() {
		if !a.registrationRateLimited(w, r) {
			writeError(w, http.StatusUnauthorized, "SERVER_SECRET_INVALID", "invalid server credential", nil)
		}
	}
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || !credentialPattern.MatchString(token) {
		reject()
		return
	}
	id, err := a.repo.ServerIDBySecret(r.Context(), token)
	if errors.Is(err, postgres.ErrNotFound) {
		reject()
		return
	}
	if err != nil {
		a.internalError(w, r, "lookup server credential", err)
		return
	}
	a.endMatch(w, r, id)
}

const (
	// maxMatchEndBody bằng giới hạn body ghi nhiều của user_service.
	maxMatchEndBody = 40 << 20
	// saveUserDataTimeout giữ việc ghi trong WriteTimeout của HTTP server.
	saveUserDataTimeout = 20 * time.Second
)

// matchEndRequest là body báo hết trận; UserData[i] là user_data mới của UserIDs[i].
type matchEndRequest struct {
	MatchID  string            `json:"match_id"`
	UserIDs  []string          `json:"user_ids"`
	UserData []json.RawMessage `json:"user_data"`
}

// invalidField trả tên trường sai, rỗng nếu request hợp lệ.
func (m matchEndRequest) invalidField() string {
	if m.MatchID == "" || len(m.MatchID) > 128 {
		return "match_id"
	}
	if len(m.UserIDs) != len(m.UserData) {
		return "user_data"
	}
	seen := make(map[string]bool, len(m.UserIDs))
	for i, id := range m.UserIDs {
		if id == "" || len(id) > 128 || seen[id] {
			return "user_ids"
		}
		seen[id] = true
		if raw := bytes.TrimSpace(m.UserData[i]); len(raw) == 0 || raw[0] != '{' {
			return "user_data"
		}
	}
	return ""
}

func (a *API) endMatch(w http.ResponseWriter, r *http.Request, serverID string) {
	var body matchEndRequest
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMatchEndBody))
	if err != nil || json.Unmarshal(raw, &body) != nil {
		writeError(w, http.StatusBadRequest, "INVALID_PAYLOAD", "request body is not valid", nil)
		return
	}
	if field := body.invalidField(); field != "" {
		writeError(w, http.StatusBadRequest, "INVALID_PAYLOAD", field+" is missing or invalid", map[string]any{"field": field})
		return
	}
	match, owned, err := a.redis.EndMatch(r.Context(), body.MatchID, serverID)
	if err != nil {
		a.internalError(w, r, "end match", err)
		return
	}
	if !owned {
		writeError(w, http.StatusForbidden, "MATCH_SERVER_MISMATCH", "match belongs to another server", nil)
		return
	}
	a.saveUserData(r.Context(), match, body)
	w.WriteHeader(http.StatusNoContent)
}

// saveUserData ghi user_data của người chơi trong trận. Ghi lỗi thì bỏ và ghi log,
// không trả lỗi cho Game Server.
func (a *API) saveUserData(ctx context.Context, match redisstore.ActiveMatch, body matchEndRequest) {
	// Versions rỗng khi không xác thực hoặc trận đã được báo kết thúc trước đó.
	if len(match.Versions) == 0 || len(body.UserIDs) == 0 {
		return
	}
	if a.userData == nil {
		a.logger.Warn("user data is not saved because authentication is disabled", "match_id", body.MatchID)
		return
	}
	updates := make([]auth.UserDataUpdate, 0, len(body.UserIDs))
	for i, id := range body.UserIDs {
		version, ok := match.Versions[id]
		if !ok {
			a.logger.Warn("user data of a player outside the match is ignored", "match_id", body.MatchID, "user_id", id)
			continue
		}
		updates = append(updates, auth.UserDataUpdate{UserID: id, UserData: body.UserData[i], Version: version})
	}
	if len(updates) == 0 {
		return
	}
	// Game Server ngắt kết nối thì vẫn ghi tiếp vì trận đã được đánh dấu kết thúc.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveUserDataTimeout)
	defer cancel()
	failed := make(map[string]int)
	saved := 0
	for i, err := range a.userData.SaveUserData(ctx, match.GameCode, updates) {
		if err == nil {
			saved++
			continue
		}
		code := auth.ErrorCode(err)
		failed[code]++
		a.logger.Warn("save user data failed", "match_id", body.MatchID, "user_id", updates[i].UserID, "error_code", code)
	}
	a.logger.Info("match user data saved", "match_id", body.MatchID, "saved", saved, "failed", failed)
}

func (a *API) updateRegistration(w http.ResponseWriter, r *http.Request, status string) {
	if a.registrationRateLimited(w, r) {
		return
	}
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || !credentialPattern.MatchString(token) {
		writeError(w, http.StatusUnauthorized, "SERVER_SECRET_INVALID", "invalid server credential", nil)
		return
	}
	ctx := r.Context()
	var id string
	var err error
	if status == "deregister" {
		id, err = a.repo.DeregisterGameServer(ctx, token)
	} else {
		var saved *postgres.GameServer
		saved, err = a.repo.SetRegisteredServerStatus(ctx, token, status == "online")
		if err == nil {
			id = saved.ServerID
		}
	}
	if errors.Is(err, postgres.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "SERVER_SECRET_INVALID", "invalid server credential", nil)
		return
	}
	if err != nil {
		a.internalError(w, r, "update registered server status", err)
		return
	}
	if status == "deregister" {
		if err := a.redis.DeleteServerState(ctx, id); err != nil {
			a.internalError(w, r, "delete server state", err)
			return
		}
	} else if status == "online" {
		if err := a.redis.ClearCooldown(ctx, id); err != nil {
			a.internalError(w, r, "clear cooldown", err)
			return
		}
	}
	if err := a.syncServers(ctx, id); err != nil {
		a.internalError(w, r, "sync server cache", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
