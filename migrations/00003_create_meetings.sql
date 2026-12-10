-- +goose Up
CREATE TABLE app.meetings (
    id text PRIMARY KEY CHECK (id ~ '^mtg_[0-9a-f]{32}$'),
    project_id text NOT NULL REFERENCES app.projects(id) ON DELETE RESTRICT,
    title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
    state text NOT NULL DEFAULT 'created' CHECK (state IN ('created', 'active', 'ending', 'ended')),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    activated_at timestamptz CHECK (activated_at IS NULL OR activated_at >= created_at),
    ended_at timestamptz CHECK (ended_at IS NULL OR ended_at >= created_at),
    CHECK ((state = 'ended') = (ended_at IS NOT NULL)),
    CHECK (state <> 'created' OR activated_at IS NULL),
    CHECK (state <> 'active' OR activated_at IS NOT NULL),
    CHECK (activated_at IS NULL OR ended_at IS NULL OR ended_at >= activated_at)
);

CREATE INDEX meetings_project_id_idx ON app.meetings(project_id);

-- +goose Down
DROP TABLE app.meetings;
