# V03 Completion Report

Date: 2026-12-09. Status: implemented and verified, awaiting review and an
explicit commit command. The V03 roadmap checkbox remains unchecked. No commit,
push, or V04 work was performed. The earlier uncommitted V01/V02 documentation
corrections were preserved.

## Result

The Go application now owns a PostgreSQL connection pool and reports database
readiness independently of process liveness. A dedicated local PostgreSQL
service, an explicit versioned migration workflow, and database integration tests
are available. No domain tables or domain API endpoints were added.

## Files and responsibilities

| File or area | Change |
| --- | --- |
| `compose.yaml` | Dedicated PostgreSQL service, pinned image/digest, healthcheck, named volume, loopback port |
| `.env.example` | Synthetic database settings and URL; no real credentials |
| `go.mod`, `go.sum` | Pinned runtime pgx dependency and checksums |
| `internal/postgres/pool.go` | Pool construction, limits and safe configuration errors |
| `internal/postgres/pool_test.go` | Invalid configuration, cancellation and pool closure |
| `internal/postgres/integration_test.go` | Isolated migration, readiness/outage/recovery and connection-cleanup checks |
| `internal/config/config.go` and tests | Required PostgreSQL URL validation without echoing credentials |
| `internal/app/app.go` | Pool lifecycle and readiness wiring; pool closes after HTTP |
| `internal/httpapi/handler.go` and tests | Database-backed readiness, safe 503 body, cancellation/deadline |
| `migrations/00001_create_app_schema.sql` | Application namespace, with explicit non-cascading rollback |
| `api/openapi.yaml` | Updated readiness contract and implementation status |
| `README.md` | Setup, migration, startup, stop and verification commands |
| `docs/architecture.md` | Actual V03 architecture separated from future product design |
| `docs/decisions/0002-v03-postgresql.md` | Storage, migration and readiness decisions |
| `PROJECT.md`, `docs/ROADMAP.md` | Current implementation scope; V03 remains uncommitted |

## Versions and dependency boundary

- Go: 1.27.5; language baseline remains 1.27.0.
- PostgreSQL: 18.7, reported by the running database as
  `18.7 (Debian 18.7-1.pgdg12+5)`.
- Image: `postgres:18.7-bookworm`, OCI index digest
  `sha256:e742a2668255221388004f3a42b6150a2103f5054ab3a4a93ae9e4f01e551c35`.
- Runtime dependency: `github.com/jackc/pgx/v5` v5.13.0, MIT.
- Separate migration tool: Goose v3.30.2, MIT, under ignored `.tools/bin`.
- Existing MSYS2 GCC 14.2.0 enabled the race detector; no new compiler installed.

Goose is not linked into the server and does not appear as a direct runtime
dependency. Its build excludes other database drivers. Go's normal module
checksum verification remained enabled. No ORM, Redis, broker, or additional
application service was introduced.

## Implemented flow

1. `cmd/server` reads configuration and sets up JSON logging and OS signals.
2. `app.Run` opens the listener and constructs a bounded, lazy PostgreSQL pool.
3. The HTTP handler receives the pool's context-aware `Ping` callback.
4. `/healthz` responds without a database query.
5. `/readyz` pings PostgreSQL with request cancellation and a two-second deadline.
6. HTTP shutdown drains active requests before the database pool is closed.

Full diagrams and the actual file map are in [architecture](architecture.md).
That document explicitly labels future meeting/media modules as planned.

## Database and API behavior

- Local service: `universal-videoservice-postgres-1`.
- Default database/user: `video`, for local development.
- Host port: `127.0.0.1:15432`.
- Named volume: `universal-videoservice_postgres_data`, mounted at
  `/var/lib/postgresql`, matching the PostgreSQL 18 image layout.
- First migration creates the empty `app` schema. Goose maintains its version
  history separately; the development database is at migration version 1.
- Migrations are explicit CLI operations and never run automatically at startup.
- No projects, keys, meetings, participants, or messages are stored yet.
- No HTTP routes were added. Existing `GET /readyz` now checks PostgreSQL:
  success is 200 with `{"status":"ok"}`; failure is 503 with
  `{"status":"unavailable"}`. No internal database errors reach clients.
