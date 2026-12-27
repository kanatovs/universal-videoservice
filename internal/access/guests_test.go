package access

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
)

func TestInvitationExchangeValidatesBeforeStorage(t *testing.T) {
	token := "inv_" + strings.Repeat("1", 32) + "." + strings.Repeat("a", 64)
	for _, tc := range []struct {
		token, name string
		want        error
	}{
		{token, "  ", ErrInvalidInput},
		{token, strings.Repeat("x", 101), ErrInvalidInput},
		{token, "a\nb", ErrInvalidInput},
		{"otk_" + token[4:], "Guest", ErrUnauthorized},
		{"", "Guest", ErrUnauthorized},
	} {
		store := &repositoryStub{}
		if _, err := NewService(store).ExchangeInvitation(context.Background(), tc.token, tc.name); !errors.Is(err, tc.want) || store.calls != 0 {
			t.Errorf("name %q: got %v after %d storage calls, want %v", tc.name, err, store.calls, tc.want)
		}
	}
	store := &repositoryStub{}
	issued, err := NewService(store).ExchangeInvitation(context.Background(), token, "  Guest 🙂 ")
	if err != nil || store.guest.DisplayName != "Guest 🙂" || !validID(store.guest.ParticipantID, "par_") ||
		store.guest.Invitation.Digest != sha256.Sum256([]byte(token)) || store.guest.Session.Digest != sha256.Sum256([]byte(issued.Token)) {
		t.Fatal("guest grant was not built from the validated input")
	}
	store.err = ErrLobbyFull
	if issued, err := NewService(store).ExchangeInvitation(context.Background(), token, "Guest"); !errors.Is(err, ErrLobbyFull) || issued.Token != "" {
		t.Fatal("failed exchange exposed a session")
	}
}

func TestListWaitingRequiresOrganizerOfThisMeeting(t *testing.T) {
	own, other := "mtg_"+strings.Repeat("1", 32), "mtg_"+strings.Repeat("2", 32)
	for _, tc := range []struct {
		role, meetingID string
		want            error
	}{
		{"organizer", own, nil},
		{"organizer", other, ErrNotFound},
		{"organizer", "forged", ErrInvalidInput},
		{"participant", own, ErrOrganizerRequired},
		{"participant", other, ErrNotFound},
	} {
		session := SessionState{Participant: Participant{Role: tc.role}}
		session.Meeting.ID = own
		store := &repositoryStub{}
		_, err := NewService(store).ListWaiting(context.Background(), session, tc.meetingID)
		if !errors.Is(err, tc.want) || (store.calls == 1) != (tc.want == nil) {
			t.Errorf("%s %s: got %v, want %v", tc.role, tc.meetingID, err, tc.want)
		}
	}
}
