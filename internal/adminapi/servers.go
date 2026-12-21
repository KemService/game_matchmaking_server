package adminapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/servers"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

type gameServerResponse struct {
	ServerID            string          `json:"server_id"`
	GameID              string          `json:"game_id"`
	Region              string          `json:"region"`
	Source              string          `json:"source"`
	ClientHost          string          `json:"client_host"`
	ClientPort          int             `json:"client_port"`
	ControlURL          string          `json:"control_url"`
	MaxRooms            int             `json:"max_rooms"`
	Status              string          `json:"status"`
	Metadata            json.RawMessage `json:"metadata"`
	RegistrationKeyID   *string         `json:"registration_key_id"`
	InCooldown          bool            `json:"in_cooldown"`
	CooldownUntil       *string         `json:"cooldown_until"`
	ConsecutiveFailures int64           `json:"consecutive_failures"`
	LastHealth          json.RawMessage `json:"last_health"`
	LastRegisteredAt    *string         `json:"last_registered_at"`
	CreatedAt           string          `json:"created_at"`
	UpdatedAt           string          `json:"updated_at"`
}

func (a *API) toGameServer(ctx context.Context, s postgres.GameServer) (gameServerResponse, error) {
	metadata := s.Metadata
	if len(metadata) == 0 {
		metadata = json.RawMessage(`{}`)
	}
	out := gameServerResponse{
		ServerID:          s.ServerID,
		GameID:            s.GameID,
		Region:            s.Region,
		Source:            s.Source,
		ClientHost:        s.ClientHost,
		ClientPort:        s.ClientPort,
		ControlURL:        s.ControlURL,
		MaxRooms:          s.MaxRooms,
		Status:            s.Status,
		Metadata:          metadata,
		RegistrationKeyID: s.RegistrationKeyID,
		LastHealth:        json.RawMessage(`null`),
		LastRegisteredAt:  formatTimePtr(s.LastRegisteredAt),
		CreatedAt:         formatTime(s.CreatedAt),
		UpdatedAt:         formatTime(s.UpdatedAt),
	}
	_, remaining, active, err := a.redis.Cooldown(ctx, s.ServerID)
	if err != nil {
		return out, err
	}
	if active {
		out.InCooldown = true
		until := formatTime(time.Now().Add(remaining))
		out.CooldownUntil = &until
	}
	failures, err := a.redis.Failures(ctx, s.ServerID)
	if err != nil {
		return out, err
	}
	out.ConsecutiveFailures = failures
	health, err := a.redis.GetServerHealth(ctx, s.ServerID)
	if err != nil && !errors.Is(err, redisstore.ErrNotFound) {
		return out, err
	}
	if err == nil && json.Valid(health) {
		out.LastHealth = health
	}
	return out, nil
}

// validStatusTransition kiểm tra chuyển trạng thái bằng PATCH theo DESIGN.md mục 7.5.
func validStatusTransition(from, to string) bool {
	if to == "pending" || to == "offline" {
		return false
	}
	if to != "enabled" && to != "draining" && to != "disabled" {
		return false
	}
	if from == to {
		return from != "pending" && from != "offline"
	}
	switch from {
	case "enabled", "draining", "disabled":
		return true
	case "offline":
		return to == "enabled"
	default:
		// pending chỉ chuyển sang enabled qua approve.
		return false
	}
}

type serverFields struct {
	Region     string
	ClientHost string
	ClientPort int
	ControlURL string
	MaxRooms   int
	Metadata   json.RawMessage
}

func readIntField(raw json.RawMessage) (int, bool) {
	var n json.Number
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return 0, false
	}
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	if err != nil || i > 1<<31-1 || i < -(1<<31) {
		return 0, false
	}
	return int(i), true
}

