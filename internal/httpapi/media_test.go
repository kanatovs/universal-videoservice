package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/media"
)

func TestMediaProbeClassifiesFailuresWithoutBlockingCoreAPI(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		body   string
	}{
		{nil, 200, "{\"status\":\"ok\"}\n"},
		{media.ErrAuthentication, 503, "{\"status\":\"unavailable\",\"reason\":\"authentication_failed\"}\n"},
		{media.ErrTimeout, 503, "{\"status\":\"unavailable\",\"reason\":\"timeout\"}\n"},
		{errors.New("private transport or credential details"), 503, "{\"status\":\"unavailable\",\"reason\":\"unavailable\"}\n"},
	} {
		handler := NewHandler(func(context.Context) error { return nil }, nil, nil, nil, func(ctx context.Context) error {
			if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 2*time.Second {
				t.Error("media readiness has no bounded request context")
			}
			return tc.err
		}, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz/media", nil))
		if w.Code != tc.status || w.Body.String() != tc.body || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal("media probe did not use the safe status contract")
		}
		for _, path := range []string{"/healthz", "/readyz"} {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
			if w.Code != 200 {
				t.Fatal("media failure changed core liveness/database readiness")
			}
		}
	}
	w := httptest.NewRecorder()
	NewHandler(nil, nil, nil, nil, nil, nil).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz/media", nil))
	if w.Code != 503 || w.Body.String() != "{\"status\":\"unavailable\",\"reason\":\"not_configured\"}\n" {
		t.Fatal("disabled media integration was reported as ready")
	}
}
