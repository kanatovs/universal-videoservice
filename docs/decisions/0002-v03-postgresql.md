# ADR 0002: PostgreSQL foundation

- Date: 2026-12-09
- Scope: V03, implemented for review; no commit or push authorized
- Status: selected within the owner-approved Go/PostgreSQL/pgx/Goose direction

## Versions and dependencies

- PostgreSQL `18.7-bookworm`, OCI index digest
  `sha256:e742a2668255221388004f3a42b6150a2103f5054ab3a4a93ae9e4f01e551c35`.
- Runtime driver/pool: `github.com/jackc/pgx/v5` v5.13.0 (MIT).
- Migration CLI: Goose v3.30.2 (MIT), installed under ignored `.tools/bin`.
- Go language/toolchain remain 1.27.0/1.27.5. Runtime modules are pinned by
  `go.mod`/`go.sum`; Go's checksum database remains enabled.

The standard library has no PostgreSQL driver. pgx supplies protocol support,
parameterized queries, context-aware operations, and pooling. Goose maintains
schema migration history as a separate tool; it is not linked into the HTTP
server. Exclude non-PostgreSQL Goose drivers when building the local CLI.
The CLI resolves its own tagged dependencies independently of the runtime
module. No existing library is replaced; no unplanned production dependency is
introduced. Check future tagged updates, advisories and licenses before upgrade.

References checked: [PostgreSQL releases](https://www.postgresql.org/support/versioning/),
[official image](https://hub.docker.com/_/postgres),
[pgx v5.13.0](https://github.com/jackc/pgx/tree/v5.13.0), and
[Goose v3.30.2](https://github.com/pressly/goose/tree/v3.30.2).

## Local deployment

Use a dedicated Compose project `universal-videoservice`, a named volume, and
loopback port 15432. PostgreSQL 18's volume target is `/var/lib/postgresql`.
Pin patch plus digest, require a local password, and use password authentication.
Do not reuse other projects' containers, databases, source code, or credentials.

The ignored local `.env` contains generated development credentials. It is never
printed or committed. Compose uses it; the Go process requires `DATABASE_URL` in
its environment. The committed example uses clearly synthetic values.
Local container initialization uses a development superuser to support isolated
database tests. Production role separation is a later deployment concern.
Never disable authentication or delete an existing volume to make tests pass.

## Migration boundary

The first migration creates the application-owned `app` schema. It introduces no
domain tables; projects and keys begin in V04. Goose owns the migration history
table in the default schema. Future domain SQL should explicitly qualify tables.

Run migration commands manually with the pinned CLI and environment credentials,
never implicitly at HTTP startup. `up` is repeatable through Goose's version
tracking. Rollback has no `CASCADE`, so a populated schema cannot be silently
removed. Tests exercise rollback/reapply only in databases they just created.

## Pool, startup and health

- Required PostgreSQL URL; configuration errors do not echo secrets.
- Pool construction is lazy: the HTTP process may start with an unavailable DB.
- Maximum 10 connections; zero minimum; connection timeout 2s; maximum lifetime
  1h and idle time 30m.
- `/healthz` reports process liveness independently of database availability.
- `/readyz` pings PostgreSQL with inherited cancellation and a 2s maximum deadline.
  Failure returns only HTTP 503 with `{"status":"unavailable"}`.
- Readiness does not assert migration version or future domain readiness.
- Drain HTTP before closing the pool, including error/timeout paths. Do not
  acquire resources outside application lifecycle ownership.

## Verification design

Unit tests cover configuration, safe errors, cancellation, pool closure, and
probe semantics. Integration tests require an explicit test URL and Goose path;
they fail rather than skip when invoked without them. Each test creates a random
`video_v03_test_*` database and removes only that database after closing clients.

Test first migration, repeated up, rollback and reapply, startup without usable
DB access, outage/recovery, liveness independence, and zero leftover application
connections after shutdown. All SQL values use parameters; generated database
identifiers use `pgx.Identifier.Sanitize`. No existing development schema or
volume is dropped. Domain features and V04 are outside this task.
