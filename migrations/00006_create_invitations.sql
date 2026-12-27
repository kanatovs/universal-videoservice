-- +goose Up
CREATE TABLE app.invitations (
    id text PRIMARY KEY CHECK (id ~ '^inv_[0-9a-f]{32}$'),
    project_id text NOT NULL,
    meeting_id text NOT NULL,
    secret_hash bytea NOT NULL CHECK (octet_length(secret_hash) = 32),
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at = created_at + interval '24 hours'),
    revoked_at timestamptz CHECK (revoked_at IS NULL OR revoked_at >= created_at),
    FOREIGN KEY (project_id, meeting_id) REFERENCES app.meetings(project_id, id) ON DELETE RESTRICT
);

CREATE INDEX invitations_meeting_idx ON app.invitations(meeting_id);
CREATE INDEX participants_waiting_idx ON app.participants(meeting_id, created_at, id) WHERE admission = 'waiting';

-- +goose Down
DROP INDEX app.participants_waiting_idx;
DROP TABLE app.invitations;
