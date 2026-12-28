# Initial Architecture

Status: V01 design baseline and V02's HTTP foundation completed in initial commit
`9757894`, published on `feature/foundation`.
V03's PostgreSQL pool, migrations and readiness are complete in commit `7cdcf5c`.
V04's local project/key administration is published as `21178c2`. V05 HTTP
project authentication is complete in `13f86ac`. V06 project-scoped meetings
are published as `cba97d7`. V07 organizer sessions are published as `df8d0e6`.
The owner merged PR #1 into `main` as `a33039a`. V08 adds local LiveKit and its
server adapter on `feature/media-foundation`, completed in its authorized commit. Health probes, project/meeting/access HTTP
endpoints and the local administrative CLI are implemented. The remaining product
architecture below is a design. V09 adds an isolated security experiment harness;
its measured limitations and accepted portfolio guarantee decision are in
[ADR 0004](decisions/0004-v09-access-guarantees.md). Product rules are in
[PROJECT.md](../PROJECT.md); tooling and policies are in
[ADR 0001](decisions/0001-v01-baseline.md). The
[OpenAPI draft](../api/openapi.yaml) describes the initial HTTP boundary; only
`GET /healthz`, PostgreSQL-backed `GET /readyz`, protected `GET /v1/project`,
`POST /v1/meetings`, `GET /v1/meetings/{meeting_id}`, organizer access issuance/
exchange, guest invitations, waiting list and admission, meeting termination,
`GET /v1/session`, `POST /v1/session/media-access` and independent
`GET /readyz/media` currently exist. All paths are relative to the
service origin. Current startup and checks are documented in [README](../README.md).

The [V03 storage decision](decisions/0002-v03-postgresql.md) records pool ownership,
schema boundaries and probe behavior. `/healthz` is independent of PostgreSQL;
`/readyz` returns 503 on failed/timed-out database ping without exposing details.
Migrations run as explicit operations, and HTTP shutdown precedes pool closure.

## Implemented architecture through V08

This section describes actual code. The later product diagrams and domain model
are design targets, not implemented modules.

```mermaid
flowchart LR
    ENV[Process environment] --> CFG[internal/config]
    CFG --> MAIN[cmd/server]
    SIG[Interrupt / termination signal] --> MAIN
    MAIN --> APP[internal/app]
    APP --> HTTP[net/http server]
    HTTP --> LIVE[GET /healthz]
    HTTP --> READY[GET /readyz]
    HTTP --> MEDIAPROBE[GET /readyz/media]
    MEDIAPROBE --> ADAPTER[internal/media/livekit: official SDK]
    ADAPTER --> LK[LiveKit 1.14.0: optional Compose media profile]
    HTTP --> AUTH[RequireProject middleware]
    AUTH --> VERIFY[project.Authenticator]
    VERIFY --> STORE
    AUTH --> SELF[GET /v1/project]
    AUTH --> MEETINGHTTP[POST /v1/meetings and GET /v1/meetings/ID]
    MEETINGHTTP --> MEETINGS[internal/meeting service]
    MEETINGS --> MEETINGSTORE[internal/postgres MeetingStore]
    MEETINGSTORE --> POOL
    AUTH --> ISSUE[POST organizer-access]
    HTTP --> EXCHANGE[POST organizer exchange]
    HTTP --> SESSION[RequireSession and GET /v1/session]
    ISSUE --> ACCESS[internal/access service]
    EXCHANGE --> ACCESS
    SESSION --> ACCESS
    ACCESS --> ACCESSSTORE[postgres AccessStore: transactions and scope]
    ACCESSSTORE --> POOL
    READY --> POOL[internal/postgres: pgxpool]
    POOL --> PG[(PostgreSQL 18.7)]
    SQL[migrations/*.sql] --> GOOSE[Goose CLI 3.30.2]
    GOOSE --> PG
    COMPOSE[compose.yaml + local .env] --> PG
    ADMIN[cmd/admin] --> PROJECT[internal/project service]
    PROJECT --> STORE[internal/postgres ProjectStore]
    STORE --> POOL
    APP -. closes after HTTP drains .-> POOL
```

