package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kanatovs/universal-videoservice/internal/access"
	"github.com/kanatovs/universal-videoservice/internal/meeting"
	"github.com/kanatovs/universal-videoservice/internal/project"
)

func TestEndMeetingSelectsCredential(t *testing.T) {
	id := "mtg_" + strings.Repeat("1", 32)
	store := &meetingRepository{}
	authenticate := func(context.Context, string) (project.Project, error) {
		return project.Project{ID: "prj_" + strings.Repeat("2", 32)}, nil
	}
	handler := NewHandler(nil, authenticate, meeting.NewService(store), access.NewService(nil), nil, nil)
	for _, tc := range []struct {
		credential, realm string
		status, calls     int
	}{
		{"", "project-api", 401, 0},
		{"Bearer ses_invalid", "participant-session", 401, 0},
		{"Bearer project-key", "", 202, 1},
	} {
		store.calls = 0
		r := httptest.NewRequest(http.MethodPost, "/v1/meetings/"+id+"/end", nil)
		if tc.credential != "" {
			r.Header.Set("Authorization", tc.credential)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status || store.calls != tc.calls || w.Header().Get("Cache-Control") != "no-store" ||
			(tc.realm != "" && w.Header().Get("WWW-Authenticate") != `Bearer realm="`+tc.realm+`"`) {
			t.Errorf("%q: status=%d calls=%d", tc.credential, w.Code, store.calls)
		}
	}
}

func TestOnlyTheOrganizerSessionEndsItsMeeting(t *testing.T) {
	id, other := "mtg_"+strings.Repeat("1", 32), "mtg_"+strings.Repeat("2", 32)
	for _, tc := range []struct {
		role, path string
		status     int
	}{
		{"organizer", id, 202}, {"participant", id, 403}, {"organizer", other, 404}, {"participant", other, 404},
	} {
		store := &meetingRepository{}
		session := access.SessionState{ProjectID: "prj_" + strings.Repeat("3", 32),
			Participant: access.Participant{Role: tc.role}, Meeting: meeting.Meeting{ID: id}}
		r := httptest.NewRequest(http.MethodPost, "/", nil)
		r = r.WithContext(context.WithValue(r.Context(), sessionContextKey{}, session))
		r.SetPathValue("meeting_id", tc.path)
		w := httptest.NewRecorder()
		meetingHandlers{service: meeting.NewService(store)}.endByOrganizer(w, r)
		if w.Code != tc.status || (store.calls == 1) != (tc.status == 202) {
			t.Errorf("%s %s: status=%d calls=%d", tc.role, tc.path[:5], w.Code, store.calls)
		}
	}
}
