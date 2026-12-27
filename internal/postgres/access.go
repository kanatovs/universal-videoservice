package postgres

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kanatovs/universal-videoservice/internal/access"
)

type AccessStore struct {
	pool *pgxpool.Pool
}

func NewAccessStore(pool *pgxpool.Pool) *AccessStore {
	return &AccessStore{pool: pool}
}

func (s *AccessStore) IssueOrganizerTicket(ctx context.Context, grant access.OrganizerGrant) (time.Time, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return time.Time{}, accessError(err)
	}
	defer rollbackAccess(tx)
	var state string
	err = tx.QueryRow(ctx, `SELECT state FROM app.meetings WHERE project_id=$1 AND id=$2 FOR UPDATE`,
		grant.ProjectID, grant.MeetingID).Scan(&state)
	if err != nil {
		return time.Time{}, accessError(err)
	}
	if state != "created" && state != "active" {
		return time.Time{}, access.ErrClosed
	}
	var participantID, subject string
	err = tx.QueryRow(ctx, `SELECT id, external_subject FROM app.participants
		WHERE project_id=$1 AND meeting_id=$2 AND role='organizer'`, grant.ProjectID, grant.MeetingID).
		Scan(&participantID, &subject)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		participantID = grant.ParticipantID
		_, err = tx.Exec(ctx, `INSERT INTO app.participants
			(id,project_id,meeting_id,external_subject,display_name,role,admission)
			VALUES ($1,$2,$3,$4,$5,'organizer','admitted')`, participantID, grant.ProjectID,
			grant.MeetingID, grant.ExternalSubject, grant.DisplayName)
	case err == nil && subject != grant.ExternalSubject:
		return time.Time{}, access.ErrOrganizerConflict
	case err == nil:
		_, err = tx.Exec(ctx, `UPDATE app.participants SET display_name=$1
			WHERE project_id=$2 AND meeting_id=$3 AND id=$4`, grant.DisplayName, grant.ProjectID, grant.MeetingID, participantID)
	}
	if err != nil {
		return time.Time{}, accessError(err)
	}
	_, err = tx.Exec(ctx, `UPDATE app.organizer_tickets SET revoked_at=clock_timestamp()
		WHERE project_id=$1 AND meeting_id=$2 AND participant_id=$3
		AND consumed_at IS NULL AND revoked_at IS NULL`, grant.ProjectID, grant.MeetingID, participantID)
	if err != nil {
		return time.Time{}, accessError(err)
	}
	var expiresAt time.Time
	err = tx.QueryRow(ctx, `WITH stamp AS MATERIALIZED (SELECT clock_timestamp() AS now)
		INSERT INTO app.organizer_tickets (id,project_id,meeting_id,participant_id,secret_hash,created_at,expires_at)
		SELECT $1,$2,$3,$4,$5,now,now+interval '60 seconds' FROM stamp RETURNING expires_at`,
		grant.Ticket.ID, grant.ProjectID, grant.MeetingID, participantID, grant.Ticket.Digest[:]).Scan(&expiresAt)
	if err != nil {
		return time.Time{}, accessError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return time.Time{}, accessError(err)
	}
	return expiresAt, nil
}

func (s *AccessStore) ExchangeOrganizerTicket(ctx context.Context, ticket, session access.Credential) (access.SessionState, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return access.SessionState{}, accessError(err)
	}
	defer rollbackAccess(tx)
	var projectID, meetingID string
	err = tx.QueryRow(ctx, `SELECT project_id,meeting_id FROM app.organizer_tickets WHERE id=$1`, ticket.ID).
		Scan(&projectID, &meetingID)
	if errors.Is(err, pgx.ErrNoRows) {
		matchesAccessDigest(ticket.Digest, nil)
		return access.SessionState{}, access.ErrUnauthorized
	}
	if err != nil {
		return access.SessionState{}, accessError(err)
	}
	// Match issuance's lock order: meeting first, then its ticket.
	var meetingState string
	err = tx.QueryRow(ctx, `SELECT state FROM app.meetings WHERE project_id=$1 AND id=$2 FOR UPDATE`,
		projectID, meetingID).Scan(&meetingState)
	if errors.Is(err, pgx.ErrNoRows) {
		return access.SessionState{}, access.ErrUnauthorized
	}
	if err != nil {
		return access.SessionState{}, accessError(err)
	}
	if meetingState != "created" && meetingState != "active" {
		return access.SessionState{}, access.ErrUnauthorized
	}
	var stored []byte
	err = tx.QueryRow(ctx, `SELECT secret_hash FROM app.organizer_tickets WHERE id=$1 FOR UPDATE`, ticket.ID).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return access.SessionState{}, access.ErrUnauthorized
	}
	if err != nil {
		return access.SessionState{}, accessError(err)
	}
	if !matchesAccessDigest(ticket.Digest, stored) {
		return access.SessionState{}, access.ErrUnauthorized
	}
	var participantID string
	// Evaluate expiry at consumption, after lock waits, not at transaction start.
	err = tx.QueryRow(ctx, `UPDATE app.organizer_tickets SET consumed_at=clock_timestamp()
		WHERE id=$1 AND project_id=$2 AND meeting_id=$3 AND consumed_at IS NULL
		AND revoked_at IS NULL AND expires_at>clock_timestamp() RETURNING participant_id`,
		ticket.ID, projectID, meetingID).Scan(&participantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return access.SessionState{}, access.ErrUnauthorized
	}
	if err != nil {
		return access.SessionState{}, accessError(err)
	}
	result, err := insertSession(ctx, tx, session, projectID, meetingID, participantID)
	if err != nil {
		return access.SessionState{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return access.SessionState{}, accessError(err)
	}
	return result, nil
}

