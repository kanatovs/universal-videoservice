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

	"github.com/kanatovs/universal-videoservice/internal/meeting"
	"github.com/kanatovs/universal-videoservice/internal/project"
)

type meetingRepository struct {
	calls     int
	projectID string
	err       error
}

func (s *meetingRepository) CreateMeeting(ctx context.Context, value meeting.Meeting) (meeting.Meeting, error) {
	s.calls++
	s.projectID = value.ProjectID
	return value, s.err
}

func (s *meetingRepository) GetMeeting(ctx context.Context, projectID, id string) (meeting.Meeting, error) {
	s.calls++
	s.projectID = projectID
	return meeting.Meeting{}, s.err
}

func (s *meetingRepository) EndMeeting(ctx context.Context, projectID, id string) (meeting.Meeting, error) {
	s.calls++
	s.projectID = projectID
	return meeting.Meeting{ID: id, State: meeting.StateEnding}, s.err
}

func TestCreateMeetingRejectsInvalidBodiesBeforeStorage(t *testing.T) {
	for _, tc := range []struct {
		name, body, contentType string
		status                  int
	}{
		{"empty", "", "application/json", 400},
		{"missing title", `{}`, "application/json", 400},
		{"blank", `{"title":"  "}`, "application/json", 400},
		{"wrong type", `{"title":12}`, "application/json", 400},
		{"null", `{"title":null}`, "application/json", 400},
		{"unknown field", `{"title":"Meeting","project_id":"forged"}`, "application/json", 400},
		{"wrong casing", `{"Title":"Meeting"}`, "application/json", 400},
		{"duplicate", `{"title":"First","title":"Second"}`, "application/json", 400},
		{"multiple objects", `{"title":"First"} {"title":"Second"}`, "application/json", 400},
		{"truncated", `{"title":"Meeting"`, "application/json", 400},
		{"invalid UTF-8", "{\"title\":\"" + string([]byte{0xff}) + "\"}", "application/json", 400},
		{"control character", `{"title":"a\nb"}`, "application/json", 400},
		{"too long", `{"title":"` + strings.Repeat("a", 201) + `"}`, "application/json", 400},
		{"oversized", `{"title":"Meeting"}` + strings.Repeat(" ", maxMeetingBodyBytes), "application/json", 413},
		{"wrong content type", `{"title":"Meeting"}`, "text/plain", 415},
		{"missing content type", `{"title":"Meeting"}`, "", 415},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &meetingRepository{}
			handler := NewHandler(nil, func(context.Context, string) (project.Project, error) {
				return project.Project{ID: "prj_" + strings.Repeat("1", 32)}, nil
			}, meeting.NewService(store), nil, nil, nil)
			r := httptest.NewRequest(http.MethodPost, "/v1/meetings", strings.NewReader(tc.body))
			r.Header.Set("Authorization", "Bearer test-token")
			r.Header.Set("Content-Type", tc.contentType)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			var body map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != tc.status || store.calls != 0 || body["request_id"] == "" || body["request_id"] != w.Header().Get("X-Request-ID") || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("unsafe input handling: status=%d, storage calls=%d", w.Code, store.calls)
			}
		})
	}
}

func TestMeetingFailuresAreSafeAndScoped(t *testing.T) {
	projectID := "prj_" + strings.Repeat("1", 32)
	for _, tc := range []struct {
		failure error
		status  int
		code    string
	}{
		{meeting.ErrNotFound, 404, "not_found"},
		{meeting.ErrStorage, 503, "service_unavailable"},
		{errors.New("private database failure"), 503, "service_unavailable"},
		{context.Canceled, 503, "service_unavailable"},
	} {
		store := &meetingRepository{err: tc.failure}
		handler := NewHandler(nil, func(context.Context, string) (project.Project, error) {
			return project.Project{ID: projectID}, nil
		}, meeting.NewService(store), nil, nil, nil)
		r := httptest.NewRequest(http.MethodGet, "/v1/meetings/mtg_"+strings.Repeat("2", 32)+"?project_id=forged", nil)
		r.Header.Set("Authorization", "Bearer test-token")
		r.Header.Set("X-Project-ID", "forged")
		ctx, cancel := context.WithDeadline(r.Context(), time.Now().Add(time.Second))
		defer cancel()
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r.WithContext(ctx))
		var body map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != tc.status || body["code"] != tc.code || store.projectID != projectID || strings.Contains(w.Body.String(), "private") {
			t.Fatal("meeting error leaked details, lost scope or used an incorrect status")
		}
	}
}
