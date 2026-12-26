package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHealthEndpoints(t *testing.T) {
	for _, path := range []string{"/healthz", "/readyz"} {
		t.Run(path, func(t *testing.T) {
			w := httptest.NewRecorder()
			NewHandler(func(context.Context) error { return nil }, nil, nil, nil, nil, nil).ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
			if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("unexpected response: %d %v", w.Code, w.Header())
			}
			var body map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if len(body) != 1 || body["status"] != "ok" {
				t.Fatalf("unexpected health body: %v", body)
			}
		})
	}
}

func TestUnknownRouteAndUnsupportedMethod(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{http.MethodGet, "/", http.StatusNotFound},
		{http.MethodGet, "/healthz/extra", http.StatusNotFound},
		{http.MethodPost, "/healthz", http.StatusMethodNotAllowed},
		{http.MethodPost, "/readyz", http.StatusMethodNotAllowed},
	} {
		w := httptest.NewRecorder()
		NewHandler(nil, nil, nil, nil, nil, nil).ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.status {
			t.Errorf("%s %s: got %d, want %d", tc.method, tc.path, w.Code, tc.status)
		}
	}
}

func TestUnavailableDatabaseDoesNotAffectLiveness(t *testing.T) {
	handler := NewHandler(func(context.Context) error { return errors.New("private database details") }, nil, nil, nil, nil, nil)
	for _, tc := range []struct {
		path, body string
		status     int
	}{
		{"/healthz", "{\"status\":\"ok\"}\n", http.StatusOK},
		{"/readyz", "{\"status\":\"unavailable\"}\n", http.StatusServiceUnavailable},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if w.Code != tc.status || w.Body.String() != tc.body || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: got %d %q %v", tc.path, w.Code, w.Body.String(), w.Header())
		}
	}
}

func TestReadinessForwardsCancellationAndSetsDeadline(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	handler := NewHandler(func(ctx context.Context) error {
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 2*time.Second {
			t.Error("missing bounded readiness deadline")
		}
		if !errors.Is(ctx.Err(), context.Canceled) {
			t.Error("request cancellation did not reach readiness check")
		}
		return ctx.Err()
	}, nil, nil, nil, nil, nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil).WithContext(ctx))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d, want 503", w.Code)
	}
}

func TestReadinessWithoutCheckIsUnavailable(t *testing.T) {
	w := httptest.NewRecorder()
	NewHandler(nil, nil, nil, nil, nil, nil).ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("got %d, want 503", w.Code)
	}
}
