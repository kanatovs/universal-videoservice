-- +goose Up
-- Pending media work of ended meetings. A row lives until the media room has stayed
-- absent long enough, so an unfinished cleanup survives restarts.
CREATE TABLE app.meeting_cleanups (
    meeting_id text PRIMARY KEY,
    project_id text NOT NULL,
    failures integer NOT NULL DEFAULT 0 CHECK (failures >= 0),
    next_attempt_at timestamptz NOT NULL,
    room_absent_since timestamptz,
    FOREIGN KEY (project_id, meeting_id) REFERENCES app.meetings(project_id, id) ON DELETE RESTRICT
);

CREATE INDEX meeting_cleanups_next_attempt_idx ON app.meeting_cleanups(next_attempt_at);

-- +goose Down
DROP TABLE app.meeting_cleanups;