// applyServerFields đọc và kiểm tra các trường thông tin máy chủ có trong body.
// required=true yêu cầu client_host, client_port, control_url và max_rooms.
func applyServerFields(w http.ResponseWriter, obj map[string]json.RawMessage, f *serverFields, required bool, invalidCode string, defaultRegion string) bool {
	fail := func(field, msg string) bool {
		if invalidCode == "INVALID_PAYLOAD" {
			writeError(w, http.StatusBadRequest, "INVALID_PAYLOAD", msg, map[string]string{"field": field})
		} else {
			validationError(w, field, msg)
		}
		return false
	}
	checkString := func(name string, dst *string, must bool, valid func(string) bool, msg string) bool {
		raw, present := obj[name]
		if !present || isNull(raw) {
			if must {
				return fail(name, name+" is required")
			}
			return true
		}
		s, _, ok := readStringField(obj, name)
		if !ok || !valid(s) {
			return fail(name, msg)
		}
		*dst = s
		return true
	}
	checkInt := func(name string, dst *int, must bool, valid func(int) bool, msg string) bool {
		raw, present := obj[name]
		if !present || isNull(raw) {
			if must {
				return fail(name, name+" is required")
			}
			return true
		}
		n, ok := readIntField(raw)
		if !ok || !valid(n) {
			return fail(name, msg)
		}
		*dst = n
		return true
	}

	if raw, present := obj["region"]; !present || isNull(raw) || string(bytes.TrimSpace(raw)) == `""` {
		if required && f.Region == "" {
			f.Region = defaultRegion
		}
	} else if !checkString("region", &f.Region, false, regionPattern.MatchString, "region must match ^[a-z0-9][a-z0-9-]{0,63}$") {
		return false
	}
	if !checkString("client_host", &f.ClientHost, required, func(s string) bool {
		n := runeLen(s)
		return n >= 1 && n <= 255
	}, "client_host length must be between 1 and 255") {
		return false
	}
	if !checkInt("client_port", &f.ClientPort, required, func(n int) bool { return n >= 1 && n <= 65535 }, "client_port must be between 1 and 65535") {
		return false
	}
	if !checkString("control_url", &f.ControlURL, required, func(s string) bool {
		_, err := servers.ValidateControlURL(s)
		return err == nil
	}, "control_url must be http:// or https:// without userinfo, query, fragment or path") {
		return false
	}
	if !checkInt("max_rooms", &f.MaxRooms, required, func(n int) bool { return n >= 1 }, "max_rooms must be >= 1") {
		return false
	}
	if raw, present := obj["metadata"]; present && !isNull(raw) {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
			return fail("metadata", "metadata must be a JSON object")
		}
		f.Metadata = json.RawMessage(trimmed)
	}
	return true
}

func (a *API) handleListServers(w http.ResponseWriter, r *http.Request) {
	page, pageNum, pageSize, ok := parsePage(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	status := q.Get("status")
	switch status {
	case "", "enabled", "draining", "disabled", "pending", "offline":
	default:
		validationError(w, "status", "status is invalid")
		return
	}
	source := q.Get("source")
	if source != "" && source != "manual" && source != "auto" {
		validationError(w, "source", "source must be manual or auto")
		return
	}
	items, total, err := a.repo.ListGameServers(r.Context(), postgres.ServerFilter{
		GameID: q.Get("game_id"),
		Region: q.Get("region"),
		Status: status,
		Source: source,
		Page:   page,
	})
	if err != nil {
		a.internalError(w, r, "list servers", err)
		return
	}
	out := make([]gameServerResponse, 0, len(items))
	for _, s := range items {
		resp, err := a.toGameServer(r.Context(), s)
		if err != nil {
			a.internalError(w, r, "load server redis state", err)
			return
		}
		out = append(out, resp)
	}
	writeJSON(w, http.StatusOK, listResponse{Items: out, Page: pageNum, PageSize: pageSize, Total: total})
}

func (a *API) loadServer(w http.ResponseWriter, r *http.Request, serverID, notFoundCode string) (*postgres.GameServer, bool) {
	if !serverIDPattern.MatchString(serverID) {
		writeError(w, http.StatusNotFound, notFoundCode, "server not found", nil)
		return nil, false
	}
	s, err := a.repo.GetGameServer(r.Context(), serverID)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			writeError(w, http.StatusNotFound, notFoundCode, "server not found", nil)
			return nil, false
		}
		a.internalError(w, r, "get server", err)
		return nil, false
	}
	return s, true
}

func (a *API) writeServer(w http.ResponseWriter, r *http.Request, status int, s *postgres.GameServer) {
	resp, err := a.toGameServer(r.Context(), *s)
	if err != nil {
		a.internalError(w, r, "load server redis state", err)
		return
	}
	writeJSON(w, status, resp)
}

func (a *API) handleGetServer(w http.ResponseWriter, r *http.Request) {
	s, ok := a.loadServer(w, r, r.PathValue("server_id"), "NOT_FOUND")
	if !ok {
		return
	}
	a.writeServer(w, r, http.StatusOK, s)
}

