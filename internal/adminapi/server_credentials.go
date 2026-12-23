package adminapi

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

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
	saved, err := a.repo.VerifyServer(ctx, id, timeout, func(ctx context.Context, s *postgres.GameServer) error {
		if err := a.health.Verify(ctx, s.HealthURL, s.VerificationCode, s.ServerSecret); err != nil {
			return errVerificationPending
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := a.syncServers(ctx, id); err != nil {
		return nil, err
	}
	return saved, nil
}

func (a *API) handleDeregister(w http.ResponseWriter, r *http.Request) {
	a.setRegisteredServerStatus(w, r, "offline")
}

func (a *API) handleServerOnline(w http.ResponseWriter, r *http.Request) {
	a.setRegisteredServerStatus(w, r, "online")
}

func (a *API) setRegisteredServerStatus(w http.ResponseWriter, r *http.Request, status string) {
	if a.registrationRateLimited(w, r) {
		return
	}
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || !credentialPattern.MatchString(token) {
		writeError(w, http.StatusUnauthorized, "SERVER_SECRET_INVALID", "invalid server credential", nil)
		return
	}
	ctx := r.Context()
	saved, err := a.repo.SetRegisteredServerStatus(ctx, token, status)
	if errors.Is(err, postgres.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "SERVER_SECRET_INVALID", "invalid server credential", nil)
		return
	}
	if err != nil {
		a.internalError(w, r, "update registered server status", err)
		return
	}
	if status == "online" {
		if err := a.redis.ClearCooldown(ctx, saved.ServerID); err != nil {
			a.internalError(w, r, "clear cooldown", err)
			return
		}
		if err := a.redis.ResetFailures(ctx, saved.ServerID); err != nil {
			a.internalError(w, r, "reset failures", err)
			return
		}
	}
	if err := a.syncServers(ctx, saved.ServerID); err != nil {
		a.internalError(w, r, "sync server cache", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
