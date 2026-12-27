package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kanatovs/universal-videoservice/internal/meeting"
)

type MeetingStore struct {
	pool *pgxpool.Pool
}

func NewMeetingStore(pool *pgxpool.Pool) *MeetingStore {
	return &MeetingStore{pool: pool}
}

func (s *MeetingStore) CreateMeeting(ctx context.Context, value meeting.Meeting) (meeting.Meeting, error) {
	return scanMeeting(s.pool.QueryRow(ctx, `
		INSERT INTO app.meetings (id, project_id, title) VALUES ($1, $2, $3)
		RETURNING `+meetingColumns, value.ID, value.ProjectID, value.Title))
}

func (s *MeetingStore) GetMeeting(ctx context.Context, projectID, id string) (meeting.Meeting, error) {
	return scanMeeting(s.pool.QueryRow(ctx, `
		SELECT `+meetingColumns+`
		FROM app.meetings WHERE project_id = $1 AND id = $2`, projectID, id))
}

func meetingError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, pgx.ErrNoRows):
		return meeting.ErrNotFound
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return meeting.ErrStorage
	}
}
