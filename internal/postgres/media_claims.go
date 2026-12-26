package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kanatovs/universal-videoservice/internal/access"
	"github.com/kanatovs/universal-videoservice/internal/meeting"
)

// ClaimMedia grants one connection attempt ownership of a participant's media access.
func (s *AccessStore) ClaimMedia(ctx context.Context, request access.MediaClaimRequest) (access.Participant, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return access.Participant{}, accessError(err)
	}
	defer rollbackAccess(tx)
	// The meeting lock serializes claims with each other and with state changes.
	var state meeting.State
	err = tx.QueryRow(ctx, `SELECT state FROM app.meetings WHERE project_id=$1 AND id=$2 FOR UPDATE`,
		request.ProjectID, request.MeetingID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return access.Participant{}, access.ErrUnauthorized
	}
	if err != nil {
		return access.Participant{}, accessError(err)
	}
	// The session may have expired or been revoked since it was authenticated.
	var participant access.Participant
	err = tx.QueryRow(ctx, `SELECT p.id,p.meeting_id,p.display_name,p.role,p.admission
		FROM app.participant_sessions s JOIN app.participants p
		ON p.project_id=s.project_id AND p.meeting_id=s.meeting_id AND p.id=s.participant_id
		WHERE s.id=$1 AND s.project_id=$2 AND s.meeting_id=$3 AND s.participant_id=$4
		AND s.revoked_at IS NULL AND s.expires_at>clock_timestamp()`,
		request.SessionID, request.ProjectID, request.MeetingID, request.ParticipantID).
		Scan(&participant.ID, &participant.MeetingID, &participant.DisplayName, &participant.Role, &participant.Admission)
	if errors.Is(err, pgx.ErrNoRows) {
		return access.Participant{}, access.ErrUnauthorized
	}
	if err != nil {
		return access.Participant{}, accessError(err)
	}
	if err := access.CheckMediaPolicy(state, participant.Role, participant.Admission); err != nil {
		return access.Participant{}, err
	}
	var current access.MediaClaim
	var age float64
	err = tx.QueryRow(ctx, `SELECT attempt_id,claimed_at,EXTRACT(EPOCH FROM clock_timestamp()-claimed_at)::float8
		FROM app.media_claims WHERE participant_id=$1`, participant.ID).
		Scan(&current.AttemptID, &current.ClaimedAt, &age)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return access.Participant{}, accessError(err)
	}
	if err == nil && current.AttemptID != request.AttemptID && !sameClaim(request.Replace, current) {
		remaining := access.MediaConnectWindow - time.Duration(age*float64(time.Second))
		return access.Participant{}, &access.ClaimHeldError{Current: current, ConnectingFor: max(0, remaining)}
	}
	_, err = tx.Exec(ctx, `INSERT INTO app.media_claims (participant_id,project_id,meeting_id,attempt_id,claimed_at)
		VALUES ($1,$2,$3,$4,clock_timestamp())
		ON CONFLICT (participant_id) DO UPDATE SET attempt_id=EXCLUDED.attempt_id, claimed_at=EXCLUDED.claimed_at`,
		participant.ID, request.ProjectID, request.MeetingID, request.AttemptID)
	if err != nil {
		return access.Participant{}, accessError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return access.Participant{}, accessError(err)
	}
	return participant, nil
}

func sameClaim(expected *access.MediaClaim, current access.MediaClaim) bool {
	return expected != nil && expected.AttemptID == current.AttemptID && expected.ClaimedAt.Equal(current.ClaimedAt)
}
