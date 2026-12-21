package adminapi

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/KemNetServices/game_matchmaking_server/internal/ids"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
)

type registrationKeyResponse struct {
	ID          string  `json:"id"`
	GameID      string  `json:"game_id"`
	Name        string  `json:"name"`
	Region      *string `json:"region"`
	KeyPrefix   string  `json:"key_prefix"`
	KeyLast4    string  `json:"key_last4"`
	AutoApprove bool    `json:"auto_approve"`
	CreatedBy   *string `json:"created_by"`
	CreatedAt   string  `json:"created_at"`
	LastUsedAt  *string `json:"last_used_at"`
	RevokedAt   *string `json:"revoked_at"`
}

type registrationKeyCreatedResponse struct {
	registrationKeyResponse
	Key string `json:"key"`
}

func toRegistrationKey(k postgres.RegistrationKey) registrationKeyResponse {
	return registrationKeyResponse{
		ID:          k.ID,
		GameID:      k.GameID,
		Name:        k.Name,
		Region:      k.Region,
		KeyPrefix:   k.KeyPrefix,
		KeyLast4:    k.KeyLast4,
		AutoApprove: k.AutoApprove,
		CreatedBy:   k.CreatedBy,
		CreatedAt:   formatTime(k.CreatedAt),
		LastUsedAt:  formatTimePtr(k.LastUsedAt),
		RevokedAt:   formatTimePtr(k.RevokedAt),
	}
}

func (a *API) handleListKeys(w http.ResponseWriter, r *http.Request) {
	gameID := r.PathValue("game_id")
	if _, ok := a.loadGame(w, r, gameID); !ok {
		return
	}
	keys, err := a.repo.ListRegistrationKeys(r.Context(), gameID)
	if err != nil {
		a.internalError(w, r, "list registration keys", err)
		return
	}
	items := make([]registrationKeyResponse, 0, len(keys))
	for _, k := range keys {
		items = append(items, toRegistrationKey(k))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *API) handleCreateKey(w http.ResponseWriter, r *http.Request) {
	gameID := r.PathValue("game_id")
	if _, ok := a.loadGame(w, r, gameID); !ok {
		return
	}
	obj := map[string]json.RawMessage{}
	if r.ContentLength != 0 {
		var ok bool
		obj, ok = decodeObject(w, r, "INVALID_JSON")
		if !ok {
			return
		}
	}

	k := postgres.RegistrationKey{GameID: gameID, AutoApprove: true}
	if raw, present := obj["name"]; present && !isNull(raw) {
		name, _, ok := readStringField(obj, "name")
		if !ok || runeLen(name) > 100 {
			validationError(w, "name", "name must be a string of at most 100 characters")
			return
		}
		k.Name = name
	}
	if raw, present := obj["region"]; present && !isNull(raw) {
		region, _, ok := readStringField(obj, "region")
		if !ok || !regionPattern.MatchString(region) {
			validationError(w, "region", "region must match ^[a-z0-9][a-z0-9-]{0,63}$")
			return
		}
		k.Region = &region
	}
	if raw, present := obj["auto_approve"]; present && !isNull(raw) {
		var approve bool
		if err := json.Unmarshal(raw, &approve); err != nil || (string(raw) != "true" && string(raw) != "false") {
			validationError(w, "auto_approve", "auto_approve must be a boolean")
			return
		}
		k.AutoApprove = approve
	}

	plain, err := ids.NewRegistrationKey()
	if err != nil {
		a.internalError(w, r, "generate registration key", err)
		return
	}
	k.KeyHash = ids.HashRegistrationKey(plain)
	k.KeyPrefix = ids.RegistrationKeyPrefix(plain)
	k.KeyLast4 = ids.RegistrationKeyLast4(plain)
	session := sessionFrom(r.Context())
	adminID := session.AdminID
	k.CreatedByID = &adminID

	ctx := r.Context()
	created, err := a.repo.CreateRegistrationKey(ctx, k)
	if err != nil {
		if errors.Is(err, postgres.ErrConflict) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "game not found", nil)
			return
		}
		a.internalError(w, r, "create registration key", err)
		return
	}
	resp := toRegistrationKey(*created)
	a.audit(ctx, adminAudit(r, "registration_key.create", "registration_key", created.ID, map[string]any{"after": resp}))
	writeJSON(w, http.StatusCreated, registrationKeyCreatedResponse{registrationKeyResponse: resp, Key: plain})
}

func (a *API) handleRevokeKey(w http.ResponseWriter, r *http.Request) {
	keyID := r.PathValue("key_id")
	if !uuidPattern.MatchString(keyID) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "registration key not found", nil)
		return
	}
	ctx := r.Context()
	before, err := a.repo.GetRegistrationKey(ctx, keyID)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "registration key not found", nil)
			return
		}
		a.internalError(w, r, "get registration key", err)
		return
	}
	revoked, err := a.repo.RevokeRegistrationKey(ctx, keyID)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "registration key not found", nil)
			return
		}
		a.internalError(w, r, "revoke registration key", err)
		return
	}
	if before.RevokedAt == nil {
		a.audit(ctx, adminAudit(r, "registration_key.revoke", "registration_key", keyID, map[string]any{
			"before": toRegistrationKey(*before),
			"after":  toRegistrationKey(*revoked),
		}))
	}
	w.WriteHeader(http.StatusNoContent)
}
