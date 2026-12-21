package adminapi

import (
	"bytes"
	"context"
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

type gameServerResponse struct {
	ServerID            string          `json:"server_id"`
	GameID              string          `json:"game_id"`
	Region              string          `json:"region"`
	Source              string          `json:"source"`
	HealthURL           string          `json:"health_url"`
	AcceptURL           string          `json:"accept_url"`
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
		HealthURL:         s.HealthURL,
		AcceptURL:         s.AcceptURL,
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
	Region    string
	HealthURL string
	AcceptURL string
	Metadata  json.RawMessage
}

// applyServerFields đọc và kiểm tra các trường thông tin máy chủ có trong body.
// required=true yêu cầu health_url và accept_url.
// client_host, client_port và max_rooms nếu có trong body được bỏ qua.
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
	if raw, present := obj["region"]; !present || isNull(raw) || string(bytes.TrimSpace(raw)) == `""` {
		if required && f.Region == "" {
			f.Region = defaultRegion
		}
	} else if !checkString("region", &f.Region, false, regionPattern.MatchString, "region must match ^[a-z0-9][a-z0-9-]{0,63}$") {
		return false
	}
	if !checkString("health_url", &f.HealthURL, required, func(s string) bool {
		_, err := servers.ValidateHealthURL(s)
		return err == nil
	}, "health_url must be a full http:// or https:// URL ending with /internal/health, without userinfo, query or fragment") {
		return false
	}
	if !checkString("accept_url", &f.AcceptURL, required, func(s string) bool {
		_, err := servers.ValidateAcceptURL(s)
		return err == nil
	}, "accept_url must be a full http:// or https:// URL ending with /internal/rooms/accept, without userinfo, query or fragment") {
		return false
	}
	f.HealthURL = strings.TrimSpace(f.HealthURL)
	f.AcceptURL = strings.TrimSpace(f.AcceptURL)
	if raw, present := obj["metadata"]; present && !isNull(raw) {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
			return fail("metadata", "metadata must be a JSON object")
		}
		f.Metadata = json.RawMessage(trimmed)
	}
	return true
}

func writeAPIURLConflict(w http.ResponseWriter, field string) {
	writeError(w, http.StatusConflict, "CONFLICT", field+" is already used by another server", map[string]string{"field": field})
}

// writeAPIURLConflictFromError ghi 409 nếu err là vi phạm unique index của health_url hoặc accept_url.
func writeAPIURLConflictFromError(w http.ResponseWriter, err error) bool {
	field, ok := postgres.APIURLConflictField(err)
	if ok {
		writeAPIURLConflict(w, field)
	}
	return ok
}

// apiURLTaken kiểm tra health_url và accept_url đã thuộc một máy chủ khác excludeServerID hay chưa.
// Trả true khi đã ghi phản hồi lỗi.
func (a *API) apiURLTaken(w http.ResponseWriter, r *http.Request, healthURL, acceptURL, excludeServerID string) bool {
	for _, item := range []struct{ field, value string }{
		{"health_url", healthURL},
		{"accept_url", acceptURL},
	} {
		_, err := a.repo.FindGameServerByAPIURL(r.Context(), item.field, item.value, excludeServerID)
		if err == nil {
			writeAPIURLConflict(w, item.field)
			return true
		}
		if !errors.Is(err, postgres.ErrNotFound) {
			a.internalError(w, r, "check "+item.field+" uniqueness", err)
			return true
		}
	}
	return false
}

// checkAPIURLCIDRs kiểm tra host của hai URL thuộc CIDR cho phép.
func (a *API) checkAPIURLCIDRs(w http.ResponseWriter, r *http.Request, healthURL, acceptURL, invalidCode string) bool {
	for _, item := range []struct{ field, value, path string }{
		{"health_url", healthURL, servers.HealthPath},
		{"accept_url", acceptURL, servers.AcceptPath},
	} {
		if err := servers.CheckAPIURL(r.Context(), item.field, item.value, item.path, a.cfg.RegistrationAllowedControlCIDRs); err != nil {
			if invalidCode == "INVALID_PAYLOAD" {
				writeError(w, http.StatusBadRequest, "INVALID_PAYLOAD", err.Error(), map[string]string{"field": item.field})
			} else {
				validationError(w, item.field, err.Error())
			}
			return false
		}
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
	if _, present := obj["server_id"]; present {
		validationError(w, "server_id", "server_id is generated by the server and must not be provided")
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
	if !a.checkAPIURLCIDRs(w, r, fields.HealthURL, fields.AcceptURL, "VALIDATION_ERROR") {
		return
	}
	if a.apiURLTaken(w, r, fields.HealthURL, fields.AcceptURL, "") {
		return
	}

	var created *postgres.GameServer
	for attempt := 0; attempt < 5; attempt++ {
		serverID, genErr := ids.NewServerID()
		if genErr != nil {
			a.internalError(w, r, "generate server_id", genErr)
			return
		}
		var err error
		created, err = a.repo.CreateGameServer(ctx, postgres.GameServer{
			ServerID:  serverID,
			GameID:    gameID,
			Region:    fields.Region,
			Source:    "manual",
			HealthURL: fields.HealthURL,
			AcceptURL: fields.AcceptURL,
			Status:    status,
			Metadata:  fields.Metadata,
		})
		if err == nil {
			break
		}
		if writeAPIURLConflictFromError(w, err) {
			return
		}
		if postgres.IsPrimaryKeyConflict(err, "game_servers") {
			created = nil
			continue
		}
		if errors.Is(err, postgres.ErrConflict) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "game not found", nil)
			return
		}
		a.internalError(w, r, "create server", err)
		return
	}
	if created == nil {
		a.internalError(w, r, "create server", errors.New("could not generate a unique server_id"))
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
		Region:    current.Region,
		HealthURL: current.HealthURL,
		AcceptURL: current.AcceptURL,
		Metadata:  current.Metadata,
	}
	if !applyServerFields(w, obj, &fields, false, "VALIDATION_ERROR", a.cfg.DefaultRegion) {
		return
	}
	updated.Region = fields.Region
	updated.HealthURL = fields.HealthURL
	updated.AcceptURL = fields.AcceptURL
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
	_, healthChanged := obj["health_url"]
	_, acceptChanged := obj["accept_url"]
	if healthChanged || acceptChanged {
		if !a.checkAPIURLCIDRs(w, r, updated.HealthURL, updated.AcceptURL, "VALIDATION_ERROR") {
			return
		}
		if a.apiURLTaken(w, r, updated.HealthURL, updated.AcceptURL, current.ServerID) {
			return
		}
	}
	saved, err := a.repo.UpdateGameServer(ctx, updated)
	if err != nil {
		if writeAPIURLConflictFromError(w, err) {
			return
		}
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
	health := a.health.Check(ctx, current.HealthURL)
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
		if current.Status == "offline" {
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
