package access

import (
	"context"
	"errors"
	"strings"
	"time"
)

// MaxWaitingGuests bounds one meeting's lobby, so the waiting list needs no paging.
const MaxWaitingGuests = 100

var (
	ErrInvitationNotFound  = errors.New("invitation not found")
	ErrParticipantNotFound = errors.New("participant not found")
	ErrLobbyFull           = errors.New("meeting lobby is full")
	ErrOrganizerRequired   = errors.New("operation requires the meeting organizer")
	ErrOrganizerAbsent     = errors.New("organizer is not connected to the meeting")
	ErrAdmissionConflict   = errors.New("participant already has a different admission decision")
)

type InvitationGrant struct {
	ProjectID  string
	MeetingID  string
	Invitation Credential
}

type IssuedInvitation struct {
	ID        string
	Token     string
	CreatedAt time.Time
	ExpiresAt time.Time
}

type GuestGrant struct {
	Invitation    Credential
	Session       Credential
	ParticipantID string
	DisplayName   string
}

func (s *Service) CreateInvitation(ctx context.Context, projectID, meetingID string) (IssuedInvitation, error) {
	if !validID(projectID, "prj_") || !validID(meetingID, "mtg_") {
		return IssuedInvitation{}, ErrInvalidInput
	}
	credential, token, err := newCredential("inv_")
	if err != nil {
		return IssuedInvitation{}, err
	}
	createdAt, expiresAt, err := s.repository.CreateInvitation(ctx, InvitationGrant{projectID, meetingID, credential})
	if err != nil {
		return IssuedInvitation{}, err
	}
	return IssuedInvitation{ID: credential.ID, Token: token, CreatedAt: createdAt, ExpiresAt: expiresAt}, nil
}

// RevokeInvitation blocks new exchanges. Guests who already used it are unaffected.
func (s *Service) RevokeInvitation(ctx context.Context, projectID, meetingID, invitationID string) error {
	if !validID(projectID, "prj_") || !validID(meetingID, "mtg_") || !validID(invitationID, "inv_") {
		return ErrInvalidInput
	}
	return s.repository.RevokeInvitation(ctx, projectID, meetingID, invitationID)
}

// ExchangeInvitation always creates a new waiting participant: a name is not an identity.
func (s *Service) ExchangeInvitation(ctx context.Context, token, displayName string) (IssuedSession, error) {
	displayName = strings.TrimSpace(displayName)
	if !validText(displayName, 100) {
		return IssuedSession{}, ErrInvalidInput
	}
	invitation, err := parseCredential(token, "inv_")
	if err != nil {
		return IssuedSession{}, err
	}
	participantID, err := newID("par_")
	if err != nil {
		return IssuedSession{}, err
	}
	session, secret, err := newCredential("ses_")
	if err != nil {
		return IssuedSession{}, err
	}
	state, err := s.repository.ExchangeInvitation(ctx, GuestGrant{invitation, session, participantID, displayName})
	if err != nil {
		return IssuedSession{}, err
	}
	return IssuedSession{Token: secret, State: state}, nil
}

func (s *Service) ListWaiting(ctx context.Context, session SessionState, meetingID string) ([]Participant, error) {
	if err := requireOrganizer(session, meetingID); err != nil {
		return nil, err
	}
	return s.repository.ListWaiting(ctx, session.ProjectID, session.Meeting.ID)
}

// requireOrganizer hides other meetings before it reveals anything about roles.
func requireOrganizer(session SessionState, meetingID string) error {
	if !validID(meetingID, "mtg_") {
		return ErrInvalidInput
	}
	if session.Meeting.ID != meetingID {
		return ErrNotFound
	}
	if session.Participant.Role != "organizer" {
		return ErrOrganizerRequired
	}
	return nil
}
