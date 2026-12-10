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
	var result meeting.Meeting
	err := s.pool.QueryRow(ctx, `
		INSERT INTO app.meetings (id, project_id, title) VALUES ($1, $2, $3)
		RETURNING id, project_id, title, state, created_at, activated_at, ended_at`,
		value.ID, value.ProjectID, value.Title).
		Scan(&result.ID, &result.ProjectID, &result.Title, &result.State,
			&result.CreatedAt, &result.ActivatedAt, &result.EndedAt)
	if err != nil {
		return meeting.Meeting{}, meetingError(err)
	}
	return result, nil
}

func (s *MeetingStore) GetMeeting(ctx context.Context, projectID, id string) (meeting.Meeting, error) {
	var result meeting.Meeting
	err := s.pool.QueryRow(ctx, `
		SELECT id, project_id, title, state, created_at, activated_at, ended_at
		FROM app.meetings WHERE project_id = $1 AND id = $2`, projectID, id).
		Scan(&result.ID, &result.ProjectID, &result.Title, &result.State,
			&result.CreatedAt, &result.ActivatedAt, &result.EndedAt)
	if err != nil {
		return meeting.Meeting{}, meetingError(err)
	}
	return result, nil
}

func meetingError(err error) error {
	switch {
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