func (a *API) handleCreateServer(w http.ResponseWriter, r *http.Request) {
	obj, ok := decodeObject(w, r, "INVALID_JSON")
	if !ok {
		return
	}
	serverID, present, valid := readStringField(obj, "server_id")
	if !present || isNull(obj["server_id"]) || !valid || !serverIDPattern.MatchString(serverID) {
		validationError(w, "server_id", "server_id must match ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$")
		return
	}
	gameID, present, valid := readStringField(obj, "game_id")
	if !present || isNull(obj["game_id"]) || !valid || !gameIDPattern.MatchString(gameID) {
		validationError(w, "game_id", "game_id must match ^[a-z0-9][a-z0-9_-]{1,63}$")
		return
	}
	fields := serverFields{Metadata: json.RawMessage(`{}`)}
	if !applyServerFields(w, obj, &fields, true, "VALIDATION_ERROR", a.cfg.DefaultRegion) {
		return
	}
	status := "enabled"
	if raw, present := obj["status"]; present && !isNull(raw) {
		s, _, ok := readStringField(obj, "status")
		if !ok || (s != "enabled" && s != "disabled") {
			validationError(w, "status", "status must be enabled or disabled")
			return
		}
		status = s
	}

	ctx := r.Context()
	if _, err := a.repo.GetGame(ctx, gameID); err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "game not found", nil)
			return
		}
		a.internalError(w, r, "get game", err)
		return
	}
	if err := servers.CheckControlURL(ctx, fields.ControlURL, a.cfg.RegistrationAllowedControlCIDRs); err != nil {
		validationError(w, "control_url", err.Error())
		return
	}
	created, err := a.repo.CreateGameServer(ctx, postgres.GameServer{
		ServerID:   serverID,
		GameID:     gameID,
		Region:     fields.Region,
		Source:     "manual",
		ClientHost: fields.ClientHost,
		ClientPort: fields.ClientPort,
		ControlURL: fields.ControlURL,
		MaxRooms:   fields.MaxRooms,
		Status:     status,
		Metadata:   fields.Metadata,
	})
	if err != nil {
		if errors.Is(err, postgres.ErrConflict) {
			writeError(w, http.StatusConflict, "CONFLICT", "server_id already exists or game does not exist", map[string]string{"field": "server_id"})
			return
		}
		a.internalError(w, r, "create server", err)
		return
	}
	if err := a.syncServers(ctx, created.ServerID); err != nil {
		a.internalError(w, r, "sync server cache", err)
		return
	}
	resp, err := a.toGameServer(ctx, *created)
	if err != nil {
		a.internalError(w, r, "load server redis state", err)
		return
	}
	a.audit(ctx, adminAudit(r, "server.create", "server", created.ServerID, map[string]any{"after": resp}))
	writeJSON(w, http.StatusCreated, resp)
}

func (a *API) handlePatchServer(w http.ResponseWriter, r *http.Request) {
	current, ok := a.loadServer(w, r, r.PathValue("server_id"), "NOT_FOUND")
	if !ok {
		return
	}
	obj, ok := decodeObject(w, r, "INVALID_JSON")
	if !ok {
		return
	}
	if len(obj) == 0 {
		validationError(w, "body", "at least one field is required")
		return
	}
	for _, name := range []string{"game_id", "source"} {
		if raw, present := obj[name]; present {
			value, _, ok := readStringField(obj, name)
			currentValue := current.GameID
			if name == "source" {
				currentValue = current.Source
			}
			if isNull(raw) || !ok || value != currentValue {
				validationError(w, name, name+" cannot be changed")
				return
			}
		}
	}
	if raw, present := obj["server_id"]; present {
		value, _, ok := readStringField(obj, "server_id")
		if isNull(raw) || !ok || value != current.ServerID {
			validationError(w, "server_id", "server_id cannot be changed")
			return
		}
	}

	updated := *current
	fields := serverFields{
		Region:     current.Region,
		ClientHost: current.ClientHost,
		ClientPort: current.ClientPort,
		ControlURL: current.ControlURL,
		MaxRooms:   current.MaxRooms,
		Metadata:   current.Metadata,
	}
	if !applyServerFields(w, obj, &fields, false, "VALIDATION_ERROR", a.cfg.DefaultRegion) {
		return
	}
	updated.Region = fields.Region
	updated.ClientHost = fields.ClientHost
	updated.ClientPort = fields.ClientPort
	updated.ControlURL = fields.ControlURL
	updated.MaxRooms = fields.MaxRooms
	updated.Metadata = fields.Metadata

	if raw, present := obj["status"]; present {
		status, _, ok := readStringField(obj, "status")
		if isNull(raw) || !ok {
			validationError(w, "status", "status must be a string")
			return
		}
		switch status {
		case "enabled", "draining", "disabled", "pending", "offline":
		default:
			validationError(w, "status", "status must be enabled, draining or disabled")
			return
		}
		if !validStatusTransition(current.Status, status) {
			writeError(w, http.StatusConflict, "INVALID_STATUS_TRANSITION",
				"cannot change server status from "+current.Status+" to "+status, nil)
			return
		}
		updated.Status = status
	}

	ctx := r.Context()
	if _, changed := obj["control_url"]; changed {
		if err := servers.CheckControlURL(ctx, updated.ControlURL, a.cfg.RegistrationAllowedControlCIDRs); err != nil {
			validationError(w, "control_url", err.Error())
			return
		}
	}
	saved, err := a.repo.UpdateGameServer(ctx, updated)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "server not found", nil)
			return
		}
		a.internalError(w, r, "update server", err)
		return
	}
	if err := a.syncServers(ctx, saved.ServerID); err != nil {
		a.internalError(w, r, "sync server cache", err)
		return
	}
	beforeResp, err := a.toGameServer(ctx, *current)
	if err != nil {
		a.internalError(w, r, "load server redis state", err)
		return
	}
	afterResp, err := a.toGameServer(ctx, *saved)
	if err != nil {
		a.internalError(w, r, "load server redis state", err)
		return
	}
	a.audit(ctx, adminAudit(r, "server.update", "server", saved.ServerID, map[string]any{
		"before": beforeResp,
		"after":  afterResp,
	}))
	writeJSON(w, http.StatusOK, afterResp)
}

