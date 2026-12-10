# V04 Completion Report

Date: 2026-12-10. Status: implemented and verified; completion is recorded in the
explicitly authorized V04 commit. Work is on `feature/meeting-access`, created
from published foundation commit `7cdcf5c`. The owner authorized committing and
publishing V04, then implementing V05 separately. This report describes only
V04; Git history is authoritative for its commit and publication state.

## Result and scope

A trusted local operator can create a client project, issue an API key and
revoke that key. PostgreSQL stores metadata and a protected digest, never the
raw token. Successful issuance emits the token in a single JSON response on
stdout. There is no retrieval command and no public administration endpoint.

HTTP API-key authentication and revoked-key denial in API requests belong to
V05. V04 only creates and maintains the state that authentication will use.
The existing health/readiness routes are unchanged.

## Files

| File or area | Responsibility |
| --- | --- |
| `cmd/admin/main.go` | Commands, flags, database-only configuration, process context, safe output |
| `cmd/admin/main_test.go` | Help without DB, safe invalid-argument handling, required configuration |
| `internal/project/service.go` | Models, repository boundary, validation, random IDs, issuance and revocation |
| `internal/project/service_test.go` | Validation before storage, token/digest relationship, failure secrecy and scope |
| `internal/postgres/projects.go` | Parameterized SQL and safe persistence errors |
| `internal/postgres/projects_integration_test.go` | Actual executable and database behavior with isolated fixtures |
| `migrations/00002_create_projects_and_api_keys.sql` | Projects, key metadata, constraints and project index |
| `internal/config/config.go` and tests | Shared database-only loading without HTTP/logging validation |
| `internal/postgres/integration_test.go` | Full rollback/reapply across both migration versions in scratch databases |
| README, PROJECT, roadmap, architecture | Commands, boundaries and actual implementation state |

No runtime dependency was added or replaced. The implementation uses the
existing pgx/PostgreSQL/Goose setup and Go standard library crypto packages.

## Commands and output

```text
admin project create --name "Demo platform"
admin key create --project-id <project_id> --name "Backend integration"
admin key revoke --project-id <project_id> --key-id <key_id>
```

`project create` returns `id`, `name`, and `created_at`. `key create` returns
`id`, `project_id`, `name`, `created_at`, and the one-time `api_key` value.
`key revoke` returns metadata and `revoked_at`, without a token or digest.
Timestamps in CLI JSON are UTC.

Success/help exits 0, command syntax errors exit 2, and configuration/operation
failures exit 1. Commands have a ten-second operation deadline, react to OS
termination signals, and close their pool before exiting. Errors go to stderr;
raw flag values, SQL errors, database URLs, and credentials are not echoed.

## Credential contract

- Project ID: `prj_` plus 32 lowercase hexadecimal characters, from 16 random bytes.
- Key ID: `key_` plus 32 lowercase hexadecimal characters, independently generated.
- Full token: `<key_id>.<64 lowercase hexadecimal secret characters>`.
- Secret: 32 bytes generated with `crypto/rand`.
- Stored digest: 32-byte SHA-256 of the entire token, including its public ID.
- Keys remain active until explicitly revoked; automatic expiry/rotation is deferred.

