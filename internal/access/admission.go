package access

import "context"

type AdmissionDecision string

const (
	DecisionAdmit  AdmissionDecision = "admitted"
	DecisionReject AdmissionDecision = "rejected"
)

type AdmissionRequest struct {
	ProjectID     string
	MeetingID     string
	SessionID     string // organizer session, rechecked with the decision
	OrganizerID   string
	ParticipantID string
	Decision      AdmissionDecision
}

// DecideAdmission requires the organizer to be in the call right now. The network
// check stays outside the transaction, so the organizer may still disconnect just
// before the decision is stored; such a decision stands.
func (s *MediaService) DecideAdmission(ctx context.Context, session SessionState, meetingID, participantID string, decision AdmissionDecision) (Participant, error) {
	if !validID(participantID, "par_") || (decision != DecisionAdmit && decision != DecisionReject) {
		return Participant{}, ErrInvalidInput
	}
	if err := requireOrganizer(session, meetingID); err != nil {
		return Participant{}, err
	}
	present, err := s.provider.ParticipantPresent(ctx, meetingID, session.Participant.ID)
	if err != nil {
		return Participant{}, mediaFailure(err)
	}
	if !present {
		return Participant{}, ErrOrganizerAbsent
	}
	return s.repository.DecideAdmission(ctx, AdmissionRequest{
		ProjectID: session.ProjectID, MeetingID: meetingID, SessionID: session.SessionID,
		OrganizerID: session.Participant.ID, ParticipantID: participantID, Decision: decision,
	})
}