Runtime scope is one Go process, dedicated PostgreSQL, and an optional single
LiveKit node under the Compose media profile.
Goose is a separate tool, not part of server startup: it is run by hand in development and
by its own container in the `app` profile. The web client in `web/` uses only the public
HTTP API and LiveKit. Vite serves it in development; the Go server serves the built files
when `WEB_DIR` is set ([ADR 0008](decisions/0008-v29-local-package.md)). There is no webhook processing yet. The separate
administrative CLI is a short-lived trusted local process.
The server and each CLI invocation own different pool instances; shared nodes
in this diagram represent package implementations, not shared process memory.

### Actual repository responsibilities

```text
cmd/server/main.go                  entry point, JSON logger, OS signals, exit code
cmd/admin/main.go                   local project/key commands and JSON output
internal/project/service.go         names/IDs, key issuance and revocation rules
internal/project/auth.go            token validation and stored-digest verification
internal/config/config.go          environment defaults and safe validation
internal/app/app.go                listener, pool ownership, HTTP lifecycle
internal/httpapi/handler.go        liveness and database readiness endpoints
internal/httpapi/auth.go           bearer middleware, project context and self endpoint
internal/httpapi/meetings.go       bounded JSON, scoped meeting operations and shared metadata
internal/httpapi/access.go         organizer exchange, session authentication/context and self-state
internal/access/service.go         organizer input rules, typed credentials and secret generation
internal/httpapi/media.go          independent safe media readiness
internal/media/media.go            SDK-independent media data/errors
internal/media/livekit/client.go   authenticated RoomService and internal token signing
internal/config/livekit.go         optional/atomic media configuration
internal/meeting/service.go        meeting identifiers, titles and initial state
internal/postgres/pool.go          concrete bounded pgx connection pool
internal/postgres/projects.go      parameterized project/key persistence
internal/postgres/meetings.go      parameterized project-scoped meeting persistence
internal/postgres/access.go        atomic ticket/session transitions and scoped reads
internal/*/*_test.go               focused unit/lifecycle tests
internal/postgres/integration_test.go  explicit integration-tag database tests
migrations/00001_create_app_schema.sql  app namespace, no domain tables
migrations/00002_create_projects_and_api_keys.sql  projects and protected key metadata
migrations/00003_create_meetings.sql  scoped meetings and lifecycle constraints
migrations/00004_create_organizer_access.sql  participants, tickets and sessions
internal/httpapi/web.go            built web client and its security headers
internal/httpapi/rate_limit.go     request limits for public exchange routes
Dockerfile                         server, admin, migrations and web client in one image
compose.yaml                       pinned PostgreSQL, optional LiveKit and packaged application
deploy/livekit/livekit.yaml        loopback single-node media configuration
.env.example                       safe sample settings
go.mod / go.sum                    runtime dependency versions and checksums
api/openapi.yaml                   implemented health/project/meeting/access API and future drafts
docs/                              decisions, roadmap, architecture and reports
```

### Startup and request flow

1. `cmd/server.run` calls `config.Load`; invalid input logs a safe error and exits 1.
2. The process configures `slog` and a context canceled by OS termination signals.
3. `app.Run` opens the HTTP listener and constructs a PostgreSQL pool. Pool creation
   is lazy: a correctly configured but unavailable database does not prevent serving.
4. `httpapi.NewHandler` receives the pool's `Ping` operation, project authentication
   callback, meeting service and access service. HTTP code has no PostgreSQL
   driver dependency. V08 also supplies the optional media probe callback.
5. `/healthz` responds directly. `/readyz` calls the callback with inherited
   request cancellation and a maximum two-second deadline.
6. The readiness result maps to safe JSON 200 or 503; raw driver errors are neither
   returned to the caller nor logged with connection credentials.

### Data and migration ownership

The application database is `video` by default. Goose owns its migration history
table; migration 1 creates `app`, and migration 2 adds `app.projects` and
`app.api_keys`. Projects have an ID, name and database-assigned creation time.
Keys have a public ID, project foreign key, name, 32-byte digest, creation time
and optional revocation time. Migration 3 adds meetings; migration 4 adds
participants, organizer tickets and participant sessions. Chat is not persisted.
Readiness verifies connectivity only, not whether migrations were applied.

