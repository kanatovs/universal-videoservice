package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kanatovs/universal-videoservice/internal/access"
)

func (s *AccessStore) CreateInvitation(ctx context.Context, grant access.InvitationGrant) (createdAt, expiresAt time.Time, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return time.Time{}, time.Time{}, accessError(err)
	}
	defer rollbackAccess(tx)
	state, err := lockMeeting(ctx, tx, grant.ProjectID, grant.MeetingID)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if !openMeeting(state) {
		return time.Time{}, time.Time{}, access.ErrClosed
	}
	err = tx.QueryRow(ctx, `WITH stamp AS MATERIALIZED (SELECT clock_timestamp() AS now)
		INSERT INTO app.invitations (id,project_id,meeting_id,secret_hash,created_at,expires_at)
		SELECT $1,$2,$3,$4,now,now+interval '24 hours' FROM stamp RETURNING created_at,expires_at`,
		grant.Invitation.ID, grant.ProjectID, grant.MeetingID, grant.Invitation.Digest[:]).Scan(&createdAt, &expiresAt)
	if err != nil {
		return time.Time{}, time.Time{}, accessError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return time.Time{}, time.Time{}, accessError(err)
	}
	return createdAt, expiresAt, nil
}

// RevokeInvitation keeps the first revocation time when it is repeated.
func (s *AccessStore) RevokeInvitation(ctx context.Context, projectID, meetingID, invitationID string) error {
	result, err := s.pool.Exec(ctx, `UPDATE app.invitations SET revoked_at=COALESCE(revoked_at,clock_timestamp())
		WHERE project_id=$1 AND meeting_id=$2 AND id=$3`, projectID, meetingID, invitationID)
	if err != nil {
		return accessError(err)
	}
	if result.RowsAffected() == 0 {
		return access.ErrInvitationNotFound
	}
	return nil
}

func (s *AccessStore) ExchangeInvitation(ctx context.Context, grant access.GuestGrant) (access.SessionState, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return access.SessionState{}, accessError(err)
	}
	defer rollbackAccess(tx)
	var projectID, meetingID string
	var stored []byte
	err = tx.QueryRow(ctx, `SELECT project_id,meeting_id,secret_hash FROM app.invitations WHERE id=$1`, grant.Invitation.ID).
		Scan(&projectID, &meetingID, &stored)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return access.SessionState{}, accessError(err)
	}
	// Check the secret before locking: a guessed ID must not block the meeting.
	if !matchesAccessDigest(grant.Invitation.Digest, stored) {
		return access.SessionState{}, access.ErrUnauthorized
	}
	state, err := lockMeeting(ctx, tx, projectID, meetingID)
	if err != nil {
		return access.SessionState{}, err
	}
	if !openMeeting(state) {
		return access.SessionState{}, access.ErrUnauthorized
	}
	// Evaluated after the lock wait. The row lock orders the exchange with revocation.
	var valid bool
	err = tx.QueryRow(ctx, `SELECT revoked_at IS NULL AND expires_at>clock_timestamp()
		FROM app.invitations WHERE id=$1 FOR SHARE`, grant.Invitation.ID).Scan(&valid)
	if err != nil {
		return access.SessionState{}, accessError(err)
	}
	if !valid {
		return access.SessionState{}, access.ErrUnauthorized
	}
	var waiting int
	err = tx.QueryRow(ctx, `SELECT count(*) FROM app.participants p WHERE `+waitingGuest, projectID, meetingID).Scan(&waiting)
	if err != nil {
		return access.SessionState{}, accessError(err)
	}
	if waiting >= access.MaxWaitingGuests {
		return access.SessionState{}, access.ErrLobbyFull
	}
	_, err = tx.Exec(ctx, `INSERT INTO app.participants (id,project_id,meeting_id,display_name,role,admission)
		VALUES ($1,$2,$3,$4,'participant','waiting')`, grant.ParticipantID, projectID, meetingID, grant.DisplayName)
	if err != nil {
		return access.SessionState{}, accessError(err)
	}
	result, err := insertSession(ctx, tx, grant.Session, projectID, meetingID, grant.ParticipantID)
	if err != nil {
		return access.SessionState{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return access.SessionState{}, accessError(err)
	}
	return result, nil
}

