package adminapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/ids"
	"github.com/KemNetServices/game_matchmaking_server/internal/servers"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

func (a *API) registrationRateLimited(w http.ResponseWriter, r *http.Request) bool {
	_, allowed, err := a.redis.RateLimit(r.Context(),
		redisstore.KeyRateLimitRegisterIP(clientIP(r), time.Now().Unix()),
		a.cfg.RegistrationRateLimitIPPerMin)
	if err != nil {
		a.internalError(w, r, "registration rate limit", err)
		return true
	}
	if !allowed {
		writeError(w, http.StatusTooManyRequests, "RATE_LIMITED", "too many registration requests", nil)
		return true
	}
	return false
}

// registrationKey xác thực header Authorization: Bearer <Registration Key>.
func (a *API) registrationKey(w http.ResponseWriter, r *http.Request) (*postgres.RegistrationKey, bool) {
	header := strings.TrimSpace(r.Header.Get("Authorization"))
	scheme, token, found := strings.Cut(header, " ")
	token = strings.TrimSpace(token)
	if !found || !strings.EqualFold(scheme, "Bearer") || token == "" {
		writeError(w, http.StatusUnauthorized, "REGISTRATION_KEY_MISSING", "missing Authorization: Bearer registration key", nil)
		return nil, false
	}
	key, err := a.repo.GetRegistrationKeyByHash(r.Context(), ids.HashRegistrationKey(token))
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "REGISTRATION_KEY_INVALID", "registration key is invalid", nil)
			return nil, false
		}
		a.internalError(w, r, "lookup registration key", err)
		return nil, false
	}
	if key.RevokedAt != nil {
		writeError(w, http.StatusUnauthorized, "REGISTRATION_KEY_REVOKED", "registration key has been revoked", nil)
		return nil, false
	}
	return key, true
}

func scopeMismatch(w http.ResponseWriter) {
	writeError(w, http.StatusForbidden, "REGISTRATION_KEY_SCOPE_MISMATCH", "registration key is not valid for this game or region", nil)
}

type registerResponse struct {
	ServerID     string `json:"server_id"`
	GameID       string `json:"game_id"`
	Region       string `json:"region"`
	Source       string `json:"source"`
	Status       string `json:"status"`
	RegisteredAt string `json:"registered_at"`
}

