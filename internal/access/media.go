package access

import (
	"context"
	"errors"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/media"
	"github.com/kanatovs/universal-videoservice/internal/meeting"
)

// MediaConnectWindow gives a new claim time to appear in LiveKit. Until it ends,
// absence from the room does not mean that the owning tab is gone.
const MediaConnectWindow = 20 * time.Second

const presenceRetryAfter = 5 * time.Second

var (
	ErrNotAdmitted      = errors.New("participant is not admitted to media")
	ErrMeetingNotActive = errors.New("meeting is not active yet")
	ErrMediaUnavailable = errors.New("media access is unavailable")
)

// DeviceActiveError rejects a competing connection attempt of one participant.
type DeviceActiveError struct {
	RetryAfter time.Duration
}

func (e *DeviceActiveError) Error() string { return "participant already has an active device" }

// MediaClaim identifies one observed version of a participant's claim.
type MediaClaim struct {
	AttemptID string
	ClaimedAt time.Time
}

// ClaimHeldError reports a different attempt that owns the claim.
// ConnectingFor is positive while that attempt may still be connecting.
type ClaimHeldError struct {
	Current       MediaClaim
	ConnectingFor time.Duration
}

func (e *ClaimHeldError) Error() string { return "media claim is held by another attempt" }

type MediaClaimRequest struct {
	ProjectID     string
	MeetingID     string
	ParticipantID string
	SessionID     string
	AttemptID     string
	// Replace permits a takeover only while the stored claim still equals it.
	Replace *MediaClaim
}

// MediaRepository rechecks the caller's session and the meeting state atomically
// with each change. ClaimMedia also applies CheckMediaPolicy.
type MediaRepository interface {
	ClaimMedia(context.Context, MediaClaimRequest) (Participant, error)
	DecideAdmission(context.Context, AdmissionRequest) (Participant, error)
}

type MediaProvider interface {
	CreateRoom(context.Context, string) (media.Room, error)
	ParticipantPresent(ctx context.Context, room, identity string) (bool, error)
	IssueJoinToken(media.JoinGrant) (string, error)
}

type MediaAccess struct {
	ServerURL     string
	Token         string
	ExpiresAt     time.Time
	ParticipantID string
}

type MediaService struct {
	repository MediaRepository
	provider   MediaProvider
	serverURL  string
}

func NewMediaService(repository MediaRepository, provider MediaProvider, serverURL string) *MediaService {
	return &MediaService{repository: repository, provider: provider, serverURL: serverURL}
}

// CheckMediaPolicy decides who may receive a new media credential.
func CheckMediaPolicy(state meeting.State, role, admission string) error {
	if state != meeting.StateCreated && state != meeting.StateActive {
		return ErrClosed
	}
	if admission != "admitted" {
		return ErrNotAdmitted
	}
	// Only the organizer may enter a meeting that has not started.
	if state == meeting.StateCreated && role != "organizer" {
		return ErrMeetingNotActive
	}
	return nil
}

func (s *MediaService) Issue(ctx context.Context, session SessionState, attemptID string) (MediaAccess, error) {
	if !validAttemptID(attemptID) {
		return MediaAccess{}, ErrInvalidInput
	}
	participant, err := s.claim(ctx, MediaClaimRequest{
		ProjectID: session.ProjectID, MeetingID: session.Meeting.ID,
		ParticipantID: session.Participant.ID, SessionID: session.SessionID, AttemptID: attemptID,
	})
	if err != nil {
		return MediaAccess{}, err
	}
	// Opaque meeting and participant IDs are the media room name and identity.
	if _, err := s.provider.CreateRoom(ctx, participant.MeetingID); err != nil {
		return MediaAccess{}, mediaFailure(err)
	}
	// Taken before signing, so the reported expiry is never later than the real one.
	expiresAt := time.Now().Add(media.JoinTokenLifetime).Truncate(time.Second)
	token, err := s.provider.IssueJoinToken(media.JoinGrant{
		Room: participant.MeetingID, Identity: participant.ID, DisplayName: participant.DisplayName,
		CanPublish: true, CanSubscribe: true, CanPublishData: true,
	})
	if err != nil {
		return MediaAccess{}, mediaFailure(err)
	}
	return MediaAccess{ServerURL: s.serverURL, Token: token, ExpiresAt: expiresAt, ParticipantID: participant.ID}, nil
}

func (s *MediaService) claim(ctx context.Context, request MediaClaimRequest) (Participant, error) {
	participant, err := s.repository.ClaimMedia(ctx, request)
	var held *ClaimHeldError
	if !errors.As(err, &held) {
		return participant, err
	}
	if held.ConnectingFor > 0 {
		return Participant{}, &DeviceActiveError{RetryAfter: held.ConnectingFor}
	}
	// The network call stays outside the transaction. Replace detects a claim
	// that changed while presence was being checked.
	present, err := s.provider.ParticipantPresent(ctx, request.MeetingID, request.ParticipantID)
	if err != nil {
		return Participant{}, mediaFailure(err)
	}
	if present {
		return Participant{}, &DeviceActiveError{RetryAfter: presenceRetryAfter}
	}
	request.Replace = &held.Current
	participant, err = s.repository.ClaimMedia(ctx, request)
	if errors.As(err, &held) {
		return Participant{}, &DeviceActiveError{RetryAfter: max(held.ConnectingFor, time.Second)}
	}
	return participant, err
}

func mediaFailure(err error) error {
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	return ErrMediaUnavailable
}

func validAttemptID(value string) bool {
	if len(value) < 16 || len(value) > 128 {
		return false
	}
	for _, character := range value {
		if !(character >= 'a' && character <= 'z') && !(character >= 'A' && character <= 'Z') &&
			!(character >= '0' && character <= '9') && character != '_' && character != '-' {
			return false
		}
	}
	return true
}
