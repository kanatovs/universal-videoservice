# V07 Completion Report

Date: 2026-12-10. Status: implemented, reviewed and verified; completion is
recorded in the authorized V07 commit on `feature/meeting-access`.
The preceding V06 commit is `cba97d7`. Commit and push were explicitly requested;
no merge, PR or V08 implementation is included.

## Changed

- Project-authorized `POST /v1/meetings/{meeting_id}/organizer-access` creates a
  single-use organizer ticket and binds the meeting's one stable organizer.
- `POST /v1/access/organizer/exchange` atomically consumes a ticket and issues a
  scoped application session.
- Session-only `GET /v1/session` returns public participant/meeting metadata,
  fixed session expiry and unknown media presence.
- Migration 4 adds scoped participant, organizer-ticket and session storage.
- Updated OpenAPI, startup/usage documentation, architecture and the explicit
  [browser handoff contract](access-v07.md).

The owner approved both policies: only the latest unused ticket is valid, and
new sessions preserve earlier valid sessions. No production dependency or
infrastructure component was added. This is backend access; it does not connect
media, claim a device or introduce UI/guest access.

## Files

| File | Responsibility |
| --- | --- |
| `internal/access/service.go` | Input validation, credential classes, random secrets and repository contracts |
| `internal/postgres/access.go` | Scoped identity binding, lock order, atomic replacement/consumption, verification and session reads |
| `internal/httpapi/access.go` | Strict JSON, issuance/exchange, session authentication/context and safe public responses |
| `internal/httpapi/handler.go`, `internal/app/app.go` | Three routes and concrete service/store wiring |
| `internal/httpapi/auth.go` | Preserve the credential-specific challenge chosen by session/exchange handlers |
| `internal/httpapi/meetings.go` | Share the existing public meeting representation with self-state |
| `migrations/00004_create_organizer_access.sql` | Scoped tables, exact lifetimes, foreign keys and partial uniqueness |
| `internal/access/service_test.go`, `internal/httpapi/access_test.go` | Validation, secret-on-success behavior, credential boundaries and HTTP input/error checks |
| `internal/postgres/access_integration_test.go` | Real SQL/HTTP, concurrency, rollback, expiry, revocation, scoping and migration checks |
| Existing HTTP/meeting tests | Additional dependency argument; rollback to version 2 accounts for dependent migration 4 |
| README, PROJECT, roadmap, architecture, OpenAPI | Current state, implemented behavior and reproducible usage |

## Flow and architecture

```mermaid
sequenceDiagram
    participant Backend as Trusted external backend
    participant API as Go HTTP API
    participant DB as PostgreSQL
    participant UI as Future controlled meeting UI
    Backend->>API: Project key + meeting + external subject/name
    API->>DB: Lock meeting; bind/reuse organizer; replace unused ticket
    DB-->>API: Committed digest and 60-second expiry
    API-->>Backend: Creation-only ticket
    Backend-->>UI: Short-lived handoff (UI deferred)
    UI->>API: POST ticket exchange
    API->>DB: Lock meeting/ticket; verify; consume + insert session atomically
    DB-->>API: Committed 24-hour session and stored participant
    API-->>UI: Creation-only session secret
    UI->>API: GET /v1/session + session bearer header
    API->>DB: Validate session; load only its participant and meeting
    API-->>UI: Public state, media presence unknown
```

`external_subject` is a case-sensitive identifier provided by a backend that
already authenticated/authorized its own user. It does not independently prove
identity. Issuance permanently binds that subject to one admitted organizer;
another subject returns 409. Repeated issuance updates the display name and
retains the participant ID. Roles/admission are server-selected, not body claims.

Issuance and exchange lock the meeting before the ticket. The transaction
serializes replacement and consumption; the unique organizer/pending-ticket
indexes and composite scoped foreign keys enforce invariants in PostgreSQL too.
Exchange compares fixed-size SHA-256 digests, checks expiry with database
wall-clock time after lock waits, marks consumption and inserts the session.
Failure rolls back consumption. Secrets return only after successful commit.
The complete SQL/network authentication path is not claimed constant-time.

Tickets use `otk_`, sessions `ses_`, participants `par_`; lookup IDs use 16 random
bytes and credential secrets use 32 independent random bytes. No full token is
sent to PostgreSQL. There is no cache or secret readback. Sessions last exactly
24 hours from exchange, without renewal, and remain independent of project-key
revocation and newer tickets/sessions. Stored revocation is checked on each
authentication; already authenticated work is not retroactively canceled.

Access work has a three-second request-derived deadline. Rollback cleanup has
an independent two-second context. `RequireSession` cancels its lookup context
before attaching verified state to the original request under a private typed
key. Self-state accepts no tenant/participant selector and returns no external
subject, session secret or internal project field. It may show closing/ended
metadata without granting new access; new issuance/exchange is blocked there.

## Database and HTTP contract

Migration 4 adds a composite meeting unique key and creates:

