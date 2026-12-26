package admin

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/servers"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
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

func (a *API) endMatch(w http.ResponseWriter, r *http.Request, serverID string) {
	var body struct {
		MatchID string `json:"match_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil || body.MatchID == "" || len(body.MatchID) > 128 {
		writeError(w, http.StatusBadRequest, "INVALID_PAYLOAD", "match_id is required", map[string]any{"field": "match_id"})
		return
	}
	owned, err := a.redis.EndMatch(r.Context(), body.MatchID, serverID)
	if err != nil {
		a.internalError(w, r, "end match", err)
		return
	}
	if !owned {
		writeError(w, http.StatusForbidden, "MATCH_SERVER_MISMATCH", "match belongs to another server", nil)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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
		if err := a.redis.ResetFailures(ctx, id); err != nil {
			a.internalError(w, r, "reset failures", err)
			return
		}
	}
	if err := a.syncServers(ctx, id); err != nil {
		a.internalError(w, r, "sync server cache", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
