package adminapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/KemNetServices/game_matchmaking_server/internal/games"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/redisstore"
)

type gameResponse struct {
	GameID      string          `json:"game_id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Status      string          `json:"status"`
	Modes       json.RawMessage `json:"modes"`
	CreatedAt   string          `json:"created_at"`
	UpdatedAt   string          `json:"updated_at"`
}

func toGame(g postgres.Game) gameResponse {
	modes := g.Modes
	if len(modes) == 0 {
		modes = json.RawMessage(`[]`)
	}
	return gameResponse{
		GameID:      g.GameID,
		Name:        g.Name,
		Description: g.Description,
		Status:      g.Status,
		Modes:       modes,
		CreatedAt:   formatTime(g.CreatedAt),
		UpdatedAt:   formatTime(g.UpdatedAt),
	}
}

func readStringField(obj map[string]json.RawMessage, name string) (string, bool, bool) {
	raw, present := obj[name]
	if !present || isNull(raw) {
		return "", present, false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil || bytes.TrimSpace(raw)[0] != '"' {
		return "", true, false
	}
	return s, true, true
}

// parseGameBody kiểm tra body tạo/sửa game. update=true áp dụng quy tắc của PUT.
func (a *API) parseGameBody(w http.ResponseWriter, obj map[string]json.RawMessage, pathGameID string, update bool) (postgres.Game, bool) {
	var g postgres.Game

	if update {
		g.GameID = pathGameID
		if raw, present := obj["game_id"]; present {
			if isNull(raw) {
				validationError(w, "game_id", "game_id must be a string")
				return g, false
			}
			bodyID, _, ok := readStringField(obj, "game_id")
			if !ok {
				validationError(w, "game_id", "game_id must be a string")
				return g, false
			}
			if bodyID != pathGameID {
				validationError(w, "game_id", "game_id in body must match game_id in path")
				return g, false
			}
		}
	} else {
		id, present, ok := readStringField(obj, "game_id")
		if !present || isNull(obj["game_id"]) {
			validationError(w, "game_id", "game_id is required")
			return g, false
		}
		if !ok || !gameIDPattern.MatchString(id) {
			validationError(w, "game_id", "game_id must match ^[a-z0-9][a-z0-9_-]{1,63}$")
			return g, false
		}
		g.GameID = id
	}

	name, present, ok := readStringField(obj, "name")
	if !present || isNull(obj["name"]) {
		validationError(w, "name", "name is required")
		return g, false
	}
	if !ok || runeLen(name) < 1 || runeLen(name) > 100 {
		validationError(w, "name", "name length must be between 1 and 100")
		return g, false
	}
	g.Name = name

	if raw, present := obj["description"]; present && !isNull(raw) {
		desc, _, ok := readStringField(obj, "description")
		if !ok {
			validationError(w, "description", "description must be a string")
			return g, false
		}
		g.Description = desc
	}

	g.Status = "enabled"
	status, present, ok := readStringField(obj, "status")
	if update && (!present || isNull(obj["status"])) {
		validationError(w, "status", "status is required")
		return g, false
	}
	if present && !isNull(obj["status"]) {
		if !ok || (status != "enabled" && status != "disabled") {
			validationError(w, "status", "status must be enabled or disabled")
			return g, false
		}
		g.Status = status
	}

	modesRaw, present := obj["modes"]
	if !present {
		validationError(w, "modes", "modes is required")
		return g, false
	}
	modes, err := games.ParseModes(modesRaw, a.cfg.TicketStateTTLSec)
	if err != nil {
		var ve *games.ValidationError
		if errors.As(err, &ve) {
			validationError(w, ve.Field, ve.Message)
			return g, false
		}
		validationError(w, "modes", "modes is invalid")
		return g, false
	}
	encoded, err := json.Marshal(modes)
	if err != nil {
		validationError(w, "modes", "modes is invalid")
		return g, false
	}
	g.Modes = encoded
	return g, true
}

func (a *API) handleListGames(w http.ResponseWriter, r *http.Request) {
	page, pageNum, pageSize, ok := parsePage(w, r)
	if !ok {
		return
	}
	status := r.URL.Query().Get("status")
	if status != "" && status != "enabled" && status != "disabled" {
		validationError(w, "status", "status must be enabled or disabled")
		return
	}
	items, total, err := a.repo.ListGames(r.Context(), postgres.GameFilter{
		Status: status,
		Query:  r.URL.Query().Get("q"),
		Page:   page,
	})
	if err != nil {
		a.internalError(w, r, "list games", err)
		return
	}
	out := make([]gameResponse, 0, len(items))
	for _, g := range items {
		out = append(out, toGame(g))
	}
	writeJSON(w, http.StatusOK, listResponse{Items: out, Page: pageNum, PageSize: pageSize, Total: total})
}

func (a *API) handleCreateGame(w http.ResponseWriter, r *http.Request) {
	obj, ok := decodeObject(w, r, "INVALID_JSON")
	if !ok {
		return
	}
	g, ok := a.parseGameBody(w, obj, "", false)
	if !ok {
		return
	}
	ctx := r.Context()
	created, err := a.repo.CreateGame(ctx, g)
	if err != nil {
		if errors.Is(err, postgres.ErrConflict) {
			writeError(w, http.StatusConflict, "CONFLICT", "game_id already exists", map[string]string{"field": "game_id"})
			return
		}
		a.internalError(w, r, "create game", err)
		return
	}
	if err := a.syncGame(ctx, *created); err != nil {
		a.internalError(w, r, "sync game cache", err)
		return
	}
	a.audit(ctx, adminAudit(r, "game.create", "game", created.GameID, map[string]any{"after": toGame(*created)}))
	writeJSON(w, http.StatusCreated, toGame(*created))
}

func (a *API) loadGame(w http.ResponseWriter, r *http.Request, gameID string) (*postgres.Game, bool) {
	if !gameIDPattern.MatchString(gameID) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "game not found", nil)
		return nil, false
	}
	g, err := a.repo.GetGame(r.Context(), gameID)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "game not found", nil)
			return nil, false
		}
		a.internalError(w, r, "get game", err)
		return nil, false
	}
	return g, true
}

func (a *API) handleGetGame(w http.ResponseWriter, r *http.Request) {
	g, ok := a.loadGame(w, r, r.PathValue("game_id"))
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, toGame(*g))
}

func (a *API) handleUpdateGame(w http.ResponseWriter, r *http.Request) {
	gameID := r.PathValue("game_id")
	before, ok := a.loadGame(w, r, gameID)
	if !ok {
		return
	}
	obj, ok := decodeObject(w, r, "INVALID_JSON")
	if !ok {
		return
	}
	g, ok := a.parseGameBody(w, obj, gameID, true)
	if !ok {
		return
	}
	ctx := r.Context()
	updated, err := a.repo.UpdateGame(ctx, g)
	if err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "game not found", nil)
			return
		}
		a.internalError(w, r, "update game", err)
		return
	}
	if err := a.syncGame(ctx, *updated); err != nil {
		a.internalError(w, r, "sync game cache", err)
		return
	}
	a.audit(ctx, adminAudit(r, "game.update", "game", gameID, map[string]any{
		"before": toGame(*before),
		"after":  toGame(*updated),
	}))
	writeJSON(w, http.StatusOK, toGame(*updated))
}

func (a *API) handleDeleteGame(w http.ResponseWriter, r *http.Request) {
	gameID := r.PathValue("game_id")
	g, ok := a.loadGame(w, r, gameID)
	if !ok {
		return
	}
	ctx := r.Context()
	enabled, err := a.repo.CountEnabledServers(ctx, gameID)
	if err != nil {
		a.internalError(w, r, "count enabled servers", err)
		return
	}
	if enabled > 0 {
		writeError(w, http.StatusConflict, "CONFLICT", "game still has enabled servers; disable or delete them first", nil)
		return
	}
	allServers, err := a.repo.ListAllGameServers(ctx)
	if err != nil {
		a.internalError(w, r, "list game servers", err)
		return
	}
	if err := a.repo.DeleteGame(ctx, gameID); err != nil {
		if errors.Is(err, postgres.ErrNotFound) {
			writeError(w, http.StatusNotFound, "NOT_FOUND", "game not found", nil)
			return
		}
		a.internalError(w, r, "delete game", err)
		return
	}
	if err := a.removeGameCache(ctx, gameID, allServers); err != nil {
		a.internalError(w, r, "sync cache after game delete", err)
		return
	}
	a.audit(ctx, adminAudit(r, "game.delete", "game", gameID, map[string]any{"before": toGame(*g)}))
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) removeGameCache(ctx context.Context, gameID string, previous []postgres.GameServer) error {
	version, err := a.redis.DeleteGameConfig(ctx, gameID)
	if err != nil {
		return err
	}
	if err := a.publish(ctx, redisstore.ConfigChangedEvent{Entity: "game", GameID: gameID, Version: version}); err != nil {
		return err
	}
	removed := false
	for _, s := range previous {
		if s.GameID != gameID {
			continue
		}
		removed = true
		if err := a.redis.DeleteServerState(ctx, s.ServerID); err != nil {
			return err
		}
	}
	if !removed {
		return nil
	}
	return a.syncServers(ctx, "")
}
