package access

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
	"time"
)

type repositoryStub struct {
	calls int
	grant OrganizerGrant
	guest GuestGrant
	err   error
}

func (r *repositoryStub) IssueOrganizerTicket(ctx context.Context, grant OrganizerGrant) (time.Time, error) {
	r.calls++
	r.grant = grant
	return time.Now().Add(time.Minute), r.err
}

func (r *repositoryStub) ExchangeOrganizerTicket(context.Context, Credential, Credential) (SessionState, error) {
	r.calls++
	return SessionState{}, r.err
}

func (r *repositoryStub) ReadSession(context.Context, Credential) (SessionState, error) {
	r.calls++
	return SessionState{}, r.err
}

func (r *repositoryStub) CreateInvitation(context.Context, InvitationGrant) (time.Time, time.Time, error) {
	r.calls++
	return time.Time{}, time.Time{}, r.err
}

func (r *repositoryStub) RevokeInvitation(context.Context, string, string, string) error {
	r.calls++
	return r.err
}

func (r *repositoryStub) ExchangeInvitation(_ context.Context, grant GuestGrant) (SessionState, error) {
	r.calls++
	r.guest = grant
	return SessionState{}, r.err
}

func (r *repositoryStub) ListWaiting(context.Context, string, string) ([]Participant, error) {
	r.calls++
	return nil, r.err
}

func TestIssueOrganizerValidatesAndReturnsSecretOnlyAfterPersistence(t *testing.T) {
	input := OrganizerInput{"prj_" + strings.Repeat("1", 32), "mtg_" + strings.Repeat("2", 32), "user-1", "  Organizer 🙂  "}
	for _, failure := range []error{nil, ErrStorage, context.Canceled} {
		store := &repositoryStub{err: failure}
		issued, err := NewService(store).IssueOrganizer(context.Background(), input)
		if !errors.Is(err, failure) || store.grant.DisplayName != "Organizer 🙂" || store.grant.ExternalSubject != input.ExternalSubject || !validID(store.grant.ParticipantID, "par_") {
			t.Fatal("organizer issuance lost validation or error identity")
		}
		if failure != nil {
			if issued != (IssuedTicket{}) {
				t.Fatal("failed issuance exposed a credential")
			}
			continue
		}
		if sha256.Sum256([]byte(issued.Token)) != store.grant.Ticket.Digest || !strings.HasPrefix(issued.Token, store.grant.Ticket.ID+".") {
			t.Fatal("persisted ticket digest does not match the issued credential")
		}
	}
	for _, change := range []func(*OrganizerInput){
		func(v *OrganizerInput) { v.ProjectID = "forged" },
		func(v *OrganizerInput) { v.MeetingID = "forged" },
		func(v *OrganizerInput) { v.ExternalSubject = " user-1" },
		func(v *OrganizerInput) { v.ExternalSubject = strings.Repeat("x", 257) },
		func(v *OrganizerInput) { v.DisplayName = " " },
		func(v *OrganizerInput) { v.DisplayName = "a\nb" },
	} {
		invalid := input
		change(&invalid)
		store := &repositoryStub{}
		if _, err := NewService(store).IssueOrganizer(context.Background(), invalid); !errors.Is(err, ErrInvalidInput) || store.calls != 0 {
			t.Fatal("invalid organizer data reached storage")
		}
	}
}

func TestCredentialClassesCannotSubstituteForEachOther(t *testing.T) {
	for _, prefix := range []string{"otk_", "ses_", "key_", "bad_"} {
		for _, exchange := range []bool{false, true} {
			store := &repositoryStub{err: ErrStorage}
			service := NewService(store)
			token := prefix + strings.Repeat("1", 32) + "." + strings.Repeat("a", 64)
			var err error
			if exchange {
				issued, failure := service.ExchangeOrganizer(context.Background(), token)
				err = failure
				if issued.Token != "" {
					t.Fatal("failed exchange exposed a new session")
				}
			} else {
				_, err = service.AuthenticateSession(context.Background(), token)
			}
			allowed := (exchange && prefix == "otk_") || (!exchange && prefix == "ses_")
			if allowed && (!errors.Is(err, ErrStorage) || store.calls != 1) {
				t.Fatal("correct credential class did not reach its storage boundary")
			}
			if !allowed && (!errors.Is(err, ErrUnauthorized) || store.calls != 0) {
				t.Fatal("a different credential class was accepted")
			}
		}
	}
	for _, token := range []string{"", "malformed", "ses_" + strings.Repeat("1", 32) + "." + strings.Repeat("A", 64)} {
		store := &repositoryStub{}
		if _, err := NewService(store).AuthenticateSession(context.Background(), token); !errors.Is(err, ErrUnauthorized) || store.calls != 0 {
			t.Fatal("malformed session reached storage")
		}
	}
}
