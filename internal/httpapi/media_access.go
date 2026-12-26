package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/access"
)

func issueMediaAccess(service *access.MediaService) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		input, ok := readAccessJSON(w, r, "connection_attempt_id")
		if !ok {
			return
		}
		session, ok := SessionFromContext(r.Context())
		if !ok {
			writeAPIError(w, http.StatusInternalServerError, "internal_error", "Request could not be completed.")
			return
		}
		if service == nil {
			writeMediaAccessError(w, access.ErrMediaUnavailable)
			return
		}
		// Covers two claim transactions and two bounded LiveKit calls.
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		issued, err := service.Issue(ctx, session, input["connection_attempt_id"])
		if err != nil {
			writeMediaAccessError(w, err)
			return
		}
		writeAccessJSON(w, http.StatusOK, struct {
			ServerURL     string    `json:"server_url"`
			Token         string    `json:"token"`
			ExpiresAt     time.Time `json:"expires_at"`
			ParticipantID string    `json:"participant_id"`
		}{issued.ServerURL, issued.Token, issued.ExpiresAt.UTC(), issued.ParticipantID})
	}
}

func writeMediaAccessError(w http.ResponseWriter, err error) {
	var active *access.DeviceActiveError
	switch {
	case errors.As(err, &active):
		seconds := max(1, int((active.RetryAfter+time.Second-1)/time.Second))
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeAPIError(w, http.StatusConflict, "device_active", "Another device or tab is already using this participant.")
	case errors.Is(err, access.ErrNotAdmitted):
		writeAPIError(w, http.StatusForbidden, "not_admitted", "Participant is not admitted to the meeting.")
	case errors.Is(err, access.ErrMeetingNotActive):
		writeAPIError(w, http.StatusConflict, "meeting_not_active", "Meeting has not started yet.")
	case errors.Is(err, access.ErrMediaUnavailable):
		writeAPIError(w, http.StatusServiceUnavailable, "media_unavailable", "Media access temporarily unavailable.")
	default:
		writeSessionError(w, err)
	}
}
