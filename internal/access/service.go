package access

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/kanatovs/universal-videoservice/internal/meeting"
)

var (
	ErrInvalidInput      = errors.New("invalid access input")
	ErrNotFound          = errors.New("meeting not found")
	ErrClosed            = errors.New("meeting is closed to new access")
	ErrOrganizerConflict = errors.New("meeting already has a different organizer")
	ErrUnauthorized      = errors.New("invalid access credential")
	ErrStorage           = errors.New("access storage operation failed")
)

type OrganizerInput struct {
	ProjectID       string
	MeetingID       string
	ExternalSubject string
	DisplayName     string
}

// Credential contains only a public lookup ID and a digest, never the secret.
type Credential struct {
	ID     string
	Digest [sha256.Size]byte
}

type OrganizerGrant struct {
	OrganizerInput
	ParticipantID string
	Ticket        Credential
}

type Participant struct {
	ID          string
	MeetingID   string
	DisplayName string
	Role        string
	Admission   string
}

type SessionState struct {
	SessionID   string
	ProjectID   string
	Participant Participant
	Meeting     meeting.Meeting
	ExpiresAt   time.Time
}

type IssuedTicket struct {
	Token     string
	ExpiresAt time.Time
}

type IssuedSession struct {
	Token string
	State SessionState
}

// Repository operations enforce atomic credential validation and state changes.
type Repository interface {
	IssueOrganizerTicket(context.Context, OrganizerGrant) (time.Time, error)
	ExchangeOrganizerTicket(context.Context, Credential, Credential) (SessionState, error)
	ReadSession(context.Context, Credential) (SessionState, error)
	CreateInvitation(context.Context, InvitationGrant) (createdAt, expiresAt time.Time, err error)
	RevokeInvitation(ctx context.Context, projectID, meetingID, invitationID string) error
	ExchangeInvitation(context.Context, GuestGrant) (SessionState, error)
	ListWaiting(ctx context.Context, projectID, meetingID string) ([]Participant, error)
}

type Service struct {
	repository Repository
}

func NewService(repository Repository) *Service {
	return &Service{repository: repository}
}

func (s *Service) IssueOrganizer(ctx context.Context, input OrganizerInput) (IssuedTicket, error) {
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	if !validID(input.ProjectID, "prj_") || !validID(input.MeetingID, "mtg_") ||
		!validText(input.DisplayName, 100) || !validText(input.ExternalSubject, 256) ||
		strings.TrimSpace(input.ExternalSubject) != input.ExternalSubject {
		return IssuedTicket{}, ErrInvalidInput
	}
	participantID, err := newID("par_")
	if err != nil {
		return IssuedTicket{}, err
	}
	credential, token, err := newCredential("otk_")
	if err != nil {
		return IssuedTicket{}, err
	}
	expiresAt, err := s.repository.IssueOrganizerTicket(ctx, OrganizerGrant{input, participantID, credential})
	if err != nil {
		return IssuedTicket{}, err
	}
	return IssuedTicket{Token: token, ExpiresAt: expiresAt}, nil
}

func (s *Service) ExchangeOrganizer(ctx context.Context, token string) (IssuedSession, error) {
	ticket, err := parseCredential(token, "otk_")
	if err != nil {
		return IssuedSession{}, err
	}
	session, secret, err := newCredential("ses_")
	if err != nil {
		return IssuedSession{}, err
	}
	state, err := s.repository.ExchangeOrganizerTicket(ctx, ticket, session)
	if err != nil {
		return IssuedSession{}, err
	}
	return IssuedSession{Token: secret, State: state}, nil
}

func (s *Service) AuthenticateSession(ctx context.Context, token string) (SessionState, error) {
	credential, err := parseCredential(token, "ses_")
	if err != nil {
		return SessionState{}, err
	}
	return s.repository.ReadSession(ctx, credential)
}

func newCredential(prefix string) (Credential, string, error) {
	id, err := newID(prefix)
	if err != nil {
		return Credential{}, "", err
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return Credential{}, "", ErrStorage
	}
	token := id + "." + hex.EncodeToString(secret[:])
	return Credential{ID: id, Digest: sha256.Sum256([]byte(token))}, token, nil
}

func parseCredential(token, prefix string) (Credential, error) {
	if len(token) != 101 {
		return Credential{}, ErrUnauthorized
	}
	id, secret, ok := strings.Cut(token, ".")
	if !ok || !validID(id, prefix) || len(secret) != 64 || !lowerHex(secret) {
		return Credential{}, ErrUnauthorized
	}
	return Credential{ID: id, Digest: sha256.Sum256([]byte(token))}, nil
}

func newID(prefix string) (string, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", ErrStorage
	}
	return prefix + hex.EncodeToString(value[:]), nil
}

func validID(value, prefix string) bool {
	return len(value) == len(prefix)+32 && strings.HasPrefix(value, prefix) && lowerHex(value[len(prefix):])
}

func lowerHex(value string) bool {
	for _, character := range value {
		if !(character >= '0' && character <= '9') && !(character >= 'a' && character <= 'f') {
			return false
		}
	}
	return true
}

func validText(value string, limit int) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) < 1 || utf8.RuneCountInString(value) > limit {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}
