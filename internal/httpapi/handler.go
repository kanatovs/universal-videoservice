package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/access"
	"github.com/kanatovs/universal-videoservice/internal/meeting"
	"github.com/kanatovs/universal-videoservice/internal/project"
)

func NewHandler(checkReadiness func(context.Context) error, authenticate func(context.Context, string) (project.Project, error), meetings *meeting.Service, sessions *access.Service, checkMedia func(context.Context) error, mediaAccess *access.MediaService) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health)
	mux.HandleFunc("GET /readyz/media", mediaReadiness(checkMedia))
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if checkReadiness == nil || checkReadiness(ctx) != nil {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("{\"status\":\"unavailable\"}\n"))
			return
		}
		health(w, r)
	})
	mux.Handle("GET /v1/project", RequireProject(authenticate, http.HandlerFunc(currentProject)))
	handlers := meetingHandlers{service: meetings}
	mux.Handle("POST /v1/meetings", RequireProject(authenticate, http.HandlerFunc(handlers.create)))
	mux.Handle("GET /v1/meetings/{meeting_id}", RequireProject(authenticate, http.HandlerFunc(handlers.get)))
	mux.Handle("POST /v1/meetings/{meeting_id}/end", projectOrSession(
		RequireProject(authenticate, http.HandlerFunc(handlers.endByProject)),
		RequireSession(sessions, http.HandlerFunc(handlers.endByOrganizer))))
	accessRoutes := accessHandlers{service: sessions}
	mux.Handle("POST /v1/meetings/{meeting_id}/organizer-access", RequireProject(authenticate, http.HandlerFunc(accessRoutes.issueOrganizer)))
	mux.HandleFunc("POST /v1/access/organizer/exchange", newRateLimiter(exchangeBurst, exchangeInterval).limit(accessRoutes.exchangeOrganizer))
	mux.Handle("POST /v1/meetings/{meeting_id}/invitations", RequireProject(authenticate, http.HandlerFunc(accessRoutes.createInvitation)))
	mux.Handle("DELETE /v1/meetings/{meeting_id}/invitations/{invitation_id}", RequireProject(authenticate, http.HandlerFunc(accessRoutes.revokeInvitation)))
	mux.HandleFunc("POST /v1/access/guest/exchange", newRateLimiter(exchangeBurst, exchangeInterval).limit(accessRoutes.exchangeInvitation))
	mux.Handle("GET /v1/session", RequireSession(sessions, http.HandlerFunc(currentSession)))
	mux.Handle("POST /v1/session/media-access", RequireSession(sessions, issueMediaAccess(mediaAccess)))
	mux.Handle("GET /v1/meetings/{meeting_id}/waiting-participants", RequireSession(sessions, http.HandlerFunc(accessRoutes.listWaiting)))
	mux.Handle("POST /v1/meetings/{meeting_id}/participants/{participant_id}/admit", RequireSession(sessions, decideAdmission(mediaAccess, access.DecisionAdmit)))
	mux.Handle("POST /v1/meetings/{meeting_id}/participants/{participant_id}/reject", RequireSession(sessions, decideAdmission(mediaAccess, access.DecisionReject)))
	return mux
}

func health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("{\"status\":\"ok\"}\n"))
}
