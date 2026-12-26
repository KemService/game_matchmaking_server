package admin

import (
	"context"
	"net/http"
	"strconv"
	"time"
)

const adminPingInterval = 5 * time.Second

func (a *API) limitAdminPing(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		wait, err := a.redis.TakeAdminPingSlot(ctx, userFrom(r.Context()).ID, adminPingInterval)
		cancel()
		if err != nil {
			a.internalError(w, r, "limit admin ping", err)
			return
		}
		if wait > 0 {
			seconds := int((wait + time.Second - 1) / time.Second)
			w.Header().Set("Retry-After", strconv.Itoa(seconds))
			writeError(w, http.StatusTooManyRequests, "PING_RATE_LIMITED", "Please wait before pinging again", nil)
			return
		}
		next(w, r)
	}
}
