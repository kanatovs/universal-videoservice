package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/access"
	"github.com/kanatovs/universal-videoservice/internal/meeting"
)

// projectOrSession selects the authentication by the credential's public prefix.
func projectOrSession(byProject, bySession http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Fields(r.Header.Get("Authorization"))
		if len(parts) == 2 && strings.HasPrefix(parts[1], "ses_") {
			bySession.ServeHTTP(w, r)
			return
		}
		byProject.ServeHTTP(w, r)
	})
}

func (h meetingHandlers) endByProject(w http.ResponseWriter, r *http.Request) {
	identity, ok := ProjectFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Request could not be completed.")
		return
	}
	h.end(w, r, identity.ID)
}

func (h meetingHandlers) endByOrganizer(w http.ResponseWriter, r *http.Request) {
	session, ok := SessionFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Request could not be completed.")
		return
	}
	if err := access.RequireOrganizer(session, r.PathValue("meeting_id")); err != nil {
		writeSessionError(w, err)
		return
	}
	h.end(w, r, session.ProjectID)
}

func (h meetingHandlers) end(w http.ResponseWriter, r *http.Request, projectID string) {
	if h.service == nil {
		writeMeetingError(w, meeting.ErrStorage)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	value, err := h.service.End(ctx, projectID, r.PathValue("meeting_id"))
	if err != nil {
		writeMeetingError(w, err)
		return
	}
	// Accepted, not completed: the media room is deleted in the background.
	writeMeeting(w, http.StatusAccepted, value)
}