The pool owns up to ten connections. HTTP shutdown drains requests within the
configured deadline, forcibly closes unfinished HTTP connections if necessary,
and then closes the database pool. Migration tooling owns its own separate
connection lifecycle. PostgreSQL data lives in the project's named volume and
survives a normal container stop/restart.

### Local configuration boundary

Compose reads ignored `.env` for database initialization; the Go process reads
process environment variables only. Credentials are not compiled into the server.
Default HTTP and PostgreSQL host ports are loopback-only: 8080 and 15432.
Generated local credentials and tool binaries are ignored by Git. The local
development superuser is not a proposed production authorization model.

### Administrative flow and credential boundary

`cmd/admin` parses a fixed command vocabulary, loads only database settings and
opens a pool under a ten-second operation context. It wires the concrete
`postgres.ProjectStore` into the small `project.Repository` interface. Project
rules do not depend on flag parsing, JSON or pgx. Only the CLI maps results to
JSON and safe errors to stderr; its pool closes before the process exits.

Project creation validates a trimmed name and generates a `prj_` ID from 16
random bytes. Key issuance generates a separate `key_` ID and a 32-byte random
secret. The full bearer token is `<key_id>.<64 hex secret characters>`. Only its
SHA-256 digest is passed to storage. Successful persistence returns metadata;
only then can the CLI emit the secret once. There is no readback method.

Revocation uses one SQL update scoped to both project ID and key ID. Missing or
out-of-project keys are not found. `COALESCE(revoked_at, CURRENT_TIMESTAMP)` keeps
repeat revocation idempotent. Foreign keys, digest-length checks and timestamps
are enforced in PostgreSQL. Values use parameters; no administrative input is
concatenated into production SQL.

This is local operator administration, not user-facing authorization. V05's HTTP
authentication consumes its stored digests and revocation state. No public
administration endpoints, deletion, key retrieval or automatic rotation exist.
Database commit and terminal output cannot be atomic: an output failure may
leave a created key whose secret is no longer recoverable.

### HTTP project authentication

`RequireProject` accepts one bounded Authorization header with a bearer scheme.
It generates its own request ID, uses a two-second lookup context derived from
the request, and calls `project.Authenticator`. Health probes do not use this
middleware; it wraps the project and meeting endpoints.

The authenticator validates the exact V04 token format before storage access.
`ProjectStore.FindAPIKey` queries by public key ID and joins the owning project,
returning the fixed-size digest and revocation timestamp. No full credential is
sent to PostgreSQL. The calculated and stored SHA-256 digests are compared using
`crypto/subtle.ConstantTimeCompare`. This describes the digest comparison, not
a claim that the entire SQL/network authentication path is constant-time.

Unknown, wrong-secret and revoked keys share the same unauthorized outcome;
malformed/missing headers also map to the same safe 401 shape. Storage failures
and cancellation map to safe 503 errors. Errors include a server-generated
request ID, and no credential/driver details. No authentication errors or
Authorization values are logged by the middleware.

On success, only public `project.Project` metadata is put into the original
request context under a private typed key. The short lookup context is canceled
before the business handler runs, without canceling that handler's request.
`ProjectFromContext` is the downstream access point. Header/query project values
cannot choose the tenant. `GET /v1/project` returns this identity and no key data.

There is no auth cache. Revocation committed before the next lookup is honored;
an already authenticated request is not retroactively interrupted. The server
wires the real PostgreSQL store in `app.Run`. No schema change, OAuth provider,
session system or meeting handlers were part of V05; V06 adds meeting paths,
and V07 adds participant sessions.

### Project-scoped meeting metadata

V06 implements `POST /v1/meetings` and `GET /v1/meetings/{meeting_id}`, both behind
`RequireProject`. HTTP handlers obtain the project only through
`ProjectFromContext`, never from request data. A three-second operation context
inherits request cancellation. `meeting.Service` owns title/ID validation and
random ID generation; `postgres.MeetingStore` owns parameterized SQL.