func (a *API) handleApproveServer(w http.ResponseWriter, r *http.Request) {
	current, ok := a.loadServer(w, r, r.PathValue("server_id"), "NOT_FOUND")
	if !ok {
		return
	}
	if current.Status != "pending" {
		writeError(w, http.StatusConflict, "INVALID_STATUS_TRANSITION", "only pending servers can be approved", nil)
		return
	}
	ctx := r.Context()
	saved, err := a.repo.UpdateGameServerStatus(ctx, current.ServerID, "enabled")
	if err != nil {
		a.internalError(w, r, "approve server", err)
		return
	}
	if err := a.syncServers(ctx, saved.ServerID); err != nil {
		a.internalError(w, r, "sync server cache", err)
		return
	}
	a.audit(ctx, adminAudit(r, "server.approve", "server", saved.ServerID, map[string]any{
		"before": map[string]string{"status": current.Status},
		"after":  map[string]string{"status": saved.Status},
	}))
	a.writeServer(w, r, http.StatusOK, saved)
}

func (a *API) handlePingServer(w http.ResponseWriter, r *http.Request) {
	current, ok := a.loadServer(w, r, r.PathValue("server_id"), "NOT_FOUND")
	if !ok {
		return
	}
	ctx := r.Context()
	health := a.health.Check(ctx, current.ControlURL, current.ServerID, current.GameID)
	data, err := json.Marshal(health)
	if err != nil {
		a.internalError(w, r, "encode health result", err)
		return
	}
	if err := a.redis.SetServerHealth(ctx, current.ServerID, data); err != nil {
		a.internalError(w, r, "save health result", err)
		return
	}
	saved := current
	if health.OK {
		if err := a.redis.ClearCooldown(ctx, current.ServerID); err != nil {
			a.internalError(w, r, "clear cooldown", err)
			return
		}
		if err := a.redis.ResetFailures(ctx, current.ServerID); err != nil {
			a.internalError(w, r, "reset failures", err)
			return
		}
		if current.Source == "auto" && current.Status == "offline" {
			saved, err = a.repo.UpdateGameServerStatus(ctx, current.ServerID, "enabled")
			if err != nil {
				a.internalError(w, r, "enable offline server", err)
				return
			}
			if err := a.syncServers(ctx, saved.ServerID); err != nil {
				a.internalError(w, r, "sync server cache", err)
				return
			}
		}
	}
	resp, err := a.toGameServer(ctx, *saved)
	if err != nil {
		a.internalError(w, r, "load server redis state", err)
		return
	}
	a.audit(ctx, adminAudit(r, "server.ping", "server", current.ServerID, map[string]any{
		"health": health,
		"before": map[string]string{"status": current.Status},
		"after":  map[string]string{"status": saved.Status},
	}))
	writeJSON(w, http.StatusOK, map[string]any{"server": resp, "health": health})
}

func (a *API) handleDeleteServer(w http.ResponseWriter, r *http.Request) {
	current, ok := a.loadServer(w, r, r.PathValue("server_id"), "NOT_FOUND")
	if !ok {
		return
	}
	ctx := r.Context()
	if err := a.repo.DeleteGameServer(ctx, current.ServerID); err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "server not found", nil)
			return
		}
		a.internalError(w, r, "delete server", err)
		return
	}
	if err := a.redis.DeleteServerState(ctx, current.ServerID); err != nil {
		a.internalError(w, r, "delete server redis state", err)
		return
	}
	if err := a.syncServers(ctx, current.ServerID); err != nil {
		a.internalError(w, r, "sync server cache", err)
		return
	}
	beforeResp, err := a.toGameServer(ctx, *current)
	if err == nil {
		a.audit(ctx, adminAudit(r, "server.delete", "server", current.ServerID, map[string]any{"before": beforeResp}))
	} else {
		a.audit(ctx, adminAudit(r, "server.delete", "server", current.ServerID, nil))
	}
	w.WriteHeader(http.StatusNoContent)
}