- `app.participants`, with one organizer per meeting and scoped identity checks.
- `app.organizer_tickets`, with fixed 60-second expiry, digest, consumption and
  revocation fields; at most one unused/unrevoked ticket per participant.
- `app.participant_sessions`, with fixed 24-hour expiry, digest and revocation.

Unknown/invalid/expired/superseded/used tickets and invalid/revoked/expired
sessions receive uniform credential-class 401 responses. Project-key failures
retain V05 behavior. Invalid JSON/fields/values return 400, bodies over 8192 bytes
413, missing/incorrect Content-Type 415, absent/foreign issuance targets the same
404, and organizer/closed-state conflicts 409. Operational errors return safe
503. Errors use the existing JSON/request-ID contract and do not expose raw SQL,
driver errors or submitted credentials. Credential responses have `no-store`
and `Referrer-Policy: no-referrer`.

## Verification

Used the existing local Go 1.27.5, GCC, pinned Goose and PostgreSQL. One combined
V07 test suite ran; no browser/load suite or additional test infrastructure was
introduced. Its completed package results were recovered from the saved log
after interruption, avoiding a repeated test run. Static analysis and build
were confirmed again because their original command result was unavailable.

| Command/check | Result |
| --- | --- |
| `gofmt` on changed files; `gofmt -l` | Passed |
| `go build -o .tools/admin-v04.exe ./cmd/admin` | Passed; existing CLI fixture |
| `go test -race -tags=integration -count=1 -timeout=120s ./...` | Passed in all packages, including real PostgreSQL/HTTP/CLI checks; no races reported |
| `go vet -tags=integration ./...` | Passed |
| `go build ./...` | Passed |
| `goose -env none -dir migrations up` | Passed; development DB at version 4 |
| `goose -env none -dir migrations status` | Passed; migrations 1–4 applied |
| OpenAPI JSON/local references/security/route status checks | Passed structural checks; no full OpenAPI validator configured |
| Local links, staged scope/credential review, `git diff --check` | Passed |

Tests cover role/tenant forgery, credential-class separation, stable identity,
last-ticket replacement, hash-only storage, exact lifetimes, replay, wrong-secret
and missing credentials, concurrent issuance/consumption, retained older
sessions, expiry/revocation, closed-state access, and failed session persistence
rolling back consumption. Expiry fixtures shift timestamps only in scratch DBs;
tests do not sleep through real credential lifetimes. Migration 4 down/up keeps
meeting metadata intact, returns safe 503 while access tables are absent, and
rejects removed sessions after reapplication. Existing migration/meeting checks
also pass with the dependent access schema.

Integration tests create/drop only their own random scratch databases. The
development database received only the additive migration, with no fixture
organizer, ticket or session created there. Existing credentials/meetings and
the Docker volume were preserved. Confirmed test output is local/ignored in
`.tools/v07-checks.log`. An initial unprivileged Docker inventory was denied by
the sandbox; running with local Docker permission resolved access without
changing configuration or weakening tests.
The first development migration attempt encountered a stopped/unavailable local
PostgreSQL service. Restarting the existing Compose service resolved the refusal;
only migration/status were retried, without another Go test run.

## Important concepts

- A backend API key, one-time access ticket and participant session authenticate
  different actors and cannot replace one another.
- Row locks and a consistent lock order protect multi-statement decisions;
  database constraints provide additional invariant enforcement.
- Ticket consumption and session creation must commit together.
- HTTP response delivery cannot be atomic with the database commit. Lost
  credential responses require fresh trusted access, not secret retrieval.

## Risks and limitations

- Browser memory/sessionStorage, fragment capture and iframe transport are a
  documented future UI contract, not browser-verified V07 functionality.
- Multiple valid application sessions intentionally coexist. Single-device media
  ownership, media activation and verified presence remain V09/V10/V13 work.
- No guest exchange, media access, public logout/revoke endpoint, session refresh,
  cleanup worker, rate limiting, cookies, CORS expansion or UI was introduced.
- A still-valid session can read terminal metadata; future media/mutation routes
  must separately reject closing/ended meetings.
- API-key revocation does not cascade to existing participant sessions. There is
  no claim that revocation instantly disconnects any media connection.
- Ambiguous creation/exchange response failures may leave unreachable credentials
  valid until expiry/revocation; no readback or idempotent secret recovery exists.
- Full OpenAPI validation remains pending the selected development validator.

## Interview preparation

1. **Why not send the project key to the browser?** It authorizes backend-level
   project operations, while the browser needs only one participant/meeting.
2. **How is double exchange prevented?** A conditional consume and session INSERT
   share the same transaction and meeting/ticket lock order.
3. **Does a new ticket disconnect the organizer?** No. It supersedes unused
   tickets; already issued valid sessions are preserved by the agreed policy.

## Next step

Review/merge the completed meeting-access branch only when separately requested.
The next implementation task is V08, local LiveKit and its adapter; it has not
started. See the [roadmap](ROADMAP.md), [architecture](architecture.md),
[handoff contract](access-v07.md) and [README](../README.md).
