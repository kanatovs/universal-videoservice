-- +goose Up
CREATE TABLE app.projects (
    id text PRIMARY KEY CHECK (id ~ '^prj_[0-9a-f]{32}$'),
    name text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 100),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE app.api_keys (
    id text PRIMARY KEY CHECK (id ~ '^key_[0-9a-f]{32}$'),
    project_id text NOT NULL REFERENCES app.projects(id) ON DELETE RESTRICT,
    name text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 100),
    secret_hash bytea NOT NULL CHECK (octet_length(secret_hash) = 32),
    created_at timestamptz NOT NULL DEFAULT CURRENT_TIMESTAMP,
    revoked_at timestamptz CHECK (revoked_at IS NULL OR revoked_at >= created_at)
);

CREATE INDEX api_keys_project_id_idx ON app.api_keys(project_id);

-- +goose Down
DROP TABLE app.api_keys;
DROP TABLE app.projects;
