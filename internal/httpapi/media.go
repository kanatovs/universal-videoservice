package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/media"
)

func mediaReadiness(check func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		status, reason := http.StatusServiceUnavailable, "not_configured"
		if check != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			err := check(ctx)
			cancel()
			switch {
			case err == nil:
				status, reason = http.StatusOK, ""
			case errors.Is(err, media.ErrAuthentication):
				reason = "authentication_failed"
			case errors.Is(err, media.ErrTimeout), errors.Is(err, context.DeadlineExceeded):
				reason = "timeout"
			default:
				reason = "unavailable"
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		state := "unavailable"
		if status == http.StatusOK {
			state = "ok"
		}
		_ = json.NewEncoder(w).Encode(struct {
			Status string `json:"status"`
			Reason string `json:"reason,omitempty"`
		}{state, reason})
	}
}