Creation accepts UTF-8 JSON with exactly one case-sensitive `title` string field.
The transport limits bodies to 8192 bytes and rejects duplicate/unknown fields,
trailing JSON, nulls and other types. The domain trims outer Unicode whitespace
and requires 1–200 Unicode code points without control characters. Each valid
POST generates an independent `mtg_` ID from 16 random bytes; titles are not
unique. There is no idempotency key or safe automatic retry guarantee.

Migration 3 creates `app.meetings` with an owning-project foreign key, title,
state, creation/activation/end timestamps and project index. PostgreSQL assigns
`created_at` and defaults state to `created`. Lifecycle checks prevent an active
row without activation, an ended row without its end time, or reversed times.
Only creation and retrieval are implemented; no state transition is exposed.

The read query includes both `project_id` and `id`. Foreign and missing meetings
map to the same 404; malformed IDs and invalid input map to 400. Oversized bodies
return 413, incorrect/missing Content-Type returns 415, and storage failures
return safe 503. JSON errors use the existing V05 error/request-ID contract.
Successful responses omit project ownership, organizer and internal media data;
they contain only public meeting metadata with UTC/null timestamps, `no-store`
and a server-generated request ID. Creation returns 201 and a relative Location.

V06 introduced no organizer participant, ticket, invitation, room, expiry,
list/update/delete operation or media integration. V07 adds the access described
below. The accepted overall lifecycle
remains `created -> active -> ending -> ended`; subsequent tasks implement those
transitions from verified media events and explicit termination. Invitation
expiry must not be interpreted as meeting expiry. See the [V06 report](report-v06.md).

### Organizer tickets and participant sessions

V07 implements project-authorized `POST /v1/meetings/{meeting_id}/organizer-access`,
public credential exchange `POST /v1/access/organizer/exchange`, and session-only
`GET /v1/session`. `internal/access` validates input and credential classes,
generates cryptographic secrets and passes only lookup IDs/digests to the store.
`AccessStore` enforces credential verification and business state checks within
the atomic SQL operations. `RequireSession` exposes a private typed context,
without letting query/header selectors choose a different project or participant.

Issuance locks the project-scoped meeting, binds its first organizer subject,
and reuses that participant for later requests. Another subject conflicts; the
trusted backend is responsible for authenticating and authorizing that external
user. The partial unique organizer index and composite project/meeting/participant
foreign keys defend the stored relationship. Subsequent issuance updates the
public display name and revokes every older unused ticket before inserting the
new 60-second ticket in the same transaction. Already consumed tickets and
existing sessions are unaffected.

Exchange finds the ticket's stored scope, then follows the same lock order as
issuance: meeting before ticket. It compares SHA-256 digests with
`crypto/subtle.ConstantTimeCompare`, conditionally consumes a live unused ticket,
and inserts a 24-hour session in one transaction. A failed INSERT rolls back the
consumption; concurrent consumers allow only one successful session creation.
Expiry uses PostgreSQL wall-clock time after lock waits. IDs and secrets are
independent random values, with different `otk_`/`ses_` credential prefixes.
No claim is made that the whole SQL/network path is constant-time.

Session authentication checks expiry/revocation on every request, then loads only
the stored participant and scoped meeting. The three-second lookup
context inherits cancellation and is canceled before the business handler gets
the original request context plus verified state. Transaction rollback has its
own bounded cleanup context. Errors do not contain SQL, input credentials or
driver details; unknown/invalid/expired/revoked credentials use uniform 401s.

Self-state never returns the session token, external subject or internal project
ID. It reports media presence as `unknown`: presence is checked only when it affects
a decision. A valid session can read closing/ended
metadata for UI exit handling, while new ticket issuance and exchange are blocked
there. This read grants no media access. New sessions preserve earlier valid
sessions; one-device media ownership remains V09/V10. API-key revocation does not
implicitly revoke the independently issued participant sessions.

Migration 4 adds `app.participants`, `app.organizer_tickets` and
`app.participant_sessions`, a composite unique meeting key, scoped foreign keys,
exact TTL checks and partial uniqueness for a single pending ticket. It adds no
cleanup worker, guest routes, logout/revocation API, cookies or UI. The
[V07 handoff contract](access-v07.md) describes the future browser behavior;
[V07 report](report-v07.md) records actual verification.