// waitingGuest skips guests whose session ended: they can no longer enter.
const waitingGuest = `p.project_id=$1 AND p.meeting_id=$2 AND p.role='participant' AND p.admission='waiting'
	AND EXISTS (SELECT 1 FROM app.participant_sessions s WHERE s.participant_id=p.id
	AND s.revoked_at IS NULL AND s.expires_at>clock_timestamp())`

func (s *AccessStore) ListWaiting(ctx context.Context, projectID, meetingID string) ([]access.Participant, error) {
	rows, err := s.pool.Query(ctx, `SELECT p.id,p.meeting_id,p.display_name,p.role,p.admission
		FROM app.participants p WHERE `+waitingGuest+` ORDER BY p.created_at,p.id LIMIT $3`,
		projectID, meetingID, access.MaxWaitingGuests)
	if err != nil {
		return nil, accessError(err)
	}
	guests, err := pgx.CollectRows(rows, pgx.RowToStructByPos[access.Participant])
	if err != nil {
		return nil, accessError(err)
	}
	return guests, nil
}

// DecideAdmission stores one final decision. The caller has just confirmed the
// organizer's media presence, which also activates a meeting that has not started.
func (s *AccessStore) DecideAdmission(ctx context.Context, request access.AdmissionRequest) (access.Participant, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return access.Participant{}, accessError(err)
	}
	defer rollbackAccess(tx)
	// The meeting lock serializes decisions with each other and with state changes.
	state, err := lockMeeting(ctx, tx, request.ProjectID, request.MeetingID)
	if err != nil {
		return access.Participant{}, err
	}
	// The session may have expired or been revoked since it was authenticated.
	var organizer bool
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app.participant_sessions s JOIN app.participants p
		ON p.project_id=s.project_id AND p.meeting_id=s.meeting_id AND p.id=s.participant_id
		WHERE s.id=$1 AND s.project_id=$2 AND s.meeting_id=$3 AND s.participant_id=$4 AND p.role='organizer'
		AND s.revoked_at IS NULL AND s.expires_at>clock_timestamp())`,
		request.SessionID, request.ProjectID, request.MeetingID, request.OrganizerID).Scan(&organizer)
	if err != nil {
		return access.Participant{}, accessError(err)
	}
	if !organizer {
		return access.Participant{}, access.ErrUnauthorized
	}
	if !openMeeting(state) {
		return access.Participant{}, access.ErrClosed
	}
	var guest access.Participant
	err = tx.QueryRow(ctx, `SELECT id,meeting_id,display_name,role,admission FROM app.participants
		WHERE project_id=$1 AND meeting_id=$2 AND id=$3 AND role='participant'`,
		request.ProjectID, request.MeetingID, request.ParticipantID).
		Scan(&guest.ID, &guest.MeetingID, &guest.DisplayName, &guest.Role, &guest.Admission)
	if errors.Is(err, pgx.ErrNoRows) {
		return access.Participant{}, access.ErrParticipantNotFound
	}
	if err != nil {
		return access.Participant{}, accessError(err)
	}
	if guest.Admission == string(request.Decision) {
		return guest, nil
	}
	if guest.Admission != "waiting" {
		return access.Participant{}, access.ErrAdmissionConflict
	}
	_, err = tx.Exec(ctx, `UPDATE app.meetings SET state='active',activated_at=clock_timestamp()
		WHERE project_id=$1 AND id=$2 AND state='created'`, request.ProjectID, request.MeetingID)
	if err != nil {
		return access.Participant{}, accessError(err)
	}
	guest.Admission = string(request.Decision)
	_, err = tx.Exec(ctx, `UPDATE app.participants SET admission=$1 WHERE id=$2`, guest.Admission, guest.ID)
	if err != nil {
		return access.Participant{}, accessError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return access.Participant{}, accessError(err)
	}
	return guest, nil
}

func lockMeeting(ctx context.Context, tx pgx.Tx, projectID, meetingID string) (string, error) {
	var state string
	err := tx.QueryRow(ctx, `SELECT state FROM app.meetings WHERE project_id=$1 AND id=$2 FOR UPDATE`,
		projectID, meetingID).Scan(&state)
	if err != nil {
		return "", accessError(err)
	}
	return state, nil
}

func openMeeting(state string) bool { return state == "created" || state == "active" }
