package admin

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
	GameName            string          `json:"game_name"`
	ServerID            string          `json:"server_id"`
	GameID              string          `json:"game_id"`
	Region              string          `json:"region"`
	VerificationPending bool            `json:"verification_pending"`
	IsApproved          bool            `json:"is_approved"`
	HealthURL           string          `json:"health_url"`
	DrainURL            string          `json:"drain_url"`
	ResumeURL           string          `json:"resume_url"`
	ConfigURL           string          `json:"config_url"`
	StartURL            string          `json:"start_url"`
	StopURL             string          `json:"stop_url"`
	ResetURL            string          `json:"reset_url"`
	AdmissionPaused     bool            `json:"admission_paused"`
	AcceptURL           string          `json:"accept_url"`
	IsOnline            bool            `json:"is_online"`
	Unresponsive        bool            `json:"unresponsive"`
	UnresponsiveSince   *string         `json:"unresponsive_since"`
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
		GameName:            s.GameName,
		ServerID:            s.ServerID,
		GameID:              s.GameID,
		Region:              s.Region,
		VerificationPending: s.ServerSecret != "" && !s.Verified,
		IsApproved:          s.IsApproved,
		HealthURL:           s.HealthURL,
		AcceptURL:           s.AcceptURL,
		ConfigURL:           s.ConfigURL,
		StartURL:            s.StartURL,
		StopURL:             s.StopURL,
		ResetURL:            s.ResetURL,
		DrainURL:            s.DrainURL,
		ResumeURL:           s.ResumeURL,
		AdmissionPaused:     s.AdmissionPaused,
		IsOnline:            s.IsOnline,
		Unresponsive:        s.Unresponsive,
		UnresponsiveSince:   formatTimePtr(s.UnresponsiveSince),
		Metadata:            metadata,
		RegistrationKeyID:   s.RegistrationKeyID,
		LastHealth:          json.RawMessage(`null`),
		LastRegisteredAt:    formatTimePtr(s.LastRegisteredAt),
		CreatedAt:           formatTime(s.CreatedAt),
		UpdatedAt:           formatTime(s.UpdatedAt),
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

type serverFields struct {
	Region    string
	HealthURL string
	DrainURL  string
	ResumeURL string
	ConfigURL string
	StartURL  string
	StopURL   string
	ResetURL  string
	AcceptURL string
	Metadata  json.RawMessage
}