### Local LiveKit adapter and independent media readiness

V08's `internal/media` defines SDK-independent room, join-policy and error types.
`internal/media/livekit` owns the official SDK client and protocol grants, with
authenticated check/create/read/delete operations. Business services do not
import SDK types. The adapter currently has no business caller that creates a
room or issues a participant token; those access decisions belong to V10.

The optional Compose media profile runs a single pinned LiveKit 1.14.0 node
without Redis. Its API/WebSocket, ICE/TCP and ICE/UDP mux ports are exposed only
on loopback. This local configuration advertises 127.0.0.1 and does not claim
browser media, cross-device connectivity, TURN or production networking checks.
Credentials are passed from ignored `.env`, never stored in tracked media YAML.

The Go process enables media only with a complete URL/key/secret configuration.
`app.Run` builds the adapter and supplies its `Check` callback to the HTTP layer.
`GET /readyz/media` calls authenticated ListRooms, distinguishes rejected
credentials from timeout/unavailability and exposes only a bounded reason.
Existing liveness and database readiness remain independent. No SDK request is
needed for startup or ordinary project/meeting metadata routes.

RPCs have a two-second total context budget with inherited cancellation and SDK
cloud failover explicitly disabled. Raw SDK/transport messages are discarded
when mapping errors, since they may contain URLs or upstream details. The SDK
uses the shared process HTTP transport; no adapter-owned connection pool or
background media session is started. Temporary integration rooms use a random
`v08_test_` namespace and are removed by their creating test only.

The internal signing primitive produces a five-minute room/identity JWT with
individually explicit publish/subscribe/data permissions. It grants no room
administration, creation/listing/recording or unrelated agent/ingress privileges.
Publication sources are restricted when publishing is enabled, and omitted
when publishing is denied. There is no public media-token HTTP endpoint yet,
and signing alone makes no assertion about device ownership or token revocation.

No SQL schema or application session/lifecycle semantics change in V08. SDK
dependencies and security overrides are pinned in `go.mod`/`go.sum`; no telemetry
server, Redis, gRPC business API or other infrastructure is added. See the
[V08 decision](decisions/0003-v08-livekit.md) and [report](report-v08.md).

## V09 verification architecture

This is an implemented test harness, separate from the application runtime:

```mermaid
flowchart LR
    RUN[scripts/test-livekit-security.ps1] --> BUILD[Static Linux Go test binary]
    RUN --> CMP[compose.v09.yaml: isolated services]
    BUILD --> JWT[V08 application token issuer]
    JWT --> SDK[Go SDK WebRTC test participants]
    SDK --> RELAY[Test-only loopback signalling relay]
    RELAY --> LK[LiveKit 1.14.0: revocation off or on]
    SDK -->|Direct ICE, synthetic RTP and data| LK
    ADMIN[Test-only RoomService calls] --> LK
    LK -->|Refreshed JWT captured in memory| RELAY
    CMP --> LK
```

`security_test.go` defines the scenario matrix;
`security_helpers_test.go` owns random rooms, bounded contexts, participant
cleanup, authentication-rejection assertions and the signalling relay. Both use
the explicit `livekit_security` build tag. `compose.v09.yaml` and the two
`deploy/livekit/v09-*.yaml` configurations expose no host ports and do not alter
the normal `media` service. The runner removes only its isolated services and
restores its process environment. Five existing transitive modules are marked
direct in `go.mod` because these tests now import them; versions and the module
graph are unchanged.

The measured boundary matters for the planned architecture: PostgreSQL device
claims cannot prevent copied-JWT identity takeover at LiveKit, default revocation
has a recent-token gap, and room deletion does not revoke room-name authority.
Explicit participant cutoffs were effective within the running comparison
server, including after room recreation. On 2026-12-11 the owner accepted limited
portfolio guarantees: enforce application device claims and fresh-access checks;
retain permanent business closure with best-effort media disconnection. Copied
JWT takeover/re-entry and non-durable revocation are accepted limits. V09 is
complete and its decision gate is resolved; no extra infrastructure is required
for these guarantees. See
[ADR 0004](decisions/0004-v09-access-guarantees.md) and the
[V09 report](report-v09.md). No access endpoint, business state transition,
production revocation policy, database migration or V10 code is added by V09.

