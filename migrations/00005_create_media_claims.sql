-- +goose Up
-- One row per participant: the connection attempt that currently owns media access.
CREATE TABLE app.media_claims (
    participant_id text PRIMARY KEY,
    project_id text NOT NULL,
    meeting_id text NOT NULL,
    attempt_id text NOT NULL CHECK (attempt_id ~ '^[A-Za-z0-9_-]{16,128}$'),
    claimed_at timestamptz NOT NULL,
    FOREIGN KEY (project_id, meeting_id, participant_id) REFERENCES app.participants(project_id, meeting_id, id) ON DELETE RESTRICT
);

-- +goose Down
DROP TABLE app.media_claims;