func insertSession(ctx context.Context, tx pgx.Tx, session access.Credential, projectID, meetingID, participantID string) (access.SessionState, error) {
	var expiresAt time.Time
	err := tx.QueryRow(ctx, `WITH stamp AS MATERIALIZED (SELECT clock_timestamp() AS now)
		INSERT INTO app.participant_sessions (id,project_id,meeting_id,participant_id,secret_hash,created_at,expires_at)
		SELECT $1,$2,$3,$4,$5,now,now+interval '24 hours' FROM stamp RETURNING expires_at`,
		session.ID, projectID, meetingID, participantID, session.Digest[:]).Scan(&expiresAt)
	if err != nil {
		return access.SessionState{}, accessError(err)
	}
	return loadSessionState(ctx, tx, session.ID, projectID, meetingID, participantID, expiresAt)
}

func (s *AccessStore) ReadSession(ctx context.Context, session access.Credential) (access.SessionState, error) {
	var projectID, meetingID, participantID string
	var stored []byte
	var expiresAt time.Time
	var valid bool
	err := s.pool.QueryRow(ctx, `SELECT project_id,meeting_id,participant_id,secret_hash,expires_at,
		(revoked_at IS NULL AND expires_at>clock_timestamp()) FROM app.participant_sessions WHERE id=$1`, session.ID).
		Scan(&projectID, &meetingID, &participantID, &stored, &expiresAt, &valid)
	if errors.Is(err, pgx.ErrNoRows) {
		matchesAccessDigest(session.Digest, nil)
		return access.SessionState{}, access.ErrUnauthorized
	}
	if err != nil {
		return access.SessionState{}, accessError(err)
	}
	if !matchesAccessDigest(session.Digest, stored) || !valid {
		return access.SessionState{}, access.ErrUnauthorized
	}
	return loadSessionState(ctx, s.pool, session.ID, projectID, meetingID, participantID, expiresAt)
}

type accessQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func loadSessionState(ctx context.Context, query accessQuerier, sessionID, projectID, meetingID, participantID string, expiresAt time.Time) (access.SessionState, error) {
	result := access.SessionState{SessionID: sessionID, ProjectID: projectID, ExpiresAt: expiresAt}
	err := query.QueryRow(ctx, `SELECT p.id,p.meeting_id,p.display_name,p.role,p.admission,
		m.id,m.project_id,m.title,m.state,m.created_at,m.activated_at,m.ended_at
		FROM app.participants p JOIN app.meetings m ON m.project_id=p.project_id AND m.id=p.meeting_id
		WHERE p.project_id=$1 AND p.meeting_id=$2 AND p.id=$3`,
		projectID, meetingID, participantID).Scan(&result.Participant.ID, &result.Participant.MeetingID,
		&result.Participant.DisplayName, &result.Participant.Role, &result.Participant.Admission,
		&result.Meeting.ID, &result.Meeting.ProjectID, &result.Meeting.Title, &result.Meeting.State,
		&result.Meeting.CreatedAt, &result.Meeting.ActivatedAt, &result.Meeting.EndedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return access.SessionState{}, access.ErrUnauthorized
	}
	if err != nil {
		return access.SessionState{}, accessError(err)
	}
	return result, nil
}

func matchesAccessDigest(actual [sha256.Size]byte, stored []byte) bool {
	var expected [sha256.Size]byte
	copy(expected[:], stored)
	matched := subtle.ConstantTimeCompare(actual[:], expected[:])
	return len(stored) == sha256.Size && matched == 1
}

func rollbackAccess(tx pgx.Tx) {
	// Request cancellation must not prevent returning a transaction's connection.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = tx.Rollback(ctx)
}

func accessError(err error) error {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return access.ErrNotFound
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return access.ErrStorage
	}
}
