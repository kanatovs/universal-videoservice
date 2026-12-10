-- +goose Up
ALTER TABLE app.meetings ADD CONSTRAINT meetings_project_id_id_key UNIQUE (project_id, id);

CREATE TABLE app.participants (
    id text PRIMARY KEY CHECK (id ~ '^par_[0-9a-f]{32}$'),
    project_id text NOT NULL,
    meeting_id text NOT NULL,
    external_subject text CHECK (external_subject IS NULL OR char_length(external_subject) BETWEEN 1 AND 256),
    display_name text NOT NULL CHECK (char_length(btrim(display_name)) BETWEEN 1 AND 100),
    role text NOT NULL CHECK (role IN ('organizer', 'participant')),
    admission text NOT NULL CHECK (admission IN ('waiting', 'admitted', 'rejected', 'removed')),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (project_id, meeting_id) REFERENCES app.meetings(project_id, id) ON DELETE RESTRICT,
    UNIQUE (project_id, meeting_id, id),
    CHECK (role <> 'organizer' OR (external_subject IS NOT NULL AND admission = 'admitted'))
);

CREATE UNIQUE INDEX participants_one_organizer_idx ON app.participants(meeting_id) WHERE role = 'organizer';

CREATE TABLE app.organizer_tickets (
    id text PRIMARY KEY CHECK (id ~ '^otk_[0-9a-f]{32}$'),
    project_id text NOT NULL,
    meeting_id text NOT NULL,
    participant_id text NOT NULL,
    secret_hash bytea NOT NULL CHECK (octet_length(secret_hash) = 32),
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at = created_at + interval '60 seconds'),
    consumed_at timestamptz CHECK (consumed_at IS NULL OR consumed_at >= created_at),
    revoked_at timestamptz CHECK (revoked_at IS NULL OR revoked_at >= created_at),
    FOREIGN KEY (project_id, meeting_id, participant_id) REFERENCES app.participants(project_id, meeting_id, id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX organizer_tickets_one_pending_idx ON app.organizer_tickets(participant_id)
    WHERE consumed_at IS NULL AND revoked_at IS NULL;

CREATE TABLE app.participant_sessions (
    id text PRIMARY KEY CHECK (id ~ '^ses_[0-9a-f]{32}$'),
    project_id text NOT NULL,
    meeting_id text NOT NULL,
    participant_id text NOT NULL,
    secret_hash bytea NOT NULL CHECK (octet_length(secret_hash) = 32),
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL CHECK (expires_at = created_at + interval '24 hours'),
    revoked_at timestamptz CHECK (revoked_at IS NULL OR revoked_at >= created_at),
    FOREIGN KEY (project_id, meeting_id, participant_id) REFERENCES app.participants(project_id, meeting_id, id) ON DELETE RESTRICT
);

CREATE INDEX participant_sessions_participant_idx ON app.participant_sessions(participant_id);

-- +goose Down
DROP TABLE app.participant_sessions;
DROP TABLE app.organizer_tickets;
DROP TABLE app.participants;
ALTER TABLE app.meetings DROP CONSTRAINT meetings_project_id_id_key;