## Planned product components and trust

```mermaid
flowchart LR
    EB[External backend] -->|Project API key| API[Go application API]
    PAGE[External page] -->|iframe| UI[Meeting UI]
    UI -->|Application session| API
    API --> DB[(PostgreSQL)]
    API -->|Server API and token signing| LK[LiveKit]
    UI <-->|Signaling and media| LK
    LK -->|Verified webhooks| API
    API -->|Signed integration events, V24| EB
```

The external backend authenticates its own user before requesting organizer
access. The demo's organizer button is a documented local simplification, not
public production authentication. Display names and browser role fields confer
no authority. The waiting page holds no LiveKit media credential.

The integrating page must not receive the participant's application bearer token
unless explicitly part of a later reviewed contract. It supplies a one-time
exchange to the trusted meeting UI; all backend and media secrets stay server-side.

## Go package boundaries

| Package | Responsibility | Does not own |
| --- | --- | --- |
| cmd/server | Entry point | Business rules |
| internal/app | Wiring, startup/shutdown, worker lifecycle | HTTP policy or SQL |
| internal/config | Environment reading and validation, including optional LiveKit | Secret logging |
| internal/project | Project/key administration and API-key authentication | Participant roles |
| internal/access | Organizer tickets, guest invitations, application sessions, media claims and admission | Media transport |
| internal/meeting | Implemented: title/ID rules, meeting create/get/end and media cleanup | HTTP/SQL/SDK specifics |
| internal/httpapi | Request decoding, authentication middleware, response mapping | Duplicated business rules |
| internal/postgres | SQL and transaction implementations | HTTP response semantics |
| internal/media/livekit | Official SDK/API integration, event verification | Independent product policy |

HTTP handlers call application operations. Application packages define small
interfaces for required persistence/media operations. Storage/media adapters
implement those contracts; `app` wires concrete values. Avoid cyclic imports,
global clients, generic repository frameworks, and speculative packages.

Pass context from HTTP/worker boundaries through database and SDK calls with
appropriate deadlines. Do not hold a database transaction open while waiting
for LiveKit or a webhook destination. Persist intent and recover partial work.
Create package directories only as tasks introduce working functionality.

## Initial logical data model

This is a logical model, not a migration bundle. Add tables only in the task that
needs them. Every project-owned row carries project scope and consistent foreign
keys; queries include authenticated project/meeting predicates. Never rely on
UUID unpredictability as authorization.

| Entity | Key data and constraints | Introduced |
| --- | --- | --- |
| Project | ID, name, created_at | V04 |
| APIKey | Project, public lookup ID, secret digest, revoked_at | V04 |
| Meeting | V06: project, title, state and timestamps; organizer/media mapping follow in access/media tasks | V06 and later |
| Participant | Project/meeting, ID, role, name, optional external subject, admission state | V07/V14 |
| AccessTicket | Meeting/organizer, secret digest, expiry, consumed_at | V07 |
| ParticipantSession | Meeting/participant, secret digest, fixed expiry, revoked_at | V07 |
| Invitation | Meeting, secret digest, expiry=created_at+24h, revoked_at | V14 |
| ConnectionClaim | Participant, current ownership/fence, expiry/freshness and release state | V10; final semantics after V09 |
| Connection | Participant, LiveKit connection SID, join/leave observations and completeness | V13 |
| ReceivedMediaEvent | Unique event ID, processing information and bounded retention | V13 |
| Meeting cleanup | Meeting, failed attempts, retry schedule, time since the media room is absent | V21 |
| IntegrationEvent / Delivery | Stable event ID, project, payload, destination and delivery attempts | V24 |

An organizer is a stable participant created once per meeting; repeated authorized
access requests target the same participant. External subject identifiers are
namespaced by the project and do not authenticate anyone by themselves.

Guests are not global users. A new invitation exchange normally creates a new
participant. A valid stored session resumes the existing participant; it does
not consume another invitation or reset admission. A newly opened guest link
cannot identify an earlier guest from their name.

