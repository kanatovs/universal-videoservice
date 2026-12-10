//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/kanatovs/universal-videoservice/internal/postgres"
	"github.com/kanatovs/universal-videoservice/internal/project"
)

func TestProjectAdministrationIntegration(t *testing.T) {
	_, databaseURL, _ := testDatabase(t)
	goose(t, databaseURL, "up")
	pool, err := postgres.Open(context.Background(), databaseURL)
	if err != nil {
		t.Fatal("cannot open project test database")
	}
	t.Cleanup(pool.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	name := "Demo'); DROP TABLE app.projects; --"
	first := adminCommand(t, databaseURL, "project", "create", "--name", name)
	second := adminCommand(t, databaseURL, "project", "create", "--name", "Other platform")
	if first["name"] != name || first["created_at"] == "" || first["id"] == second["id"] {
		t.Fatal("project creation did not preserve safe names and independent identities")
	}
	issued := adminCommand(t, databaseURL, "key", "create", "--project-id", first["id"], "--name", "Backend")
	otherKey := adminCommand(t, databaseURL, "key", "create", "--project-id", first["id"], "--name", "Second backend")
	token := issued["api_key"]
	if !strings.HasPrefix(token, issued["id"]+".") || len(token) != 101 || issued["project_id"] != first["id"] {
		t.Fatal("key issuance returned invalid credentials or scope")
	}
	var digest []byte
	var storedRecord string
	if err := pool.QueryRow(ctx, "SELECT secret_hash, row_to_json(k)::text FROM app.api_keys k WHERE id = $1", issued["id"]).Scan(&digest, &storedRecord); err != nil {
		t.Fatal("cannot read key storage record")
	}
	expected := sha256.Sum256([]byte(token))
	if !bytes.Equal(digest, expected[:]) || strings.Contains(storedRecord, token) || strings.Contains(storedRecord, strings.SplitN(token, ".", 2)[1]) {
		t.Fatal("database did not store only the token digest")
	}
	stdout, stderr, err := runAdmin(t, databaseURL, "key", "revoke", "--project-id", second["id"], "--key-id", issued["id"])
	if err == nil || len(stdout) != 0 || !strings.Contains(string(stderr), "not found") {
		t.Fatal("cross-project revocation was not denied safely")
	}
	var active bool
	if err := pool.QueryRow(ctx, "SELECT revoked_at IS NULL FROM app.api_keys WHERE id = $1", issued["id"]).Scan(&active); err != nil || !active {
		t.Fatal("cross-project revocation changed the target key")
	}
	revoked := adminCommand(t, databaseURL, "key", "revoke", "--project-id", first["id"], "--key-id", issued["id"])
	repeated := adminCommand(t, databaseURL, "key", "revoke", "--project-id", first["id"], "--key-id", issued["id"])
	if revoked["revoked_at"] == "" || revoked["revoked_at"] != repeated["revoked_at"] || revoked["api_key"] != "" || repeated["api_key"] != "" {
		t.Fatal("revocation was not idempotent or exposed a secret")
	}
	if err := pool.QueryRow(ctx, "SELECT revoked_at IS NULL FROM app.api_keys WHERE id = $1", otherKey["id"]).Scan(&active); err != nil || !active {
		t.Fatal("revocation affected another key")
	}
	missingProject := "prj_" + strings.Repeat("f", 32)
	stdout, _, err = runAdmin(t, databaseURL, "key", "create", "--project-id", missingProject, "--name", "Missing project")
	if err == nil || len(stdout) != 0 {
		t.Fatal("key issuance for a nonexistent project succeeded or exposed a token")
	}
	_, err = pool.Exec(ctx, `INSERT INTO app.api_keys (id, project_id, name, secret_hash) VALUES ($1, $2, $3, $4)`,
		"key_"+strings.Repeat("a", 32), missingProject, "Orphan", make([]byte, 32))
	assertSQLState(t, err, "23503")
	_, err = pool.Exec(ctx, `INSERT INTO app.api_keys (id, project_id, name, secret_hash) VALUES ($1, $2, $3, $4)`,
		"key_"+strings.Repeat("b", 32), first["id"], "Invalid digest", make([]byte, 31))
	assertSQLState(t, err, "23514")
	canceled, stop := context.WithCancel(context.Background())
	stop()
	service := project.NewService(postgres.NewProjectStore(pool))
	if _, err := service.CreateProject(canceled, "Canceled"); !errors.Is(err, context.Canceled) {
		t.Fatal("project storage lost context cancellation")
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM app.projects").Scan(&count); err != nil || count != 2 {
		t.Fatal("failed or canceled operations changed project records")
	}
}

func runAdmin(t *testing.T, databaseURL string, args ...string) ([]byte, []byte, error) {
	t.Helper()
	binary := os.Getenv("ADMIN_BIN")
	if binary == "" {
		t.Fatal("ADMIN_BIN must point to the current administrative executable")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Env = append(os.Environ(), "DATABASE_URL="+databaseURL, "HTTP_ADDR=invalid", "LOG_LEVEL=invalid")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

func adminCommand(t *testing.T, databaseURL string, args ...string) map[string]string {
	t.Helper()
	stdout, stderr, err := runAdmin(t, databaseURL, args...)
	if err != nil || len(stderr) != 0 {
		// Never include command output: successful issuance contains a secret.
		t.Fatal("administrative CLI did not complete successfully")
	}
	var result map[string]string
	if err := json.Unmarshal(stdout, &result); err != nil {
		t.Fatal("administrative CLI did not return a single JSON object")
	}
	return result
}

func assertSQLState(t *testing.T, err error, state string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != state {
		t.Fatalf("expected PostgreSQL constraint error %s", state)
	}
}
