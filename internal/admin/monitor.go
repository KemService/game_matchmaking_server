package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/KemNetServices/game_matchmaking_server/internal/servers"
	"github.com/KemNetServices/game_matchmaking_server/internal/storage/postgres"
)

const monitorLimit = 20

type monitorResult struct {
	ID     string               `json:"server_id"`
	Health servers.HealthResult `json:"last_health"`
}

func monitorIDs(raw json.RawMessage) ([]string, bool) {
	var ids []string
	if json.Unmarshal(raw, &ids) != nil || len(ids) == 0 || len(ids) > monitorLimit {
		return nil, false
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] || !serverIDPattern.MatchString(id) {
			return nil, false
		}
		seen[id] = true
	}
	return ids, true
}

func (a *API) handleMonitorServers(w http.ResponseWriter, r *http.Request) {
	obj, ok := decodeObject(w, r, "INVALID_JSON")
	if !ok {
		return
	}
	ids, ok := monitorIDs(obj["server_ids"])
	if !ok || len(obj) != 1 {
		validationError(w, "server_ids", "expected 1 to 20 distinct server IDs")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(a.cfg.HealthcheckTimeoutMS)*time.Millisecond+5*time.Second)
	defer cancel()
	rows := make([]*postgres.GameServer, len(ids))
	checkers := make([]*servers.Checker, len(ids))
	for i, id := range ids {
		s, ok := a.loadServer(w, r.WithContext(ctx), id, "SERVER_NOT_FOUND")
		if !ok {
			return
		}
		rows[i] = s
		checkers[i] = a.health.WithSecret(s.ServerSecret)
	}
	results := make([]monitorResult, len(ids))
	var wg sync.WaitGroup
	// At most monitorLimit workers per request. No cross-admin lock or shared result.
	for i, id := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h := checkers[i].Check(ctx, rows[i].HealthURL)
			results[i] = monitorResult{ID: id, Health: h}
		}()
	}
	wg.Wait()
	// Readers may ping, but only accounts with write access may change server state.
	canWrite := false
	if user := userFrom(ctx); user != nil {
		canWrite, _ = hasAccess(user, accessWrite)
	}
	for i, result := range results {
		if canWrite && (result.Health.OK || result.Health.Unresponsive) {
			if err := a.setUnresponsive(ctx, rows[i], result.Health.Unresponsive); err != nil {
				a.internalError(w, r, "save server responsiveness", err)
				return
			}
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"servers": results})
}
