package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/kanatovs/universal-videoservice/internal/meeting"
)

const meetingColumns = `id, project_id, title, state, created_at, activated_at, ended_at`

// EndMeeting closes a meeting to new access and records its media cleanup in the
// same transaction. Repeating it returns the current state.
func (s *MeetingStore) EndMeeting(ctx context.Context, projectID, id string) (meeting.Meeting, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return meeting.Meeting{}, meetingError(err)
	}
	defer rollbackAccess(tx)
	// The same lock orders this with tickets, invitations, admission and media claims.
	result, err := scanMeeting(tx.QueryRow(ctx, `SELECT `+meetingColumns+`
		FROM app.meetings WHERE project_id=$1 AND id=$2 FOR UPDATE`, projectID, id))
	if err != nil {
		return meeting.Meeting{}, err
	}
	if result.State == meeting.StateEnding || result.State == meeting.StateEnded {
		return result, nil
	}
	result, err = scanMeeting(tx.QueryRow(ctx, `UPDATE app.meetings SET state='ending'
		WHERE id=$1 RETURNING `+meetingColumns, id))
	if err != nil {
		return meeting.Meeting{}, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO app.meeting_cleanups (meeting_id,project_id,next_attempt_at)
		VALUES ($1,$2,clock_timestamp())`, id, projectID)
	if err != nil {
		return meeting.Meeting{}, meetingError(err)
	}
	if err := tx.Commit(ctx); err != nil {
		return meeting.Meeting{}, meetingError(err)
	}
	return result, nil
}

// ClaimCleanup delays the next attempt by 2, 4, 8, 16 and then 32 seconds.
// All of them exceed the budget of one LiveKit request.
func (s *MeetingStore) ClaimCleanup(ctx context.Context) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `UPDATE app.meeting_cleanups SET failures=failures+1,
		next_attempt_at=clock_timestamp()+interval '2 seconds'*power(2,least(failures,4))
		WHERE meeting_id=(SELECT meeting_id FROM app.meeting_cleanups WHERE next_attempt_at<=clock_timestamp()
			ORDER BY next_attempt_at LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING meeting_id`).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", meetingError(err)
	}
	return id, nil
}

func (s *MeetingStore) ConfirmRoomAbsent(ctx context.Context, id string, deleted bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return meetingError(err)
	}
	defer rollbackAccess(tx)
	_, err = tx.Exec(ctx, `UPDATE app.meetings SET state='ended',ended_at=clock_timestamp()
		WHERE id=$1 AND state='ending'`, id)
	if err != nil {
		return meetingError(err)
	}
	// Clients reconnect within the first minute after an outage, so look more often then.
	_, err = tx.Exec(ctx, `WITH stamp AS MATERIALIZED (SELECT clock_timestamp() AS now)
		UPDATE app.meeting_cleanups c SET failures=0,
		room_absent_since=CASE WHEN $2 THEN now ELSE COALESCE(room_absent_since,now) END,
		next_attempt_at=now+CASE WHEN $2 OR COALESCE(room_absent_since,now)>now-interval '1 minute'
			THEN interval '5 seconds' ELSE interval '30 seconds' END
		FROM stamp WHERE c.meeting_id=$1`, id, deleted)
	if err != nil {
		return meetingError(err)
	}
	_, err = tx.Exec(ctx, `DELETE FROM app.meeting_cleanups WHERE meeting_id=$1
		AND room_absent_since<=clock_timestamp()-make_interval(secs=>$2)`, id, meeting.TokenAuthority.Seconds())
	if err != nil {
		return meetingError(err)
	}
	return meetingError(tx.Commit(ctx))
}

func scanMeeting(row pgx.Row) (meeting.Meeting, error) {
	var result meeting.Meeting
	err := row.Scan(&result.ID, &result.ProjectID, &result.Title, &result.State,
		&result.CreatedAt, &result.ActivatedAt, &result.EndedAt)
	if err != nil {
		return meeting.Meeting{}, meetingError(err)
	}
	return result, nil
}