Issuance returns no token when persistence fails. Only the successful creation
result carries it; no storage read operation can reconstruct it. Terminal output
must be handled as a credential. Do not use credentials as labels or capture
them in application logs. Standard-library references:
[crypto/rand](https://pkg.go.dev/crypto/rand),
[crypto/sha256](https://pkg.go.dev/crypto/sha256).

## Database changes

Migration 2 creates:

- `app.projects`: ID, bounded nonblank name, database-assigned creation time.
- `app.api_keys`: ID, project foreign key, bounded nonblank name, fixed-size
  digest, creation time and nullable revocation time.
- `api_keys_project_id_idx` for project ownership/reference access.

Foreign keys reject orphan keys; the digest-length constraint rejects malformed
storage records. IDs have format checks. Project deletion is restricted while
keys reference it. Names need not be unique. CLI validation trims names, rejects
invalid UTF-8/control characters, and limits names to 100 Unicode code points.

Creation uses single SQL statements. Key insertion selects the owning project;
a missing project returns a safe not-found result. Revocation matches both
project ID and key ID, and uses `COALESCE` to preserve the first revocation time.
No user-supplied values are concatenated into production SQL.

Migration 2 was applied to the local development database; Goose status confirms
versions 1 and 2 are applied. Tests create data only in their own random scratch
databases. No demonstration project or credential was left in the development
database by the implementation session. No existing volume was deleted, and
rollback ran only in scratch databases.

## Architecture and flow

```mermaid
flowchart LR
    CLI[cmd/admin] --> CFG[Database configuration]
    CLI --> SERVICE[internal/project]
    SERVICE --> CONTRACT[Repository interface]
    CONTRACT --> STORE[postgres.ProjectStore]
    STORE --> POOL[Own pgxpool]
    POOL --> DB[(app.projects / app.api_keys)]
    SERVICE --> RESULT[Metadata + creation-only secret]
    RESULT --> CLI
```

The CLI owns parsing, process lifecycle and JSON. The service owns validation
and credential creation. The PostgreSQL adapter owns SQL and safe error mapping.
The server and every CLI invocation own separate pools. The service has no HTTP,
flag, JSON or pgx dependency. Full package diagrams are in
[architecture](architecture.md).

## Verification

Go 1.27.5 and existing MSYS2 GCC were used. Required environment:
`GOTOOLCHAIN=local`, `CGO_ENABLED=1`, `CC=gcc`, explicit `TEST_DATABASE_URL`,
`GOOSE_BIN`, and the built `ADMIN_BIN`. Local caches/binaries remain ignored.

| Command | Result |
| --- | --- |
| `gofmt` on Go files; `gofmt -l` | Passed; no unformatted files |
| `go build -o .tools/admin-v04.exe ./cmd/admin` | Passed |
| `go test -race -tags=integration -count=1 -timeout=120s ./...` | Passed; unit and actual PostgreSQL/CLI tests, no races reported |
| `go vet -tags=integration ./...` | Passed |
| `go build ./...` | Passed |
| `goose -env none -dir migrations up` | Passed; local DB now at version 2 |
| `goose -env none -dir migrations status` | Passed; migrations 1 and 2 applied |
| `git diff --check`, local documentation links and credential scan | Passed |

The tests verify CLI output, hash-only storage, independent keys/projects,
parameterized names containing SQL-like input, safe rejection of cross-project
revocation, idempotent revocation, no effect on another key, missing-project
issuance, FK/digest constraints, and context cancellation without an insert.
Existing HTTP/readiness and migration checks also pass. Full rollback tests now
use `down-to 0`, since one `down` no longer removes the initial schema after
introducing migration 2.

The pre-interruption process result was unavailable. The first confirmed resumed
run passed unit tests but failed DB integration because Docker Desktop had
stopped. Local URL/Compose credentials matched; no password was changed.
Starting Docker and the existing project container resolved the failure. The
necessary suite was repeated successfully, without skipping or weakening tests.

## Limits and next step

- This CLI trusts the local operator's database credentials. It does not supply
  user authentication, a dashboard, or public management endpoints.
- SHA-256 is used for high-entropy random tokens, not user passwords.
- Database persistence and stdout cannot be atomic. A failed output may leave a
  created key with an unrecoverable secret; do not blindly retry ambiguous creation.
- There is no secret listing/readback, automatic expiry, rotation, project deletion
  or role management in this task.
- V04 is marked complete for the authorized commit. No V05 code is included in
  this implementation snapshot.

Next implementation: V05, HTTP API-key authentication using the stored digest
and revocation state, explicitly requested after V04 publication. V05 changes
must remain separate and uncommitted unless the owner requests another commit.
