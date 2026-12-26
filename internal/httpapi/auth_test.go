package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/project"
)

func TestAuthenticationFailuresUseSafeUniformResponses(t *testing.T) {
	for _, tc := range []struct {
		name      string
		headers   []string
		wantCalls int
	}{
		{name: "missing"},
		{name: "empty", headers: []string{""}},
		{name: "scheme only", headers: []string{"Bearer"}},
		{name: "wrong scheme", headers: []string{"Basic private-value"}},
		{name: "invalid token", headers: []string{"Bearer invalid"}, wantCalls: 1},
		{name: "duplicate", headers: []string{"Bearer one", "Bearer two"}},
		{name: "combined", headers: []string{"Bearer one, Bearer two"}},
		{name: "oversized", headers: []string{"Bearer " + strings.Repeat("x", 122)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			handler := NewHandler(nil, func(context.Context, string) (project.Project, error) {
				calls++
				return project.Project{}, project.ErrUnauthorized
			}, nil, nil, nil, nil)
			r := httptest.NewRequest(http.MethodGet, "/v1/project", nil)
			for _, value := range tc.headers {
				r.Header.Add("Authorization", value)
			}
			r.Header.Set("X-Request-ID", "untrusted-request-id")
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			var body map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if w.Code != 401 || body["code"] != "unauthorized" || body["message"] != "Invalid or missing API key." || len(body) != 3 {
				t.Fatal("credential failures did not use the uniform error contract")
			}
			if body["request_id"] == "" || body["request_id"] != w.Header().Get("X-Request-ID") || body["request_id"] == "untrusted-request-id" {
				t.Fatal("response did not use a server-generated request ID")
			}
			if w.Header().Get("WWW-Authenticate") != `Bearer realm="project-api"` || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Type") != "application/json" {
				t.Fatal("authentication response headers are incorrect")
			}
			if strings.Contains(w.Body.String(), "private-value") {
				t.Fatal("credential value was reflected in the response")
			}
			if calls != tc.wantCalls {
				t.Fatalf("authenticator called %d times, want %d", calls, tc.wantCalls)
			}
		})
	}
}

func TestAuthenticationDoesNotUseURLOrBodyCredentials(t *testing.T) {
	handler := NewHandler(nil, func(context.Context, string) (project.Project, error) {
		t.Error("credentials outside the Authorization header reached the authenticator")
		return project.Project{}, nil
	}, nil, nil, nil, nil)
	r := httptest.NewRequest(http.MethodGet, "/v1/project?api_key=query-secret&access_token=query-token",
		strings.NewReader(`{"api_key":"body-secret"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized {
		t.Fatal("credentials outside the Authorization header were accepted")
	}
	for _, value := range []string{"query-secret", "query-token", "body-secret"} {
		if strings.Contains(w.Body.String(), value) {
			t.Fatal("credential value was reflected in the response")
		}
	}
}

func TestAuthenticatedContextDoesNotTrustClientProject(t *testing.T) {
	identity := project.Project{ID: "prj_" + strings.Repeat("1", 32), Name: "Authenticated"}
	handler := RequireProject(func(ctx context.Context, token string) (project.Project, error) {
		if token != "accepted-token" {
			t.Error("authenticator did not receive the bearer token")
		}
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 2*time.Second {
			t.Error("authentication lookup is not bounded")
		}
		return identity, nil
	}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actual, ok := ProjectFromContext(r.Context())
		if !ok || actual != identity || r.Context().Err() != nil {
			t.Error("handler did not receive the authenticated request context")
		}
		if _, ok := r.Context().Deadline(); ok {
			t.Error("short authentication deadline leaked into the business handler")
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	r := httptest.NewRequest(http.MethodGet, "/v1/project?project_id=forged", nil)
	r.Header.Set("Authorization", "bEaReR accepted-token")
	r.Header.Set("X-Project-ID", "forged")
	r = r.WithContext(context.WithValue(r.Context(), projectContextKey{}, project.Project{ID: "forged"}))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != http.StatusNoContent {
		t.Fatal("successful authentication did not reach the handler")
	}
}

func TestAuthenticationDependencyFailuresAreUnavailable(t *testing.T) {
	for _, authenticate := range []func(context.Context, string) (project.Project, error){
		nil,
		func(context.Context, string) (project.Project, error) {
			return project.Project{}, errors.New("private storage failure")
		},
		func(ctx context.Context, _ string) (project.Project, error) { return project.Project{}, ctx.Err() },
	} {
		r := httptest.NewRequest(http.MethodGet, "/v1/project", nil)
		r.Header.Set("Authorization", "Bearer accepted-token")
		ctx, cancel := context.WithCancel(r.Context())
		cancel()
		w := httptest.NewRecorder()
		NewHandler(nil, authenticate, nil, nil, nil, nil).ServeHTTP(w, r.WithContext(ctx))
		if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "private") || strings.Contains(w.Body.String(), "accepted-token") {
			t.Fatal("dependency failure did not fail closed with a safe response")
		}
	}
}
