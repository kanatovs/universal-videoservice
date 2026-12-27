package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kanatovs/universal-videoservice/internal/access"
)

func TestGuestRoutesRequireCredentials(t *testing.T) {
	meeting := "/v1/meetings/mtg_" + strings.Repeat("1", 32)
	participant := meeting + "/participants/par_" + strings.Repeat("2", 32)
	for _, tc := range []struct{ method, path, realm string }{
		{http.MethodPost, meeting + "/invitations", "project-api"},
		{http.MethodDelete, meeting + "/invitations/inv_" + strings.Repeat("3", 32), "project-api"},
		{http.MethodGet, meeting + "/waiting-participants", "participant-session"},
		{http.MethodPost, participant + "/admit", "participant-session"},
		{http.MethodPost, participant + "/reject", "participant-session"},
	} {
		w := httptest.NewRecorder()
		NewHandler(nil, nil, nil, nil, nil, nil).ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != 401 || w.Header().Get("WWW-Authenticate") != `Bearer realm="`+tc.realm+`"` {
			t.Errorf("%s %s: status=%d", tc.method, tc.path, w.Code)
		}
	}
}

func TestGuestExchangeErrors(t *testing.T) {
	handler := NewHandler(nil, nil, nil, access.NewService(nil), nil, nil)
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"invitation_token":"bad","display_name":"Guest"}`, 401},
		{`{"invitation_token":"bad","display_name":" "}`, 400},
		{`{"invitation_token":"bad"}`, 400},
		{`{"invitation_token":"bad","display_name":"Guest","role":"organizer"}`, 400},
	} {
		r := httptest.NewRequest(http.MethodPost, "/v1/access/guest/exchange", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status || w.Header().Get("Cache-Control") != "no-store" || (tc.status == 401 && w.Header().Get("WWW-Authenticate") != `Bearer realm="guest-exchange"`) {
			t.Errorf("%s: status=%d, want %d", tc.body, w.Code, tc.status)
		}
	}
}

func TestAdmissionErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{access.ErrNotFound, 404, "not_found"},
		{access.ErrParticipantNotFound, 404, "not_found"},
		{access.ErrInvitationNotFound, 404, "not_found"},
		{access.ErrOrganizerRequired, 403, "organizer_required"},
		{access.ErrOrganizerAbsent, 409, "organizer_absent"},
		{access.ErrAdmissionConflict, 409, "admission_conflict"},
		{access.ErrLobbyFull, 409, "lobby_full"},
	} {
		w := httptest.NewRecorder()
		writeMediaAccessError(w, tc.err)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), `"code":"`+tc.code+`"`) {
			t.Errorf("%v: status=%d body=%s", tc.err, w.Code, w.Body)
		}
	}
}