Use foreign keys and uniqueness constraints for one organizer per meeting,
one current claim per participant, and unique received media event/connection IDs.
Use transactional updates or row locks for ticket consumption, admission, and
meeting lifecycle transitions. Avoid globally unique display-name constraints.

## State machines

```mermaid
stateDiagram-v2
    [*] --> created
    created --> active: First admission decision with confirmed organizer presence
    created --> ending: Explicit end
    active --> ending: Explicit end
    ending --> ended: Media termination confirmed under verified policy
```

Empty media rooms and organizer departure do not reverse activation or end the
meeting. A room may be recreated internally for an open business meeting after
an outage, subject to the V09 token-security decision. Ended business meetings
are never reopened.

Participant admission is separate: organizer is admitted; guests start `waiting`
and transition to `admitted` or `rejected`. Moderation may change `admitted` to
`removed`. Admission does not imply current connection. Connection status may
be `unknown`, especially after missing media events.

Once admission has been granted, organizer absence does not revoke it. A later
reconnect uses the same participant while its session is valid. Session expiry,
removal, and meeting end prevent fresh media access according to policy.

## Credential boundaries

| Credential | Consumer | Scope / lifetime | Persistence |
| --- | --- | --- | --- |
| Project API key | Trusted external backend | One project, until revoked | Digest server-side; secret shown once |
| Organizer ticket | Controlled meeting UI | One organizer/meeting, 60 seconds, one use | Digest and atomic consumption server-side |
| Guest invitation | Guest UI | One meeting, fixed 24 hours, shared and revocable | Digest server-side |
| Application session | Controlled meeting UI | One participant/meeting, 24 hours, revocable | Digest server-side; browser memory, optional sessionStorage |
| LiveKit token | LiveKit browser client | One internal room/identity, explicit grants; issuer TTL 5 minutes, server refresh 10 minutes; neither limits established session duration | No application logging; runtime client handling |

Use cryptographically random opaque application credentials and protected
digests, never plaintext bearer secrets in tables. All credential responses are
`Cache-Control: no-store`. Require HTTPS outside localhost development. Redact
request bodies/headers on credential routes. Invitations/tickets in shareable
links use URL fragments, are exchanged through POST bodies, and are removed
from the UI URL after capture. Set a restrictive referrer policy and avoid
third-party scripts on access pages. Shared invitations remain bearer secrets.

The two bearer schemes in OpenAPI are different credential classes even though
they use the same HTTP Authorization header. API keys cannot substitute for
participant sessions on browser routes; media tokens cannot authenticate the API.

## Main flows

### Create and open as organizer

1. External backend authenticates its user and creates a meeting with its project key.
2. The same trusted backend requests a one-time organizer access ticket.
3. UI consumes the ticket; atomic consumption creates an application session.
4. UI previews devices and requests media access with the application session.
5. Application checks meeting state and connection ownership, then signs explicit
   LiveKit grants; no room-admin server credential is sent to the browser.
6. Confirmed LiveKit organizer presence enables admission. The first admission
   decision that confirms it activates the meeting.

### Guest admission

1. Trusted backend creates a fixed-24-hour invitation.
2. Guest opens the link, supplies a validated display name, and exchanges it for
   a waiting participant session. Invitation lifetime is checked server-side.
3. Guest polls its own state; organizer polls the authorized waiting list.
4. Organizer requests admission or rejection. Backend checks organizer role,
   observed presence, current meeting state, and guest scope in one logical operation.
5. An admitted guest requests media access. Backend rechecks all access rules;
   waiting/rejected/removed participants never receive a fresh token.

Organizer presence is based on authenticated media observation, not a browser
boolean. If presence is unknown, refuse new admission until confirmed. Webhooks
may be late, so admission asks LiveKit directly; see
[ADR 0006](decisions/0006-v14-guest-admission.md). The presence check cannot eliminate every network race: if host
disconnects after a valid admission decision, the existing admission stands.

### Reconnect and device ownership

An SDK reconnect of the existing connection is different from a second device
claim. The application must not issue competing connection credentials while a
valid active claim exists. A page reload may resume only through its existing
session and verified stale/owned-claim recovery. Duplicated tabs cannot become
trusted merely by copying browser storage. Claim and takeover rules are
defined by [ADR 0005](decisions/0005-v10-media-claims.md). Under the accepted V09
decision, these application checks do not prevent direct reuse of a copied media
JWT from evicting the first connection. This is an accepted portfolio limitation, not an unresolved gate.

