package httpapi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/access"
)

func TestMediaAccessRequiresSession(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/v1/session/media-access", strings.NewReader(`{"connection_attempt_id":"attempt-0000000001"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	NewHandler(nil, nil, nil, nil, nil, nil).ServeHTTP(w, r)
	if w.Code != 401 || w.Header().Get("WWW-Authenticate") != `Bearer realm="participant-session"` {
		t.Fatal("media access was reachable without a session")
	}
}

func TestMediaAccessErrors(t *testing.T) {
	for _, tc := range []struct {
		err        error
		status     int
		code       string
		retryAfter string
	}{
		{&access.DeviceActiveError{RetryAfter: 1500 * time.Millisecond}, 409, "device_active", "2"},
		{access.ErrClosed, 409, "meeting_closed", ""},
		{access.ErrMeetingNotActive, 409, "meeting_not_active", ""},
		{access.ErrNotAdmitted, 403, "not_admitted", ""},
		{access.ErrInvalidInput, 400, "invalid_request", ""},
		{access.ErrUnauthorized, 401, "unauthorized", ""},
		{access.ErrMediaUnavailable, 503, "media_unavailable", ""},
		{errors.New("private detail"), 503, "service_unavailable", ""},
	} {
		w := httptest.NewRecorder()
		writeMediaAccessError(w, tc.err)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), `"code":"`+tc.code+`"`) || w.Header().Get("Retry-After") != tc.retryAfter ||
			w.Header().Get("Cache-Control") != "no-store" || strings.Contains(w.Body.String(), "private") {
			t.Errorf("%v: status=%d body=%s", tc.err, w.Code, w.Body)
		}
	}
}