// applyServerFields đọc và kiểm tra các trường thông tin máy chủ có trong body.
// required=true yêu cầu đủ năm URL.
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
	for _, field := range []struct {
		name string
		dst  *string
	}{
		{"health_url", &f.HealthURL}, {"accept_url", &f.AcceptURL}, {"config_url", &f.ConfigURL},
		{"drain_url", &f.DrainURL}, {"resume_url", &f.ResumeURL},
	} {
		if _, ok := obj[field.name]; !ok && !required {
			continue
		}
		if !checkString(field.name, field.dst, true, func(s string) bool {
			_, err := servers.ValidateAPIURL(field.name, s)
			return err == nil
		}, "invalid "+field.name) {
			return false
		}
	}
	for _, field := range []struct {
		name string
		dst  *string
	}{
		{"start_url", &f.StartURL}, {"stop_url", &f.StopURL}, {"reset_url", &f.ResetURL},
	} {
		if !checkString(field.name, field.dst, false, func(s string) bool {
			if s == "" {
				return true
			}
			_, err := servers.ValidateAPIURL(field.name, s)
			return err == nil
		}, "invalid "+field.name) {
			return false
		}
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

// checkAPIURLCIDRs kiểm tra host của các URL thuộc CIDR cho phép.
func (a *API) checkAPIURLCIDRs(w http.ResponseWriter, r *http.Request, fields serverFields, invalidCode string) bool {
	if servers.NormalizeAPIURL(fields.DrainURL) == servers.NormalizeAPIURL(fields.ResumeURL) {
		writeError(w, 400, invalidCode, "drain_url and resume_url must differ", nil)
		return false
	}
	for _, item := range []struct{ field, value string }{
		{"health_url", fields.HealthURL},
		{"accept_url", fields.AcceptURL},
		{"config_url", fields.ConfigURL},
		{"start_url", fields.StartURL},
		{"stop_url", fields.StopURL},
		{"reset_url", fields.ResetURL},
		{"drain_url", fields.DrainURL},
		{"resume_url", fields.ResumeURL},
	} {
		if (item.field == "start_url" || item.field == "stop_url" || item.field == "reset_url") && item.value == "" {
			continue
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Duration(a.cfg.HealthcheckTimeoutMS)*time.Millisecond)
		err := servers.CheckAPIURL(ctx, item.field, item.value, a.cfg.RegistrationAllowedControlCIDRs)
		cancel()
		if err != nil {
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
	case "", "online", "offline", "verification_pending":
	default:
		validationError(w, "status", "status is invalid")
		return
	}
	unresponsive := q.Get("unresponsive")
	switch unresponsive {
	case "", "true", "false":
	default:
		validationError(w, "unresponsive", "unresponsive is invalid")
		return
	}
	items, total, err := a.repo.ListGameServers(r.Context(), postgres.ServerFilter{
		GameID:       q.Get("game_id"),
		Region:       q.Get("region"),
		Status:       status,
		Unresponsive: unresponsive,
		Page:         page,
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

func (a *API) handleApproveServer(w http.ResponseWriter, r *http.Request) {
	current, ok := a.loadServer(w, r, r.PathValue("server_id"), "NOT_FOUND")
	if !ok {
		return
	}
	obj, ok := decodeObject(w, r, "INVALID_PAYLOAD")
	if !ok {
		return
	}
	var approved *bool
	if json.Unmarshal(obj["is_approved"], &approved) != nil || approved == nil {
		validationError(w, "is_approved", "boolean required")
		return
	}
	ctx := r.Context()
	var saved *postgres.GameServer
	var err error
	if *approved {
		saved, err = a.approveRegistration(ctx, current.ServerID)
	} else {
		saved, err = a.repo.SetServerApproval(ctx, current.ServerID, *approved)
	}
	if errors.Is(err, errVerificationPending) {
		writeError(w, http.StatusBadGateway, "SERVER_VERIFICATION_PENDING", "game server verification is pending", nil)
		return
	}
	if err != nil {
		a.internalError(w, r, "approve server", err)
		return
	}
	if err := a.syncServers(ctx, saved.ServerID); err != nil {
		a.internalError(w, r, "sync server cache", err)
		return
	}
	a.audit(ctx, adminAudit(r, "server.approve", "server", saved.ServerID, map[string]any{
		"before": map[string]bool{"is_approved": current.IsApproved},
		"after":  map[string]bool{"is_approved": saved.IsApproved},
	}))
	a.writeServer(w, r, http.StatusOK, saved)
}

func (a *API) handlePingServer(w http.ResponseWriter, r *http.Request) {
	current, ok := a.loadServer(w, r, r.PathValue("server_id"), "NOT_FOUND")
	if !ok {
		return
	}
	ctx := r.Context()
	health := a.health.WithSecret(current.ServerSecret).Check(ctx, current.HealthURL)
	data, err := json.Marshal(health)
	if err != nil {
		a.internalError(w, r, "encode health result", err)
		return
	}
	if err := a.redis.SetServerHealth(ctx, current.ServerID, data); err != nil {
		a.internalError(w, r, "save health result", err)
		return
	}
	// Readers may ping, but only accounts with write access may change server state.
	canWrite := false
	if user := userFrom(ctx); user != nil {
		canWrite, _ = hasAccess(user, accessWrite)
	}
	saved := current
	if canWrite && (health.OK || health.Unresponsive) {
		if err := a.setUnresponsive(ctx, current, health.Unresponsive); err != nil {
			a.internalError(w, r, "save server responsiveness", err)
			return
		}
		saved, err = a.repo.GetGameServer(ctx, current.ServerID)
		if err != nil {
			a.internalError(w, r, "load server responsiveness", err)
			return
		}
	}
	if canWrite && health.OK {
		if err := a.redis.ClearCooldown(ctx, current.ServerID); err != nil {
			a.internalError(w, r, "clear cooldown", err)
			return
		}
		if err := a.redis.ResetFailures(ctx, current.ServerID); err != nil {
			a.internalError(w, r, "reset failures", err)
			return
		}
	}
	resp, err := a.toGameServer(ctx, *saved)
	if err != nil {
		a.internalError(w, r, "load server redis state", err)
		return
	}
	a.audit(ctx, adminAudit(r, "server.ping", "server", current.ServerID, map[string]any{
		"health": health,
		"before": map[string]bool{"is_online": current.IsOnline, "unresponsive": current.Unresponsive},
		"after":  map[string]bool{"is_online": saved.IsOnline, "unresponsive": saved.Unresponsive},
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

func (a *API) setUnresponsive(ctx context.Context, s *postgres.GameServer, value bool) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	changed, err := a.repo.SetServerUnresponsive(ctx, s, value)
	if err != nil || !changed {
		return err
	}
	return a.syncServers(ctx, s.ServerID)
}
