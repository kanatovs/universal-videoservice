package postgres

import (
	"context"
	"crypto/sha256"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kanatovs/universal-videoservice/internal/project"
)

type ProjectStore struct {
	pool *pgxpool.Pool
}

func NewProjectStore(pool *pgxpool.Pool) *ProjectStore {
	return &ProjectStore{pool: pool}
}

func (s *ProjectStore) CreateProject(ctx context.Context, value project.Project) (project.Project, error) {
	var result project.Project
	err := s.pool.QueryRow(ctx, `
		INSERT INTO app.projects (id, name) VALUES ($1, $2)
		RETURNING id, name, created_at`, value.ID, value.Name).
		Scan(&result.ID, &result.Name, &result.CreatedAt)
	if err != nil {
		return project.Project{}, projectError(err)
	}
	return result, nil
}

func (s *ProjectStore) CreateAPIKey(ctx context.Context, value project.APIKey, digest [sha256.Size]byte) (project.APIKey, error) {
	var result project.APIKey
	err := s.pool.QueryRow(ctx, `
		INSERT INTO app.api_keys (id, project_id, name, secret_hash)
		SELECT $1, id, $3, $4 FROM app.projects WHERE id = $2
		RETURNING id, project_id, name, created_at, revoked_at`, value.ID, value.ProjectID, value.Name, digest[:]).
		Scan(&result.ID, &result.ProjectID, &result.Name, &result.CreatedAt, &result.RevokedAt)
	if err != nil {
		return project.APIKey{}, projectError(err)
	}
	return result, nil
}

func (s *ProjectStore) RevokeAPIKey(ctx context.Context, projectID, keyID string) (project.APIKey, error) {
	var result project.APIKey
	err := s.pool.QueryRow(ctx, `
		UPDATE app.api_keys SET revoked_at = COALESCE(revoked_at, CURRENT_TIMESTAMP)
		WHERE project_id = $1 AND id = $2
		RETURNING id, project_id, name, created_at, revoked_at`, projectID, keyID).
		Scan(&result.ID, &result.ProjectID, &result.Name, &result.CreatedAt, &result.RevokedAt)
	if err != nil {
		return project.APIKey{}, projectError(err)
	}
	return result, nil
}

func (s *ProjectStore) FindAPIKey(ctx context.Context, keyID string) (project.Credential, error) {
	var result project.Credential
	var digest []byte
	err := s.pool.QueryRow(ctx, `
		SELECT p.id, p.name, p.created_at, k.secret_hash, k.revoked_at
		FROM app.api_keys k JOIN app.projects p ON p.id = k.project_id
		WHERE k.id = $1`, keyID).
		Scan(&result.Project.ID, &result.Project.Name, &result.Project.CreatedAt, &digest, &result.RevokedAt)
	if err != nil {
		return project.Credential{}, projectError(err)
	}
	if len(digest) != sha256.Size {
		return project.Credential{}, project.ErrStorage
	}
	copy(result.Digest[:], digest)
	return result, nil
}

func projectError(err error) error {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return project.ErrNotFound
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return project.ErrStorage
	}
}
