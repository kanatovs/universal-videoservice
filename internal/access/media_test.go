package access_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/access"
	"github.com/kanatovs/universal-videoservice/internal/media"
	"github.com/kanatovs/universal-videoservice/internal/meeting"
)

const attempt = "attempt-0000000001"

func TestMediaPolicy(t *testing.T) {
	for _, tc := range []struct {
		state           meeting.State
		role, admission string
		want            error
	}{
		{meeting.StateCreated, "organizer", "admitted", nil},
		{meeting.StateActive, "organizer", "admitted", nil},
		{meeting.StateActive, "participant", "admitted", nil},
		{meeting.StateCreated, "participant", "admitted", access.ErrMeetingNotActive},
		{meeting.StateActive, "participant", "waiting", access.ErrNotAdmitted},
		{meeting.StateActive, "participant", "rejected", access.ErrNotAdmitted},
		{meeting.StateActive, "participant", "removed", access.ErrNotAdmitted},
		{meeting.StateEnding, "organizer", "admitted", access.ErrClosed},
		{meeting.StateEnded, "organizer", "admitted", access.ErrClosed},
		{"unknown", "organizer", "admitted", access.ErrClosed},
	} {
		if err := access.CheckMediaPolicy(tc.state, tc.role, tc.admission); !errors.Is(err, tc.want) {
			t.Errorf("%s/%s/%s: got %v, want %v", tc.state, tc.role, tc.admission, err, tc.want)
		}
	}
}

type fakeClaims struct {
	results   []error
	requests  []access.MediaClaimRequest
	decisions []access.AdmissionRequest
}

func (f *fakeClaims) ClaimMedia(_ context.Context, request access.MediaClaimRequest) (access.Participant, error) {
	f.requests = append(f.requests, request)
	err := f.results[len(f.requests)-1]
	if err != nil {
		return access.Participant{}, err
	}
	return access.Participant{ID: "par_one", MeetingID: "mtg_one", DisplayName: "Organizer"}, nil
}

func (f *fakeClaims) DecideAdmission(_ context.Context, request access.AdmissionRequest) (access.Participant, error) {
	f.decisions = append(f.decisions, request)
	return access.Participant{ID: request.ParticipantID, Admission: string(request.Decision)}, nil
}

type fakeMedia struct {
	present              bool
	presenceErr, roomErr error
	presenceChecks       int
	room                 string
	grant                media.JoinGrant
}

func (f *fakeMedia) CreateRoom(_ context.Context, name string) (media.Room, error) {
	f.room = name
	return media.Room{Name: name}, f.roomErr
}

func (f *fakeMedia) ParticipantPresent(context.Context, string, string) (bool, error) {
	f.presenceChecks++
	return f.present, f.presenceErr
}

func (f *fakeMedia) IssueJoinToken(grant media.JoinGrant) (string, error) {
	f.grant = grant
	return "signed-token", nil
}

func TestMediaServiceIssuesServerBoundGrant(t *testing.T) {
	claims, provider := &fakeClaims{results: []error{nil}}, &fakeMedia{}
	before := time.Now()
	got, err := access.NewMediaService(claims, provider, "wss://media.example").Issue(context.Background(), access.SessionState{SessionID: "ses_one"}, attempt)
	if err != nil {
		t.Fatal(err)
	}
	if got.Token != "signed-token" || got.ServerURL != "wss://media.example" || got.ParticipantID != "par_one" {
		t.Fatal("media access lost server-selected values")
	}
	if got.ExpiresAt.After(time.Now().Add(media.JoinTokenLifetime)) || got.ExpiresAt.Before(before.Add(media.JoinTokenLifetime-time.Second)) {
		t.Fatal("reported expiry does not match the token lifetime")
	}
	want := media.JoinGrant{Room: "mtg_one", Identity: "par_one", DisplayName: "Organizer", CanPublish: true, CanSubscribe: true, CanPublishData: true}
	if provider.grant != want || provider.room != "mtg_one" || provider.presenceChecks != 0 || claims.requests[0].SessionID != "ses_one" {
		t.Fatal("grant was not bound to the claimed participant and meeting")
	}
}

func TestMediaServiceCompetingDevice(t *testing.T) {
	current := access.MediaClaim{AttemptID: "attempt-of-other-tab", ClaimedAt: time.Now()}
	held := &access.ClaimHeldError{Current: current}
	outage := errors.New("private upstream detail")
	for _, tc := range []struct {
		name       string
		results    []error
		media      fakeMedia
		wantActive bool
		wantErr    error
		wantClaims int
		wantChecks int
	}{
		{name: "still connecting", results: []error{&access.ClaimHeldError{Current: current, ConnectingFor: time.Second}}, wantActive: true, wantClaims: 1},
		{name: "present", results: []error{held}, media: fakeMedia{present: true}, wantActive: true, wantClaims: 1, wantChecks: 1},
		{name: "absent", results: []error{held, nil}, wantClaims: 2, wantChecks: 1},
		{name: "lost takeover race", results: []error{held, held}, wantActive: true, wantClaims: 2, wantChecks: 1},
		{name: "presence unknown", results: []error{held}, media: fakeMedia{presenceErr: outage}, wantErr: access.ErrMediaUnavailable, wantClaims: 1, wantChecks: 1},
		{name: "room unavailable", results: []error{nil}, media: fakeMedia{roomErr: outage}, wantErr: access.ErrMediaUnavailable, wantClaims: 1},
		{name: "closed meeting", results: []error{access.ErrClosed}, wantErr: access.ErrClosed, wantClaims: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims, provider := &fakeClaims{results: tc.results}, tc.media
			got, err := access.NewMediaService(claims, &provider, "").Issue(context.Background(), access.SessionState{}, attempt)
			var active *access.DeviceActiveError
			if errors.As(err, &active) != tc.wantActive || (!tc.wantActive && !errors.Is(err, tc.wantErr)) {
				t.Fatalf("unexpected error: %v", err)
			}
			if active != nil && active.RetryAfter <= 0 {
				t.Fatal("competing device has no retry delay")
			}
			if (err != nil) != (got.Token == "") {
				t.Fatal("token returned together with a failure")
			}
			if len(claims.requests) != tc.wantClaims || provider.presenceChecks != tc.wantChecks {
				t.Fatal("unexpected claim or presence calls")
			}
			if tc.wantClaims == 2 && *claims.requests[1].Replace != current {
				t.Fatal("takeover was not bound to the observed claim")
			}
		})
	}
}

func TestMediaServiceRejectsInvalidAttemptBeforeStorage(t *testing.T) {
	claims := &fakeClaims{}
	for _, value := range []string{"", "short", "contains spaces in it", "attempt-0000000001\n"} {
		if _, err := access.NewMediaService(claims, &fakeMedia{}, "").Issue(context.Background(), access.SessionState{}, value); !errors.Is(err, access.ErrInvalidInput) {
			t.Fatal("invalid attempt identifier was accepted")
		}
	}
	if len(claims.requests) != 0 {
		t.Fatal("invalid attempt reached storage")
	}
}
