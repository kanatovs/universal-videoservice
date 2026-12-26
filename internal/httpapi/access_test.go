package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kanatovs/universal-videoservice/internal/project"
)

func TestAccessRejectsInvalidJSONBeforeService(t *testing.T) {
	handler := NewHandler(nil, func(context.Context, string) (project.Project, error) {
		return project.Project{ID: "prj_" + strings.Repeat("1", 32)}, nil
	}, nil, nil, nil, nil)
	for _, tc := range []struct {
		path, body string
	}{
		{"/v1/access/organizer/exchange", `{}`},
		{"/v1/access/organizer/exchange", `{"ticket":null}`},
		{"/v1/access/organizer/exchange", `{"ticket":"a","ticket":"b"}`},
		{"/v1/access/organizer/exchange", `{"ticket":"a","role":"organizer"}`},
		{"/v1/access/organizer/exchange", `{"Ticket":"a"}`},
		{"/v1/access/organizer/exchange", `{"ticket":"a"} {}`},
		{"/v1/access/organizer/exchange", "{\"ticket\":\"" + string([]byte{0xff}) + "\"}"},
		{"/v1/meetings/mtg_" + strings.Repeat("1", 32) + "/organizer-access", `{"external_subject":"user-1"}`},
	} {
		r := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer test-token")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		var body map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != 400 || body["code"] != "invalid_request" || body["request_id"] != w.Header().Get("X-Request-ID") {
			t.Fatal("invalid access request was not safely rejected before the unavailable service")
		}
	}
	for _, tc := range []struct {
		contentType, body string
		status            int
	}{
		{"text/plain", `{"ticket":"a"}`, 415},
		{"application/json", `{"ticket":"a"}` + strings.Repeat(" ", 8192), 413},
	} {
		r := httptest.NewRequest(http.MethodPost, "/v1/access/organizer/exchange", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", tc.contentType)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("access body boundary: got %d, want %d", w.Code, tc.status)
		}
	}
}

func TestSessionHeaderFailuresUseSessionChallenge(t *testing.T) {
	for _, headers := range [][]string{nil, {"Basic private"}, {"Bearer one", "Bearer two"}, {"Bearer " + strings.Repeat("x", 122)}} {
		r := httptest.NewRequest(http.MethodGet, "/v1/session?session_token=private", nil)
		for _, value := range headers {
			r.Header.Add("Authorization", value)
		}
		w := httptest.NewRecorder()
		NewHandler(nil, nil, nil, nil, nil, nil).ServeHTTP(w, r)
		if w.Code != 401 || w.Header().Get("WWW-Authenticate") != `Bearer realm="participant-session"` || w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "private") {
			t.Fatal("invalid session header reached an unavailable service or leaked credentials")
		}
	}
}
