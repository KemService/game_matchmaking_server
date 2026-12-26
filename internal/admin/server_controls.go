package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/KemNetServices/game_matchmaking_server/internal/httpx"
	"github.com/KemNetServices/game_matchmaking_server/internal/servers"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
)

func (a *API) handleLifecycle(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, ok := a.loadServer(w, r, r.PathValue("server_id"), "NOT_FOUND")
		if !ok {
			return
		}
		if (action == "start" && s.IsOnline) || (action != "start" && !s.IsOnline) {
			writeError(w, 409, "INVALID_STATUS_TRANSITION", "command unavailable in current server state", nil)
			return
		}
		endpoint := map[string]string{"start": s.StartURL, "stop": s.StopURL, "reset": s.ResetURL}[action]
		if endpoint == "" {
			writeError(w, 409, "LIFECYCLE_UNAVAILABLE", action+"_url is not configured", nil)
			return
		}
		if action != "start" {
			h := a.health.WithSecret(s.ServerSecret).Check(r.Context(), s.HealthURL)
			if h.Unresponsive {
				if err := a.setUnresponsive(r.Context(), s, true); err != nil {
					a.internalError(w, r, "save server responsiveness", err)
					return
				}
			}
			m := h.Metrics
			if !h.OK || m == nil || m.ActiveMatches == nil || m.PlayerCount == nil || m.BotCount == nil {
				writeError(w, 502, "HEALTH_UNAVAILABLE", "Could not verify match, player and bot counts. The command was blocked.", nil)
				return
			}
			if *m.ActiveMatches > 0 || *m.PlayerCount > 0 || *m.BotCount > 0 {
				counts := fmt.Sprintf("%d-%d-%d", *m.ActiveMatches, *m.PlayerCount, *m.BotCount)
				if r.URL.Query().Get("confirmed") != counts {
					writeError(w, 409, "SERVER_BUSY", "The server is still in use", map[string]any{"active_matches": *m.ActiveMatches, "player_count": *m.PlayerCount, "bot_count": *m.BotCount, "confirmation": counts})
					return
				}
			}
		}
		err := a.health.WithSecret(s.ServerSecret).Lifecycle(r.Context(), endpoint, s.ServerID, action)
		if errors.Is(err, servers.ErrUnresponsive) {
			if stateErr := a.setUnresponsive(r.Context(), s, true); stateErr != nil {
				a.internalError(w, r, "save server responsiveness", stateErr)
				return
			}
		}
		a.audit(r.Context(), adminAudit(r, "server."+action, "server", s.ServerID, map[string]any{"acknowledged": err == nil}))
		if errors.Is(err, context.DeadlineExceeded) {
			writeError(w, 504, "LIFECYCLE_TIMEOUT", "game server command timed out", nil)
			return
		}
		if err != nil {
			writeError(w, 502, "LIFECYCLE_FAILED", "game server did not acknowledge command", nil)
			return
		}
		if action != "start" {
			if err := a.repo.FinishStop(r.Context(), s); err != nil {
				a.internalError(w, r, "finish stop", err)
				return
			}
			if err := a.syncServers(r.Context(), s.ServerID); err != nil {
				a.internalError(w, r, "sync servers", err)
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (a *API) handleAdmission(paused bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("server_id")
		if !serverIDPattern.MatchString(id) {
			validationError(w, "server_id", "invalid server_id")
			return
		}
		ctx := r.Context()
		secret, err := a.repo.ServerSecret(ctx, id)
		if errors.Is(err, postgres.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "server not found", nil)
			return
		}
		if err != nil {
			a.internalError(w, r, "load server credential", err)
			return
		}
		var remoteErr error
		var saved *postgres.GameServer
		if paused {
			saved, err = a.repo.PauseAdmission(ctx, id)
			if err == nil {
				a.audit(ctx, adminAudit(r, "server.drain", "server", id, map[string]any{"admission_paused": true}))
				err = a.syncServers(ctx, id)
			}
		}
		if err == nil {
			saved, err = a.repo.CompleteAdmission(ctx, id, paused, func(callCtx context.Context, endpoint string) error {
				remoteErr = a.health.WithSecret(secret).Admission(callCtx, endpoint, id, paused)
				return remoteErr
			})
		}
		if remoteErr != nil {
			if errors.Is(remoteErr, servers.ErrUnresponsive) && saved != nil {
				if err := a.setUnresponsive(ctx, saved, true); err != nil {
					a.internalError(w, r, "save server responsiveness", err)
					return
				}
			}
			if errors.Is(remoteErr, context.DeadlineExceeded) {
				writeError(w, 504, "ADMISSION_TIMEOUT", "The game server did not respond. New matches remain paused. Please try again.", nil)
			} else {
				writeError(w, 502, "ADMISSION_FAILED", "The game server did not acknowledge. New matches remain paused. Please try again.", nil)
			}
			return
		}
		if errors.Is(err, postgres.ErrNotFound) || errors.Is(err, postgres.ErrConflict) {
			if _, ok := a.loadServer(w, r, id, "NOT_FOUND"); ok {
				writeError(w, 409, "INVALID_STATUS_TRANSITION", "server state changed or unavailable", nil)
			}
			return
		}
		if err != nil {
			a.internalError(w, r, "change admission", err)
			return
		}
		if !paused {
			a.audit(ctx, adminAudit(r, "server.resume", "server", id, map[string]any{"admission_paused": false}))
			if err := a.syncServers(ctx, id); err != nil {
				a.internalError(w, r, "sync server cache", err)
				return
			}
		}
		a.writeServer(w, r, http.StatusOK, saved)
	}
}

// The game must expose only editable, non-sensitive fields. Reject known
// credential names even if a game accidentally includes them in nested data.
func safeConfig(data []byte) bool {
	var obj map[string]any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if !json.Valid(data) || dec.Decode(&obj) != nil || obj == nil {
		return false
	}
	return safeValue(obj, 0)
}

var configKeyNormalizer = strings.NewReplacer("_", "", "-", "", " ", "")

func safeValue(v any, depth int) bool {
	if depth > 64 {
		return false
	}
	switch x := v.(type) {
	case []any:
		for _, item := range x {
			if !safeValue(item, depth+1) {
				return false
			}
		}
	case map[string]any:
		for k, item := range x {
			name := strings.ToLower(configKeyNormalizer.Replace(k))
			for _, suffix := range []string{"secret", "password", "token", "registrationkey", "privatekey", "apikey", "cookie", "authorization"} {
				if strings.HasSuffix(name, suffix) {
					return false
				}
			}
			if !safeValue(item, depth+1) {
				return false
			}
		}
	}
	return true
}

type configUpdateResult struct {
	Config json.RawMessage `json:"config"`
}

func (a *API) handleServerConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s, ok := a.loadServer(w, r, r.PathValue("server_id"), "NOT_FOUND")
	if !ok {
		return
	}
	if !s.IsOnline {
		writeError(w, 409, "CONFIG_UNAVAILABLE", "configuration unavailable", nil)
		return
	}
	var body json.RawMessage
	if r.Method == http.MethodPatch {
		if !decodeJSON(w, r, &body, "INVALID_JSON") {
			return
		}
		if !safeConfig(body) {
			validationError(w, "config", "invalid configuration")
			return
		}
	}
	data, status, err := a.health.WithSecret(s.ServerSecret).Config(r.Context(), s.ConfigURL, r.Method, body, maxBodyBytes)
	if errors.Is(err, servers.ErrUnresponsive) {
		if stateErr := a.setUnresponsive(r.Context(), s, true); stateErr != nil {
			a.internalError(w, r, "save server responsiveness", stateErr)
			return
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		writeError(w, 504, "CONFIG_TIMEOUT", "configuration request timed out", nil)
		return
	}
	if status == 400 || status == 422 || status == 409 {
		writeError(w, status, "CONFIG_REJECTED", "game server rejected configuration", nil)
		return
	}
	var current json.RawMessage
	if err == nil && status == http.StatusOK {
		if reply, ok := httpx.DecodeServiceResponse(status, data); ok {
			current = reply.Data
		}
	}
	var result configUpdateResult
	if r.Method == http.MethodPatch {
		if err == nil && status == http.StatusOK {
			err = json.Unmarshal(current, &result)
		}
		current = result.Config
	}
	if err != nil || status != 200 || !safeConfig(current) {
		writeError(w, 502, "CONFIG_FAILED", "invalid or unavailable game server response", nil)
		return
	}
	if r.Method == http.MethodPatch {
		a.audit(r.Context(), adminAudit(r, "server.config.update", "server", s.ServerID, nil))
		writeJSON(w, http.StatusOK, result)
		return
	}
	writeJSON(w, http.StatusOK, current)
}
