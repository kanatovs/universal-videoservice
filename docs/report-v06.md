# V06 Completion Report

Date: 2026-12-10. Status: implemented, reviewed and verified; completion is
recorded in the authorized V06 commit on `feature/meeting-access`.
Prerequisite V05 was committed separately as `13f86ac`
(`feat(auth): authenticate project API requests`). Publication of both commits
was explicitly requested; no merge or next-stage implementation is included.

## Changed

Added project-scoped meeting creation and retrieval using V05 authentication:

- `POST /v1/meetings`: required title, creates a new meeting, returns 201.
- `GET /v1/meetings/{meeting_id}`: returns only the authenticated project's
  meeting, or the same 404 used for an absent meeting.
- Migration 3: `app.meetings`, foreign key, project index and lifecycle checks.
- Explicit HTTP validation, bounded inputs, safe errors and updated OpenAPI.

The owner delegated the remaining choices: title is required, trimmed, limited
to 200 Unicode code points and not unique; every successful POST creates a new
meeting. New meetings remain `created`, with null activation/end times. No
production dependency or infrastructure component was added.

## Files

| File | Responsibility |
| --- | --- |
| `internal/meeting/service.go` | Meeting model, title/ID rules, random IDs, scoped repository contract |
| `internal/postgres/meetings.go` | Parameterized create/read queries and safe storage error mapping |
| `internal/httpapi/meetings.go` | Bounded JSON parsing, authenticated scope, operation deadline and public responses |
| `internal/httpapi/handler.go`, `internal/app/app.go` | Protected routes and concrete service/store wiring |
| `migrations/00003_create_meetings.sql` | Meeting table, owning project, lifecycle constraints and index |
| `internal/meeting/service_test.go` | Normalization, Unicode limits, independent IDs, validation and scope |
| `internal/httpapi/meetings_test.go` | Rejected bodies before persistence, safe error mapping and project scope |
| `internal/postgres/meetings_integration_test.go` | Real PostgreSQL/HTTP contract, isolation, constraints and migration round trip |
| Existing HTTP tests | Additional service argument; existing behavior preserved |
| OpenAPI, README, PROJECT, roadmap, architecture | Implemented contract, usage, current state and request flow |

## Flow

```mermaid
flowchart LR
    REQUEST[Trusted integrating backend] --> AUTH[V05 API-key authentication]
    AUTH --> CONTEXT[Authenticated project context]
    CONTEXT --> HTTP[Meeting handlers]
    HTTP --> VALIDATE[Bounded JSON and domain validation]
    VALIDATE --> SERVICE[meeting.Service]
    SERVICE --> STORE[postgres.MeetingStore]
    STORE --> DB[(app.meetings)]
    DB --> RESPONSE[Public metadata or safe error]
```

Creation generates `mtg_` plus 32 lowercase hexadecimal characters from 16
cryptographically random bytes. The INSERT supplies only ID, authenticated
project and normalized title; PostgreSQL sets state/time defaults. The lookup
uses `WHERE project_id = $1 AND id = $2`; it never fetches globally and filters
afterward. Driver details are converted to safe domain errors while preserving
context cancellation/deadline errors. Handlers bound the operation to three
seconds, inheriting the request's earlier deadline/cancellation.

The API returns `id`, `title`, `state`, `created_at`, `activated_at`, `ended_at`.
Timestamps are UTC RFC 3339, with explicit null lifecycle values before activation
or ending. No project selector, internal room mapping or access secret is returned.
Creation includes a relative `Location` header. Responses use JSON,
`Cache-Control: no-store` and V05's generated `X-Request-ID`.

## Input and failure contract

- Require UTF-8 `application/json`; a charset parameter is accepted.
- Limit request bodies to 8192 bytes; larger bodies return 413.
- Accept exactly one case-sensitive `title` field. Reject unknown/duplicate
  fields, invalid JSON/types, null, malformed UTF-8 and trailing values with 400.