- `GET /healthz` remains 200 even when PostgreSQL is unavailable.
- Both probes use JSON and `Cache-Control: no-store`.
- Valid configuration permits HTTP startup while PostgreSQL is unavailable.
  Readiness recovers after connectivity is restored.

## Pool and credentials

The pool allows at most ten connections, with no required minimum. Connection
timeout is two seconds, maximum lifetime one hour, and maximum idle time thirty
minutes. The pool closes on normal shutdown and server error paths.

`DATABASE_URL` is required in the Go process environment. Compose reads the
ignored local `.env`; the server does not load it automatically. The local file
contains generated credentials that were not printed or committed. Committed
examples are synthetic. URL parse failures are replaced with safe messages;
readiness errors return only a constant public body. Integration-tool failure
diagnostics redact the connection URL and password.

## Verification executed

Commands ran against the actual root project on Go 1.27.5. The integration command
used the pinned Goose executable and the explicitly configured local test URL.
Loopback access was authorized because the sandbox otherwise blocks sockets.

| Command or operation | Result |
| --- | --- |
| `gofmt` on Go files, followed by `gofmt -l` | Passed; no unformatted paths |
| `go test -count=1 -timeout=60s ./...` | Passed |
| `go vet ./...` | Passed |
| `go build ./...` | Passed |
| `go build -o .tools/server-v03.exe ./cmd/server` | Passed |
| `docker compose config --quiet` | Passed |
| `docker compose up -d --wait --wait-timeout 60 postgres` | Passed on port 15432; container healthy |
| `goose -env none -dir migrations up` | Passed; version 1 applied to local development DB |
| `goose -env none -dir migrations status` | Passed; migration 1 shown as applied |
| SQL check of server version and `app` namespace | PostgreSQL 18.7 and schema confirmed |
| `go test -race -tags=integration -count=1 -timeout=120s ./...` | Passed; all packages, no races reported |
| `go vet -tags=integration ./...` | Passed |
| `git diff --check`, local links, API references and secret review | Passed |

The integrated database checks covered only V03 acceptance behavior:

- First migration, repeat `up` without duplicate application, rollback and reapply.
- Pool ping, canceled operations and rejection of work after closure.
- HTTP startup while its scratch database refuses connections.
- Readiness 503 during unavailability, 200 after recovery, and liveness 200.
- A later database outage followed by recovery without restarting the application.
- Zero remaining application database connections after graceful shutdown.

Each database integration test created its own random `video_v03_test_*` database
and cleaned up only that database. No rollback or connection termination was
performed against the development database or another project's data.

No extra load, browser, media, or repeated exploratory suites were run. Full
OpenAPI validation remains deferred until the selected validator is introduced;
the draft was parsed and all local references were checked.

## Environment issues resolved

- Docker Desktop was stopped and was started for the local service.
- Large artifact downloads stalled. Official Go module archives were cached using
  small ranges without disabling checksum verification. PostgreSQL OCI data was
  fetched in ranges and its original index, manifest and all blob SHA256 values
  verified before Docker import. Download helpers and artifacts remain ignored.
- The first container start failed because Windows reserves TCP ports
  55413..55512, including the original 55432 choice. Port 15432 was confirmed
  bindable; Compose, examples, generated local settings and docs were updated.
  No Windows port exclusions or global network configuration were changed.

## Current state and limits

The dedicated PostgreSQL service is left running for review. Its generated local
`.env`, tools, caches and binaries are ignored. No existing volume was deleted,
no other project's configuration or data was reused, and no application process
is intentionally left running by the test suite.

Readiness verifies connectivity, not migration version. The local database user
is a development superuser; production role separation, deployment TLS and
backup/restore verification are later concerns. No PostgreSQL restart/persistence
experiment or backup/restore test was added beyond this task's acceptance checks.

The working tree also contains the earlier requested V01/V02 documentation
reconciliation. Those edits remain intact and uncommitted. No files are staged,
and no commit, push, or automatic V04 implementation is authorized by this report.

Next workflow step: review V03. The next implementation task after its completion
is V04, local project and API-key administration.
