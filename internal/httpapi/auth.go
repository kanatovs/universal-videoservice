package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/project"
)

type projectContextKey struct{}

// ProjectFromContext returns only the project selected by successful authentication.
func ProjectFromContext(ctx context.Context) (project.Project, bool) {
	value, ok := ctx.Value(projectContextKey{}).(project.Project)
	return value, ok
}

func RequireProject(authenticate func(context.Context, string) (project.Project, error), next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", rand.Text())
		values := r.Header.Values("Authorization")
		if len(values) != 1 || len(values[0]) > 128 {
			writeAPIError(w, http.StatusUnauthorized, "unauthorized", "Invalid or missing API key.")
			return
		}
		parts := strings.Fields(values[0])
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			writeAPIError(w, http.StatusUnauthorized, "unauthorized", "Invalid or missing API key.")
			return
		}
		if authenticate == nil {
			writeAPIError(w, http.StatusServiceUnavailable, "service_unavailable", "Authentication temporarily unavailable.")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		identity, err := authenticate(ctx, parts[1])
		cancel()
		if errors.Is(err, project.ErrUnauthorized) {
			writeAPIError(w, http.StatusUnauthorized, "unauthorized", "Invalid or missing API key.")
			return
		}
		if err != nil {
			writeAPIError(w, http.StatusServiceUnavailable, "service_unavailable", "Authentication temporarily unavailable.")
			return
		}
		ctx = context.WithValue(r.Context(), projectContextKey{}, identity)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func writeAPIError(w http.ResponseWriter, status int, code, message string) {
	id := w.Header().Get("X-Request-ID")
	if id == "" {
		id = rand.Text()
		w.Header().Set("X-Request-ID", id)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if status == http.StatusUnauthorized && w.Header().Get("WWW-Authenticate") == "" {
		w.Header().Set("WWW-Authenticate", `Bearer realm="project-api"`)
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Code      string `json:"code"`
		Message   string `json:"message"`
		RequestID string `json:"request_id"`
	}{Code: code, Message: message, RequestID: id})
}

func currentProject(w http.ResponseWriter, r *http.Request) {
	identity, ok := ProjectFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Request could not be completed.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(struct {
		ID        string    `json:"id"`
		Name      string    `json:"name"`
		CreatedAt time.Time `json:"created_at"`
	}{ID: identity.ID, Name: identity.Name, CreatedAt: identity.CreatedAt.UTC()})
}