### End and partial failure

Organizer or trusted project backend requests end. Transactionally move an open
meeting to `ending`, persist required cleanup intent, and block new admission,
tickets, invitation exchanges, and media issuance. Return an honest pending state.
Call LiveKit outside the transaction, retry persisted work after failures/restart,
and only mark `ended` after the agreed media policy is satisfied. Repeated end
requests do not create duplicate operations. Under the accepted V09 policy, this
is permanent business closure with best-effort current-room cleanup; it is not
strict media-token revocation. Cached JWTs can recreate the media room without
reopening the business meeting. Failed cleanup remains pending and recoverable;
application state alone cannot invalidate an existing self-hosted credential.
Retry and repeated-check rules are in [ADR 0007](decisions/0007-v21-meeting-termination.md).

### Events and history

Verify the raw LiveKit request with the official receiver before processing.
Persist/deduplicate event identity and update participation in a transaction.
Track observations rather than treating browser leave notifications as truth.
Reconcile current room membership after gaps or restart; do not invent exact
historical times. Outgoing signed business events use a transactional outbox in
V24 with at-least-once delivery, bounded retries, and destination safeguards.

## Initial HTTP contract

The draft covers health, project-scoped meeting creation/retrieval, organizer
tickets, guest invitations, browser session exchange/self-state, media access,
waiting list, admission/rejection, and explicit end. It is intentionally not an
implementation of future routes. History, moderation details, outgoing webhook
configuration, media webhook ingress, claim renewal, and iframe messages are
expanded in their tasks after relevant gates.

- Versioned application routes start with `/v1`.
- JSON request/response bodies; UTC RFC 3339 timestamps; opaque IDs.
- Tenant scope comes from credentials, not browser-supplied project IDs.
- Unknown fields and invalid types are rejected; bound strings, bodies, and lists.
- Errors contain `code`, safe `message`, and `request_id`.
- 400 invalid request; 401 invalid/expired credential; 403 known role/admission
  denial; 404 absent/out-of-scope resource; 409 conflicting state/device;
  429 rate limit; 503 dependency unavailable. Unknown/unverified credentials do
  not become a tenant or invitation enumeration oracle.
- No shared caching for session, token, meeting, or participant responses.
- Create operations are not automatically safe to retry after an ambiguous
  network failure; do not implement client retries that silently duplicate them.
  End and same-result admission decisions are idempotent; contradictory decisions
  return a conflict. Durable API idempotency keys are deferred unless needed.

## Failure acceptance matrix

| Scenario | Required outcome |
| --- | --- |
| Cross-project meeting ID | No data leak or mutation |
| Browser forges organizer role | Rejected server-side |
| Waiting guest requests media directly | Rejected |
| Organizer absent or presence unknown | New guests remain waiting |
| Organizer loses network after admission | Existing admitted participants continue |
| Previously admitted guest reconnects | No new approval with valid session/claim policy |
| Invitation expires | New exchange denied; existing session not retroactively revoked |
| Ticket consumed twice/concurrently | At most one successful session exchange |
| Second device or copied tab | No new competing credential under verified policy |
| LiveKit unavailable at token/admission operation | Safe failure; no false confirmation |
| End races with admission/token issuance | Serialized application checks; documented media-token boundary |
| End cleanup fails or process restarts | Remains pending; durable work resumes |
| Repeated/delayed media event | Deduplication and no invalid backwards state transition |
| Missing event | Current state reconciled; history uncertainty visible |
| Guest reloads chat | No archive restoration promised |

## V01 verification boundary

Review document links, roadmap task status, contract parsing, local references,
operation IDs, security declarations, and request/response consistency. V01
performed no application builds or tests. V02 adds Go tests for configuration,
HTTP endpoints, startup failure and shutdown; it does not verify media or the
future API. Full OpenAPI validation awaits the selected
validator; V01 structural checks must not be called full specification validation.
See the decision's gates before implementing dependent behavior.