func (a *API) handleRegister(w http.ResponseWriter, r *http.Request) {
	if a.registrationRateLimited(w, r) {
		return
	}
	key, ok := a.registrationKey(w, r)
	if !ok {
		return
	}
	obj, ok := decodeObject(w, r, "INVALID_PAYLOAD")
	if !ok {
		return
	}
	ctx := r.Context()

	gameID, _, _ := readStringField(obj, "game_id")
	region := a.cfg.DefaultRegion
	if raw, present := obj["region"]; present && !isNull(raw) {
		if v, _, valid := readStringField(obj, "region"); valid && v != "" {
			region = v
		}
	}

	// Phạm vi key được kiểm tra trước khi validate body.
	if gameID != "" && gameID != key.GameID {
		scopeMismatch(w)
		return
	}
	if key.Region != nil && *key.Region != region {
		scopeMismatch(w)
		return
	}

	payloadErr := func(field, msg string) {
		writeError(w, http.StatusBadRequest, "INVALID_PAYLOAD", msg, map[string]string{"field": field})
	}
	serverID, present, valid := readStringField(obj, "server_id")
	if !present || isNull(obj["server_id"]) || !valid || !serverIDPattern.MatchString(serverID) {
		payloadErr("server_id", "server_id must match ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$")
		return
	}
	if !present || isNull(obj["game_id"]) {
		payloadErr("game_id", "game_id is required")
		return
	}
	if _, _, valid := readStringField(obj, "game_id"); !valid || !gameIDPattern.MatchString(gameID) {
		payloadErr("game_id", "game_id must match ^[a-z0-9][a-z0-9_-]{1,63}$")
		return
	}
	if !regionPattern.MatchString(region) {
		payloadErr("region", "region must match ^[a-z0-9][a-z0-9-]{0,63}$")
		return
	}
	fields := serverFields{Region: region, Metadata: json.RawMessage(`{}`)}
	if !applyServerFields(w, obj, &fields, true, "INVALID_PAYLOAD", a.cfg.DefaultRegion) {
		return
	}
	if err := servers.CheckControlURL(ctx, fields.ControlURL, a.cfg.RegistrationAllowedControlCIDRs); err != nil {
		payloadErr("control_url", err.Error())
		return
	}

	if _, err := a.repo.GetGame(ctx, gameID); err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			writeError(w, http.StatusNotFound, "GAME_NOT_FOUND", "game not found", nil)
			return
		}
		a.internalError(w, r, "get game", err)
		return
	}

	existing, err := a.repo.GetGameServer(ctx, serverID)
	if err != nil && !errors.Is(err, postgres.ErrNotFound) {
		a.internalError(w, r, "get server", err)
		return
	}
	if existing != nil {
		if existing.Source == "manual" || existing.GameID != gameID {
			writeError(w, http.StatusConflict, "SERVER_ID_CONFLICT", "server_id is already used by another server", nil)
			return
		}
	}

	health := a.health.Check(ctx, fields.ControlURL, serverID, gameID)
	if !health.OK {
		reason := "health check failed"
		if health.Error != nil {
			reason = *health.Error
		}
		writeError(w, http.StatusUnprocessableEntity, "SERVER_HEALTHCHECK_FAILED", "server health check failed", map[string]string{"reason": reason})
		return
	}

	status := "pending"
	if key.AutoApprove {
		status = "enabled"
	}
	now := time.Now().UTC()
	keyID := key.ID
	record := postgres.GameServer{
		ServerID:          serverID,
		GameID:            gameID,
		Region:            fields.Region,
		Source:            "auto",
		ClientHost:        fields.ClientHost,
		ClientPort:        fields.ClientPort,
		ControlURL:        fields.ControlURL,
		MaxRooms:          fields.MaxRooms,
		Status:            status,
		Metadata:          fields.Metadata,
		RegistrationKeyID: &keyID,
		LastRegisteredAt:  &now,
	}

	var saved *postgres.GameServer
	httpStatus := http.StatusCreated
	var beforeStatus string
	if existing == nil {
		saved, err = a.repo.CreateGameServer(ctx, record)
		if err != nil {
			if errors.Is(err, postgres.ErrConflict) {
				writeError(w, http.StatusConflict, "SERVER_ID_CONFLICT", "server_id is already used by another server", nil)
				return
			}
			a.internalError(w, r, "create server", err)
			return
		}
	} else {
		httpStatus = http.StatusOK
		beforeStatus = existing.Status
		if existing.Status == "draining" || existing.Status == "disabled" {
			record.Status = existing.Status
		}
		saved, err = a.repo.UpdateGameServer(ctx, record)
		if err != nil {
			a.internalError(w, r, "update server", err)
			return
		}
	}

	if err := a.redis.ResetFailures(ctx, serverID); err != nil {
		a.internalError(w, r, "reset failures", err)
		return
	}
	healthData, err := json.Marshal(health)
	if err != nil {
		a.internalError(w, r, "encode health result", err)
		return
	}
	if err := a.redis.SetServerHealth(ctx, serverID, healthData); err != nil {
		a.internalError(w, r, "save health result", err)
		return
	}
	if err := a.syncServers(ctx, serverID); err != nil {
		a.internalError(w, r, "sync server cache", err)
		return
	}
	if err := a.repo.TouchRegistrationKey(ctx, key.ID, now); err != nil {
		a.logger.Warn("update registration key last_used_at failed", "error", err.Error())
	}

	diff := map[string]any{
		"after": map[string]any{
			"server_id":           saved.ServerID,
			"game_id":             saved.GameID,
			"region":              saved.Region,
			"status":              saved.Status,
			"registration_key_id": key.ID,
		},
	}
	if existing != nil {
		diff["before"] = map[string]any{"status": beforeStatus}
	}
	ip := clientIP(r)
	a.audit(ctx, postgres.AuditLog{
		ActorType:  "game_server",
		ActorName:  serverID,
		Action:     "server.auto_register",
		TargetType: "server",
		TargetID:   serverID,
		Diff:       marshalDiff(diff),
		IPAddress:  &ip,
	})

	registeredAt := now
	if saved.LastRegisteredAt != nil {
		registeredAt = *saved.LastRegisteredAt
	}
	writeJSON(w, httpStatus, registerResponse{
		ServerID:     saved.ServerID,
		GameID:       saved.GameID,
		Region:       saved.Region,
		Source:       saved.Source,
		Status:       saved.Status,
		RegisteredAt: formatTime(registeredAt),
	})
}

func (a *API) handleDeregister(w http.ResponseWriter, r *http.Request) {
	if a.registrationRateLimited(w, r) {
		return
	}
	key, ok := a.registrationKey(w, r)
	if !ok {
		return
	}
	obj, ok := decodeObject(w, r, "INVALID_PAYLOAD")
	if !ok {
		return
	}
	serverID, present, valid := readStringField(obj, "server_id")
	if !present || isNull(obj["server_id"]) || !valid || !serverIDPattern.MatchString(serverID) {
		writeError(w, http.StatusBadRequest, "INVALID_PAYLOAD", "server_id must match ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$", map[string]string{"field": "server_id"})
		return
	}
	ctx := r.Context()
	current, ok := a.loadServer(w, r, serverID, "SERVER_NOT_FOUND")
	if !ok {
		return
	}
	if current.GameID != key.GameID || (key.Region != nil && *key.Region != current.Region) {
		scopeMismatch(w)
		return
	}
	if current.Source == "manual" {
		writeError(w, http.StatusConflict, "SERVER_ID_CONFLICT", "manually registered servers cannot be deregistered", nil)
		return
	}

	saved := current
	if current.Status != "offline" {
		var err error
		saved, err = a.repo.UpdateGameServerStatus(ctx, serverID, "offline")
		if err != nil {
			a.internalError(w, r, "deregister server", err)
			return
		}
		if err := a.syncServers(ctx, serverID); err != nil {
			a.internalError(w, r, "sync server cache", err)
			return
		}
	}
	ip := clientIP(r)
	a.audit(ctx, postgres.AuditLog{
		ActorType:  "game_server",
		ActorName:  serverID,
		Action:     "server.deregister",
		TargetType: "server",
		TargetID:   serverID,
		Diff: marshalDiff(map[string]any{
			"before": map[string]string{"status": current.Status},
			"after":  map[string]string{"status": saved.Status},
		}),
		IPAddress: &ip,
	})
	writeJSON(w, http.StatusOK, map[string]string{"server_id": serverID, "status": "offline"})
}
