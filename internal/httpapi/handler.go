package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/project"
)

func NewHandler(checkReadiness func(context.Context) error, authenticate func(context.Context, string) (project.Project, error)) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", health)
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
	return mux
}

func health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("{\"status\":\"ok\"}\n"))
}
