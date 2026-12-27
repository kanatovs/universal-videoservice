package httpapi

import (
	"context"
	"crypto/rand"
	"errors"
	"net/http"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/access"
)

func (h accessHandlers) createInvitation(w http.ResponseWriter, r *http.Request) {
	identity, ok := ProjectFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Request could not be completed.")
		return
	}
	if h.service == nil {
		writeAccessError(w, access.ErrStorage)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	issued, err := h.service.CreateInvitation(ctx, identity.ID, r.PathValue("meeting_id"))
	if err != nil {
		writeAccessError(w, err)
		return
	}
	writeAccessJSON(w, http.StatusCreated, struct {
		ID              string    `json:"id"`
		InvitationToken string    `json:"invitation_token"`
		CreatedAt       time.Time `json:"created_at"`
		ExpiresAt       time.Time `json:"expires_at"`
	}{issued.ID, issued.Token, issued.CreatedAt.UTC(), issued.ExpiresAt.UTC()})
}

func (h accessHandlers) revokeInvitation(w http.ResponseWriter, r *http.Request) {
	identity, ok := ProjectFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Request could not be completed.")
		return
	}
	if h.service == nil {
		writeAccessError(w, access.ErrStorage)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := h.service.RevokeInvitation(ctx, identity.ID, r.PathValue("meeting_id"), r.PathValue("invitation_id")); err != nil {
		writeAccessError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

func (h accessHandlers) exchangeInvitation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Request-ID", rand.Text())
	input, ok := readAccessJSON(w, r, "invitation_token", "display_name")
	if !ok {
		return
	}
	if h.service == nil {
		writeAccessError(w, access.ErrStorage)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	issued, err := h.service.ExchangeInvitation(ctx, input["invitation_token"], input["display_name"])
	if err != nil {
		if errors.Is(err, access.ErrUnauthorized) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="guest-exchange"`)
		}
		writeAccessError(w, err)
		return
	}
	writeIssuedSession(w, issued)
}

func (h accessHandlers) listWaiting(w http.ResponseWriter, r *http.Request) {
	session, ok := SessionFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Request could not be completed.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	guests, err := h.service.ListWaiting(ctx, session, r.PathValue("meeting_id"))
	if err != nil {
		writeSessionError(w, err)
		return
	}
	participants := make([]participantResponse, 0, len(guests))
	for _, guest := range guests {
		participants = append(participants, publicParticipant(guest))
	}
	writeAccessJSON(w, http.StatusOK, struct {
		Participants []participantResponse `json:"participants"`
	}{participants})
}

func decideAdmission(service *access.MediaService, decision access.AdmissionDecision) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, ok := SessionFromContext(r.Context())
		if !ok {
			writeAPIError(w, http.StatusInternalServerError, "internal_error", "Request could not be completed.")
			return
		}
		if service == nil {
			writeMediaAccessError(w, access.ErrMediaUnavailable)
			return
		}
		// Covers one bounded LiveKit call and one transaction.
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		guest, err := service.DecideAdmission(ctx, session, r.PathValue("meeting_id"), r.PathValue("participant_id"), decision)
		if err != nil {
			writeMediaAccessError(w, err)
			return
		}
		writeAccessJSON(w, http.StatusOK, publicParticipant(guest))
	}
}