- Trim title edges, require 1–200 Unicode code points and reject control
  characters in the normalized title. Duplicate titles are allowed.
- Missing/invalid/revoked API keys retain V05's uniform 401 response.
- Malformed meeting IDs return 400; foreign and missing meetings share 404.
- Incorrect/missing Content-Type returns 415; storage failures return safe 503.
- Errors retain `code`, safe `message` and matching `request_id`, without raw
  SQL, credentials or submitted request content.

## Verification

Used existing Go 1.27.5, GCC, pinned Goose and PostgreSQL with local ignored
caches/fixtures. One combined V06 Go suite was run after implementation; no
browser/load checks, repeat suites or new test infrastructure were added.

| Command/check | Result |
| --- | --- |
| `gofmt` on changed Go files; `gofmt -l` | Passed |
| `go build -o .tools/admin-v04.exe ./cmd/admin` | Passed; existing CLI fixture |
| `go test -race -tags=integration -count=1 -timeout=120s ./...` | Passed in all packages, including actual PostgreSQL/HTTP/CLI tests; no races reported |
| `go vet -tags=integration ./...` | Passed |
| `go build ./...` | Passed |
| `goose -env none -dir migrations up` | Passed; development database at version 3 |
| `goose -env none -dir migrations status` | Passed; migrations 1, 2 and 3 applied |
| OpenAPI JSON/local references/security and changed Markdown links | Passed structural checks; no full OpenAPI validator configured |
| `git diff --check`, scope/credential review | Passed |

Tests cover the create/get path, duplicate creation, SQL-like and Unicode titles,
UTC/null metadata, forged project selectors, cross-project/missing uniform 404,
authentication on both routes, validation before persistence, safe failures,
context cancellation, FK/title/state constraints and migration 3 down/up. During
that scratch-database rollback, meeting reads safely return 503 while project
authentication remains usable; after reapplication the absent meeting returns
404. Existing migration and authentication tests also pass with migration 3.

All integration fixtures and rollback operations stay in random test-owned
scratch databases, which are removed by cleanup. Only additive migration 3 was
applied to the development database. No existing project/key credentials or
Docker volume were replaced, and no development meeting was issued manually.
Confirmed Go output is saved in ignored `.tools/v06-checks.log`.

Before committing V05, a sandboxed unit run could not connect to two test HTTP
servers on loopback. The same checks passed with local-network permission; no
test was skipped or weakened. V05's earlier real integration/race review passed,
and the combined V06 suite verifies it again.

## Important concepts

- Resource authorization belongs in scoped SQL as well as HTTP authentication.
- HTTP decoding, domain validation and database constraints protect different
  boundaries and remain separate.
- A successful database commit and delivery of its HTTP response are not atomic;
  ambiguous POST failures cannot be treated as safe retries.
- Business meeting state is independent of media-room/organizer presence.

## Risks and limitations

- No idempotency key: repeated creation can produce multiple meetings.
- No activation, termination, cleanup, expiry, organizer access, participant,
  invitation, LiveKit, UI, list, update or delete operation is implemented in V06.
- The state vocabulary includes future states, but V06 exposes no transitions.
- Database availability alone is what readiness checks; migrations remain an
  explicit prerequisite, not an automatic startup operation.
- OpenAPI contains clearly identified future-route drafts. Full contract
  validation awaits the already selected development validator.

## Interview preparation

1. **Why is a foreign meeting a 404?** Callers receive no confirmation that
   another project's resource exists, and the query cannot return its data.
2. **Why keep title validation out of SQL handlers?** The domain defines reusable
   rules, the transport limits/parses input, and the adapter handles persistence.
3. **Does creating a meeting start a call?** No. It creates business metadata;
   confirmed organizer media presence activates it in a later stage.

## Next step

V07: organizer one-time access exchange and application sessions. It has not
started. See the [roadmap](ROADMAP.md), [architecture](architecture.md), and
[usage instructions](../README.md).
