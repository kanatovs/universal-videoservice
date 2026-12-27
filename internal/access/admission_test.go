package access_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/kanatovs/universal-videoservice/internal/access"
)

func TestDecideAdmissionRequiresPresentOrganizer(t *testing.T) {
	own, guest := "mtg_"+strings.Repeat("1", 32), "par_"+strings.Repeat("2", 32)
	for _, tc := range []struct {
		name             string
		role, meeting    string
		participant      string
		decision         access.AdmissionDecision
		media            fakeMedia
		want             error
		wantPresenceCall bool
	}{
		{"admit", "organizer", own, guest, access.DecisionAdmit, fakeMedia{present: true}, nil, true},
		{"reject", "organizer", own, guest, access.DecisionReject, fakeMedia{present: true}, nil, true},
		{"organizer absent", "organizer", own, guest, access.DecisionAdmit, fakeMedia{}, access.ErrOrganizerAbsent, true},
		{"presence unknown", "organizer", own, guest, access.DecisionAdmit, fakeMedia{present: true, presenceErr: errors.New("private")}, access.ErrMediaUnavailable, true},
		{"guest decides", "participant", own, guest, access.DecisionAdmit, fakeMedia{present: true}, access.ErrOrganizerRequired, false},
		{"other meeting", "organizer", "mtg_" + strings.Repeat("3", 32), guest, access.DecisionAdmit, fakeMedia{present: true}, access.ErrNotFound, false},
		{"malformed target", "organizer", own, "forged", access.DecisionAdmit, fakeMedia{present: true}, access.ErrInvalidInput, false},
		{"unknown decision", "organizer", own, guest, "removed", fakeMedia{present: true}, access.ErrInvalidInput, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session := access.SessionState{SessionID: "ses_one", ProjectID: "prj_one", Participant: access.Participant{ID: "par_host", Role: tc.role}}
			session.Meeting.ID = own
			store, provider := &fakeClaims{}, tc.media
			got, err := access.NewMediaService(store, &provider, "").DecideAdmission(context.Background(), session, tc.meeting, tc.participant, tc.decision)
			if !errors.Is(err, tc.want) || (provider.presenceChecks == 1) != tc.wantPresenceCall {
				t.Fatalf("got %v after %d presence checks", err, provider.presenceChecks)
			}
			if tc.want != nil {
				if len(store.decisions) != 0 {
					t.Fatal("refused decision reached storage")
				}
				return
			}
			want := access.AdmissionRequest{ProjectID: "prj_one", MeetingID: own, SessionID: "ses_one", OrganizerID: "par_host", ParticipantID: guest, Decision: tc.decision}
			if len(store.decisions) != 1 || store.decisions[0] != want || got.Admission != string(tc.decision) {
				t.Fatal("decision was not bound to the authenticated session")
			}
		})
	}
}
