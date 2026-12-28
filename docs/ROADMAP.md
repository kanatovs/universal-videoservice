# Implementation Roadmap

## Status and operating rules

Planning baseline: 2026-11-29. V01 and V02 are complete and included in the
manually created initial commit `9757894`, published on `feature/foundation`.
V02 verification on Go 1.27.5, including the race detector and real-process signal
handling, passed on 2026-12-09; see the [verification report](verification-v02.md).
The owner explicitly requested reconciliation of V01/V02 completion markers
after that commit. V03's PostgreSQL foundation is complete in published commit
`7cdcf5c`; see its [verification report](report-v03.md). V04's local project/key
administration is complete in published commit `21178c2`; see the
[report](report-v04.md). V05 authentication is complete in commit `13f86ac`; see its
[report](report-v05.md). V06 meeting creation/retrieval is complete in commit `cba97d7`; see the
[report](report-v06.md). V07 organizer access and sessions are complete in `df8d0e6`; see the
[report](report-v07.md). PR #1 was merged into `main` as `a33039a`. V08 local
LiveKit/adapter implementation is complete in its authorized commit; see
the [report](report-v08.md). V09 experiments are complete; on 2026-12-11 the owner
accepted limited portfolio guarantees and explicitly requested marking V09
complete without committing or pushing. See [ADR 0004](decisions/0004-v09-access-guarantees.md)
and the [report](report-v09.md). No browser media participation or UI exists. See
[PROJECT.md](../PROJECT.md) for product scope, confirmed behavior, and boundaries.

Execute only a task explicitly requested by the user. This plan is not permission
to start implementation. Use `PLAN V01`, `IMPLEMENT V01`, `REVIEW V01`,
`EXPLAIN V01`, and `COMMIT V01` for the normal workflow. Do not automatically
advance, commit, push, or deploy. A task checkbox is updated only in its authorized
commit after checks pass. Never create a commit merely to satisfy this list.
V09's documentation-only completion marking is an explicit owner-authorized
exception; it does not imply a commit or authorization to start V10.

The current project for this roadmap is Universal Video Conferencing Platform.
The earlier TaskFlow/LinkPulse/NotifyHub project sequence does not describe this
repository. The latest explicit request establishes this separate project's scope.

Branches use the user's `feature/`, `test/`, `ci/`, and `docs/` conventions.
The owner approved `main` and `feature/foundation`; both exist locally.
The intended module path is `github.com/kanatovs/universal-videoservice`.
V04 through V07 use `feature/meeting-access`, tracking `origin/feature/meeting-access`.
V04 was committed and published as `21178c2`. V05 was committed as `13f86ac`; V06 was published as `cba97d7`. V07 was published as `df8d0e6`.
`feature/foundation` and
`origin/feature/foundation` pointed to `7cdcf5c`,
while local `main` was at `9757894` at the start of V04. V08 work starts from
merged `main` commit `a33039a` on `feature/media-foundation`. `origin` is
`https://github.com/kanatovs/universal-videoservice.git`.
The repository default branch remains `feature/foundation`; V08 does not change
that setting. License selection and further publication require explicit requests.

Every task entry gives its scope, expected files, acceptance checks, prerequisites,
and proposed Conventional Commit. Exact HTTP paths and filenames remain subject
to the contracts and existing code at implementation time.

## Verification policy

- Go changes: `gofmt` on changed Go files, `go test ./...`, `go vet ./...`,
  and `go build ./...` before committing. Run relevant integration tests when
  touching PostgreSQL, LiveKit, authentication, Docker, or API behavior.
- Use `go test -race ./...` when testing shared state and in final verification;
  record any platform/compiler prerequisite or inability to run it.
- Planned web scripts: `npm run typecheck`, `npm run lint`, `npm run test -- --run`,
  and `npm run build`. Define scripts when the web tooling is introduced.
- Database and media integration commands must be documented when introduced;
  unavailable infrastructure means unverified checks, not passing checks.
- Compose changes: `docker compose config --quiet` plus startup and applicable
  readiness/network checks. Keep generated or resolved secrets out of output.
- OpenAPI changes: run the selected contract validator once introduced.
- Documentation-only changes: review links, consistency, and `git diff --check`;
  no empty Go/frontend test setup is required for prose.
- For every task, review the diff, secrets, scope, and working tree before commit.
  Do not overwrite unrelated changes or include them in a task commit.

Integration tests belong beside the relevant Go code or in `tests/integration`
where cross-component setup makes that clearer. Browser end-to-end tests belong
under `web/e2e`. Test setup and commands are added alongside the first tests.

## Phase 1 — Decisions and a runnable backend

Suggested branch: `feature/foundation`.
Study: process lifecycle, HTTP, environment variables, containers, SQL migrations.

- [x] **V01 — Confirm implementation contracts and tooling decisions**
  - Scope: decide module path, supported tool versions, migration tool, initial
    browser targets, and the product defaults listed in PROJECT.md. Define
    activation, reconnect, host absence, expiration, and single-device behavior.
    Record access boundaries, lifecycle, and the initial API/data model.
  - Files: `docs/decisions/`, `docs/architecture.md`, `api/openapi.yaml` draft.
  - Acceptance: normal and failure flows are traceable; unanswered significant
    decisions are explicit blockers for affected tasks. No product code.
  - Verification: documentation review, contract syntax if tooling is available.
  - Dependencies: none.
  - Commit: `docs(architecture): define initial contracts and implementation decisions`.
  - Review artifacts: [decision](decisions/0001-v01-baseline.md),
    [architecture](architecture.md), and [API draft](../api/openapi.yaml).
  - Completion: included with V02 in initial commit `9757894`; no separate V01
    commit was created. Completion marker reconciled at the owner's request.

- [x] **V02 — Create the minimal Go HTTP application**
  - Scope: root module, `cmd/server`, HTTP health response, server timeouts,
    signal handling, graceful shutdown, structured logging, safe configuration.
    Create packages only where justified; no database or media integration.
  - Files: `go.mod`, `cmd/server/`, `internal/app/`, `internal/config/`,
    `internal/httpapi/`, `.gitignore`, `.env.example`, `README.md`.
  - Acceptance: startup, invalid configuration, health, and shutdown are tested;
    ignored local secrets are not tracked.
  - Verification: Go checks; manual start, health request, and stop.
  - Dependencies: V01.
  - Commit: `feat(server): add HTTP application lifecycle and health endpoint`.
  - Review artifacts: Go module, `cmd/server`, `internal/config`, `internal/app`,
    `internal/httpapi`, tests, and [README](../README.md).
  - Completion: initial commit `9757894`, published on `feature/foundation`;
    [verification report](verification-v02.md). Completion marker reconciled
    at the owner's request.

- [x] **V03 — Add local PostgreSQL and versioned migrations**
  - Scope: Compose PostgreSQL service, pgx pool, readiness separate from liveness,
    selected migration tool, first necessary schema, documented safe commands.
    Never automatically destroy a developer's volume or database.
  - Files: `compose.yaml`, `migrations/`, `internal/postgres/`, config, README.
  - Acceptance: empty database migrates successfully; already applied migrations
    are handled correctly; unavailable database affects readiness; connections close.
  - Verification: Go checks, Compose validation, real database migration/readiness tests.
  - Dependencies: V02.
  - Commit: `feat(storage): add PostgreSQL connectivity and migrations`.
  - Implementation artifacts: [storage decision](decisions/0002-v03-postgresql.md),
    Compose, pgx pool, `app` schema migration, PostgreSQL readiness and tests.
    Required checks passed; see the [V03 report](report-v03.md).
  - Completion: committed and published by the owner as `7cdcf5c`.

## Phase 2 — Project isolation and meeting access

Suggested branch: `feature/meeting-access`.
Study: authentication versus authorization, hashes, bearer credentials,
transactions, tenant isolation, and one-time exchanges.

- [x] **V04 — Bootstrap client projects and API keys locally**
  - Scope: minimal trusted administrative command to create a project and an API
    key, show the secret once, and revoke a key. No public admin dashboard/API.
  - Files: `cmd/admin/`, `internal/project/`, SQL storage and migrations.
  - Acceptance: protected key storage, revoked-key state, input validation,
    synthetic fixtures, and actual SQL behavior are tested.
  - Verification: Go checks, PostgreSQL tests, manual bootstrap/revoke.
  - Dependencies: V03.
  - Commit: `feat(projects): add local project and API key administration`.
  - Implementation artifacts: `cmd/admin`, `internal/project`, PostgreSQL store,
    migration 2 and [V04 report](report-v04.md). Completion is recorded in the
    authorized V04 commit; V05 authentication is not included in that commit.
  - Completion: `21178c2`, published on `feature/meeting-access`.

- [x] **V05 — Authenticate project API requests**
  - Scope: API-key verification, authenticated project context, uniform safe
    errors, and credential redaction. No client-supplied tenant override.
  - Files: project logic, `internal/httpapi/`, storage, OpenAPI.
  - Acceptance: missing, malformed, invalid, and revoked keys fail; valid keys
    resolve only their project; logs never expose key material.
  - Verification: Go checks, database-backed authentication tests.
  - Dependencies: V04.
  - Commit: `feat(auth): authenticate project API requests`.
  - Implementation artifacts: authenticator, scoped credential lookup, middleware,
    `GET /v1/project`, OpenAPI and [V05 report](report-v05.md). No new migration
    or dependency. Completion: `13f86ac`.

- [x] **V06 — Create and retrieve project-scoped meetings**
  - Scope: meeting model and initial lifecycle, create/get endpoints, validation,
    scoped SQL queries, consistent public errors, and OpenAPI updates.
  - Files: `internal/meeting/`, HTTP handlers, storage, migrations, OpenAPI.
  - Acceptance: project A cannot retrieve or affect project B's meeting;
    invalid input and absent resources behave as documented.
  - Verification: Go checks, PostgreSQL and HTTP integration tests.
  - Dependencies: V05.
  - Commit: `feat(meetings): add project-scoped meeting creation and retrieval`.
  - Implementation artifacts: meeting service, scoped PostgreSQL store, migration 3,
    protected create/get handlers, contract and [V06 report](report-v06.md).
    Required checks passed; completion: `cba97d7`.

- [x] **V07 — Exchange organizer access for an application session**
  - Scope: trusted backend requests a short-lived organizer access exchange;
    browser consumes it once and receives a scoped application session. Define
    secure browser transport in preparation for embedding; do not expose keys.
  - Files: `internal/access/`, meeting permissions, HTTP, storage/migrations,
    OpenAPI, access documentation.
  - Acceptance: replay, expiry, wrong scope, role forgery, and concurrent
    consumption fail; secrets are not logged or leaked through durable URLs.
  - Verification: Go checks, authentication and PostgreSQL concurrency tests.
  - Dependencies: V06.
  - Commit: `feat(access): add organizer access exchange and application sessions`.
  - Implementation artifacts: `internal/access`, atomic PostgreSQL operations,
    migration 4, organizer issuance/exchange and self-state routes,
    [handoff contract](access-v07.md) and [V07 report](report-v07.md).
    Only the latest unused ticket remains valid; earlier valid sessions survive.
    Required checks passed; completion: `df8d0e6`.

## Phase 3 — Real media and observed participation

Suggested branch: `feature/media-foundation`.
Study: signaling versus media, tracks, SFU, NAT/TURN, JWT grants, webhooks,
event duplication, and partial failures.

- [x] **V08 — Run LiveKit locally and add its server adapter**
  - Scope: pinned local LiveKit configuration, official Go SDK adapter, health
    diagnostics, room API calls, and explicit token grants. No browser lobby yet.
  - Files: `deploy/livekit/`, Compose, `internal/media/livekit/`, config, tests.
  - Acceptance: application can contact real LiveKit; wrong credentials and
    unavailable media service produce safe, distinguishable server diagnostics.
  - Verification: Go checks, Compose validation, real LiveKit adapter tests.
  - Dependencies: V02, V07.
  - Commit: `feat(media): add local LiveKit deployment and server adapter`.
  - Implementation artifacts: optional Compose media profile, pinned server/SDK,
    internal RoomService/token adapter, `GET /readyz/media`, config and tests;
    [decision](decisions/0003-v08-livekit.md) and [V08 report](report-v08.md).
    Required checks passed; completion is recorded in the authorized V08 commit.
    No V09 work included.

- [x] **V09 — Verify self-hosted access and revocation guarantees**
  - Scope: reproducible integration experiments for grants, expiry, refreshed
    tokens, reconnect, removal, room deletion/recreation, and duplicate identity.
    Choose and document the supported exclusion/termination guarantees with the
    owner. Short TTL alone must not be called immediate revocation.
  - Files: media integration tests and `docs/decisions/` security decision.
  - Acceptance: observations match the pinned version; strict guarantees are
    either demonstrated or explicitly unsupported. A requirement mismatch blocks
    dependent shipping tasks until a solution or limitation is agreed.
  - Verification: repeated real media tests, including stale-token reuse.
  - Dependencies: V08.
  - Commit: `test(media): verify self-hosted token and reconnection behavior`.
  - Implementation: isolated real WebRTC experiments and repeatable runner added;
    results and unsupported strict guarantees are recorded in
    [ADR 0004](decisions/0004-v09-access-guarantees.md) and the
    [V09 report](report-v09.md). Completion: owner accepted limited guarantees
    on 2026-12-11 and requested this completion marker without commit/push.
    Application device/access enforcement remains required; strict media
    revocation and permanent prevention of JWT-driven room recreation are outside
    the accepted portfolio guarantee. V09's decision gate is resolved. The owner
    subsequently authorized the V09 commit and push; implementation and decision
    are included in that focused commit. No V10 work is included.

- [x] **V10 — Issue organizer media access** ([ADR 0005](decisions/0005-v10-media-claims.md))
  - Scope: application-session authorization, meeting eligibility, room identity,
    organizer participant identity, and limited media-token issuance. Browser
    moderation still goes through application authorization.
  - Files: meeting/access logic, media adapter, HTTP, OpenAPI.
  - Acceptance: wrong meeting/session/role cannot obtain access; ended or ending
    meetings reject access according to the state contract; expiry is explicit.
  - Verification: Go checks and real LiveKit token integration tests.
  - Dependencies: V09.
  - Commit: `feat(media): issue scoped organizer connection access`.

- [x] **V11 — Create the minimal meeting web application**
  - Scope: React/TypeScript/Vite, API client, access exchange screen, error states,
    minimal styles, and typecheck/lint/test/build scripts. Select lightweight
    test tooling; no full UI redesign or global state library.
  - Files: `web/`, frontend setup documentation.
  - Acceptance: exchange succeeds/fails visibly; credentials are not embedded
    in build configuration; production build works.
  - Verification: web checks, manual page/API interaction.
  - Dependencies: V07, V10.
  - Commit: `feat(web): add meeting application and access exchange`.

- [x] **V12 — Connect the organizer to a real meeting**
  - Scope: LiveKit client integration, local/remote media rendering, basic camera
    and microphone toggles, explicit leave, and resource cleanup.
  - Files: `web/src/features/meeting/`, API client, relevant backend fixes only.
  - Acceptance: organizer connects; a controlled second test participant can
    exchange audio/video; leaving stops local capture and disconnects cleanly.
  - Verification: web/Go checks as applicable; two-browser real media test.
  - Dependencies: V10, V11.
  - Commit: `feat(web): connect meeting participants to LiveKit media`.

- [ ] **V13 — Verify and persist LiveKit participation events**
  - Scope: authenticated webhook ingress, durable event deduplication, connection
    history, activation per V01, and organizer-presence observation. Distinguish
    participant identity from a particular media connection.
  - Files: webhook handler, media adapter, meeting logic, storage/migrations.
  - Acceptance: forged/duplicate/delayed events do not corrupt state; unrelated
    media rooms cannot mutate another meeting; room closure does not by itself
    end the business meeting.
  - Verification: Go checks, database tests, real webhook delivery and replay.
  - Dependencies: V12.
  - Commit: `feat(events): track verified meeting participation`.

## Phase 4 — Guests, manual admission, and meeting controls

Suggested branch: `feature/guest-admission`.
Study: state machines, admission versus presence, authorization races,
reconnection identity, and eventual consistency.

- [x] **V14 — Add guest invitations and waiting sessions** ([ADR 0006](decisions/0006-v14-guest-admission.md))
  - Scope: project-authorized invitation creation/revocation, opaque expiring
    invitation exchange, guest name validation, waiting participant/session, and
    authenticated status polling. No media token before admission.
  - Files: access/meeting logic, HTTP, SQL/migrations, OpenAPI.
  - Acceptance: invalid/revoked/expired invitations fail; guest names never
    confer identity or roles; polling cannot enumerate other guests.
  - Verification: Go checks, database-backed invitation and access tests.
  - Dependencies: V07. ADR 0006 removed the dependency on V13.
  - Commit: `feat(guests): add invitations and waiting guest sessions`.

- [x] **V15 — Implement manual admission and rejection** ([ADR 0006](decisions/0006-v14-guest-admission.md))
  - Scope: organizer waiting-list API, admit/reject operations, presence checks,
    transactional transitions, and guest media access after admission. Define
    observable host-presence consistency; no claim of instantaneous detection.
  - Files: meeting/access services, SQL, handlers, OpenAPI.
  - Acceptance: non-organizers fail; guests wait while host is absent; duplicate
    decisions, admission/end races, cross-project requests, and direct media-token
    requests are tested. Previously admitted reconnect follows V01 policy.
  - Verification: Go checks, PostgreSQL concurrency and LiveKit integration tests.
  - Dependencies: V14, V09.
  - Commit: `feat(admission): add organizer-controlled guest admission`.

- [x] **V16 — Add guest lobby and organizer admission UI**
  - Scope: invitation entry, display name, waiting/rejected/admitted screens,
    cancellable bounded polling, and organizer admit/reject controls.
  - Files: `web/src/features/join/`, `lobby/`, meeting controls and API client.
  - Acceptance: guest cannot bypass lobby; host departure leaves media running
    for admitted participants and keeps new guests waiting; return enables manual
    admission. Polling stops on navigation and terminal states.
  - Verification: web checks and multi-browser guest/organizer scenario.
  - Dependencies: V15.
  - Commit: `feat(web): add guest lobby and organizer admission controls`.

- [ ] **V17 — Add device preview and selection**
  - Scope: prejoin preview, camera/microphone selection, chosen initial mute/video
    state, permission errors, missing devices, and preview cleanup.
  - Files: web join/device components and tests.
  - Acceptance: chosen state carries into the call; permission denial is readable;
    preview does not leave capture running after exit.
  - Verification: web checks, manual allow/deny/no-camera/device-switch scenarios.
  - Dependencies: V16.
  - Commit: `feat(web): add device preview and selection before joining`.

- [ ] **V18 — Add screen sharing and participant presentation**
  - Scope: screen-sharing start/stop, focus layout, participant names and media
    state, responsive controls, and accessible labels for essential actions.
  - Files: meeting UI/components and tests.
  - Acceptance: browser cancellation is handled; stopping sharing restores layout;
    multiple participants remain usable on narrow and desktop viewports.
  - Verification: web checks, two-browser screen-sharing and layout checks.
  - Dependencies: V17.
  - Commit: `feat(web): add screen sharing and participant layouts`.

- [ ] **V19 — Add temporary meeting chat**
  - Scope: LiveKit text transport, page-memory messages, bounded client buffers,
    text-only rendering, input limits, and clear temporary-history behavior.
    No messages in PostgreSQL and no archive/reload history.
  - Files: meeting chat UI and tests, behavior documentation.
  - Acceptance: two connected users exchange text; HTML is rendered safely as
    text; late join/reload behavior is explicit and matches agreed defaults.
  - Verification: web checks and real chat integration scenario.
  - Dependencies: V18, V01 chat decision.
  - Commit: `feat(chat): add temporary in-meeting text messaging`.

- [ ] **V20 — Add organizer moderation**
  - Scope: server-authorized remove/mute or publication restrictions within V09
    guarantees, guest-facing reason, and matching UI. No forced remote microphone
    activation. Admission removal/reissue rules are explicit.
  - Files: meeting service, media adapter, HTTP/OpenAPI, web controls, tests.
  - Acceptance: participant cannot moderate; denied users receive no new media
    token; reconnect attempts with cached/refreshed tokens match documented limits.
  - Verification: Go/web checks, real moderation and token-reuse tests.
  - Dependencies: V16, V09.
  - Commit: `feat(moderation): add organizer participant controls`.

- [x] **V21 — Terminate meetings with recoverable partial failures**
  - Scope: authorized end operation, `ending` state, new-access prohibition,
    persistent pending media cleanup, bounded retry, final confirmation and UI.
    Make end requests idempotent and follow V09 room-recreation guarantees.
  - Files: meeting lifecycle, SQL/migrations, media adapter, HTTP, web, OpenAPI.
  - Acceptance: repeat end is safe; media outage is not reported as success;
    restart resumes pending cleanup; admission/token/end races are tested.
  - Verification: Go/web checks and real outage/restart/end scenarios.
  - Dependencies: V16.
  - Commit: `feat(meetings): add recoverable meeting termination`.

- [ ] **V22 — Reconcile media state and support reconnect UX**
  - Scope: periodic/startup reconciliation with LiveKit, presence freshness,
    connection-lost/reconnecting UI, and recovery without accidental new roles or
    duplicate admission. Preserve uncertainty when historic events were missed.
  - Files: application worker, meeting/storage/media code, web state UI, docs.
  - Acceptance: host/network/backend restarts do not end an open meeting or
    silently admit new guests; missing events recover current presence; no
    fabricated exact participation history is presented.
  - Verification: Go/web checks, event-gap and reconnect integration scenarios.
  - Dependencies: V13, V16, V21.
  - Commit: `feat(recovery): reconcile media presence and meeting reconnections`.

## Phase 5 — External integration

Suggested branch: `feature/platform-integration`.
Study: browser origins, iframe permissions, cookie restrictions, signatures,
durable delivery, and idempotent consumers.

- [ ] **V23 — Add project-scoped participation history API**
  - Scope: paginated participant/connection history, timestamps and completeness
    semantics, authorization, and public data minimization.
  - Files: meeting/storage/HTTP, OpenAPI, tests.
  - Acceptance: reconnects remain separate connections; other projects cannot
    read history; absent or inferred timestamps are not misleading.
  - Verification: Go checks, database and HTTP integration tests.
  - Dependencies: V22.
  - Commit: `feat(history): expose project-scoped meeting participation`.

- [ ] **V24 — Add signed integration webhook delivery**
  - Scope: approved destination configuration, transactional event outbox,
    background delivery in the existing process, signatures, stable event IDs,
    bounded retries/timeouts, replay documentation, and bounded retention.
    No separate broker or service. Define payloads for business versus observed events.
  - Files: integration package added when needed, storage/migrations, worker,
    project configuration, OpenAPI, webhook guide.
  - Acceptance: duplicate deliveries are expected/documented; restart preserves
    queued events; invalid signatures are detectable by an example receiver;
    destination handling addresses SSRF, redirects, response size and timeouts.
    Local demo destinations require an explicit development allowance.
  - Verification: Go checks, database/outbox and real HTTP delivery failure tests.
  - Dependencies: V23, destination-policy decision.
  - Commit: `feat(webhooks): deliver signed integration events with retries`.

- [ ] **V25 — Support secure iframe integration**
  - Scope: frame-origin allowlist, camera/microphone/screen permissions, short-lived
    session handoff, and a minimal validated message contract only where needed.
    UI and application API share an origin; third-party cookies are not assumed.
  - Files: web integration layer, HTTP security/config, OpenAPI and embed guide.
  - Acceptance: denied origins fail; spoofed messages fail; no backend secret is
    exposed; supported browsers work with restrictive cookie settings across
    genuinely different sites, not merely different localhost ports.
  - Verification: Go/web checks, automated embed tests and manual browser checks.
  - Dependencies: V16, V21, session-transport decision.
  - Commit: `feat(embed): add secure iframe meeting integration`.

- [ ] **V26 — Add the minimal example application**
  - Scope: small Go backend and plain HTML/JavaScript that create a meeting,
    exchange organizer access, show a guest invitation, embed the UI, and receive
    signed events. No accounts, independent database, or business application.
  - Files: `examples/basic-integration/` and its README.
  - Acceptance: only public HTTP APIs are used; example secrets remain on its
    server; entire organizer/guest/return/end flow works from documented commands.
  - Verification: Go checks and manual end-to-end integration, event verification.
  - Dependencies: V24, V25.
  - Commit: `feat(example): add minimal backend and iframe integration demo`.

## Phase 6 — Release verification and reproducible delivery

Suggested branches: `test/integration-suite`, `feature/self-hosted-deployment`,
`ci/github-actions`, and `docs/portfolio-release` as appropriate.
Study: threat boundaries, browser testing, readiness, deployment networking,
release reproducibility, and operational diagnostics.

- [ ] **V27 — Complete targeted security and resource limits**
  - Progress: request limits on the public exchange routes and security headers for the
    web page were added with V29. The audit and expiry cleanup remain.
  - Scope: audit existing auth/tenant checks; body sizes, pagination/message bounds,
    sensible request rate limits for public admission/exchange routes, safe errors,
    session/invitation expiry cleanup, security headers and credential redaction.
    Foundational security remains mandatory in earlier tasks, not postponed here.
  - Files: existing middleware/services, config, cleanup and security documentation.
  - Acceptance: cross-tenant and privilege-escalation regression tests pass;
    expired/revoked credentials fail; policies bound resource growth. Retention
    and any destructive cleanup policy require agreement before implementation.
  - Verification: Go/web checks, targeted abuse and expiry integration tests.
  - Dependencies: V26.
  - Commit: `fix(security): enforce release access and resource boundaries`.

- [ ] **V28 — Automate the complete browser acceptance scenario**
  - Scope: selected browser automation tooling, fake-media setup where supported,
    organizer/guest contexts, waiting, admission, return, chat, and termination.
    Keep manual coverage for actual devices, screen selection and real networks.
  - Files: `web/e2e/`, test configuration, documented acceptance checklist.
  - Acceptance: clean reproducible run; negative admission/role checks; no tests
    merely assert implementation details. Document browser/OS coverage limits.
  - Verification: web checks and documented end-to-end command.
  - Dependencies: V27.
  - Commit: `test(e2e): cover the organizer and guest meeting lifecycle`.

- [x] **V29 — Package a complete local demonstration**
  - Scope: backend/frontend images, full Compose profile, health checks,
    persistent volumes, safe example configuration, and example startup option.
    Choose whether the Go server or proxy serves built web assets and document it.
  - Files: Dockerfiles, Compose, deployment config and startup guide.
  - Acceptance: clean checkout starts from documented prerequisites; service
    restarts preserve intended data; normal teardown does not delete user data.
  - Verification: image builds, Compose validation, fresh-environment acceptance.
  - Dependencies: V28.
  - Commit: `feat(deploy): package the complete local demonstration`.

- [ ] **V30 — Document and verify single-server HTTPS deployment**
  - Scope: selected reverse proxy, trusted certificates, domains, firewall/media
    ports and TURN configuration, iframe sites, resource assumptions, backup and
    restore instructions. No Kubernetes, multi-region, or availability claims.
  - Files: `deploy/`, operations and networking docs.
  - Acceptance: actual external-network call verified if a host is provided;
    otherwise mark external deployment unverified. Restore is exercised with
    synthetic data. No purchase/public deployment without user authorization.
  - Verification: configuration validation, available deployment checks, real
    network/browser matrix and documented unexecuted checks.
  - Dependencies: V29, proxy/hosting decisions.
  - Commit: `docs(deploy): add verified single-server deployment guidance`.

- [ ] **V31 — Add continuous verification**
  - Scope: CI for Go formatting/tests/vet/build, web checks, contract validation,
    and practical isolated integration tests with synthetic credentials. Clearly
    separate manual external-network checks from automated checks.
  - Files: `.github/workflows/` if GitHub is selected, supporting scripts/docs.
  - Acceptance: checks run on intended branch/PR events; no real secrets are
    embedded; failures are visible; CI permissions are minimal.
  - Verification: local commands plus actual CI run when a remote is authorized.
    Without a remote run, report configuration as unverified in hosted CI.
  - Dependencies: V29, repository hosting decision.
  - Commit: `ci: verify backend frontend and integration checks`.

- [ ] **V32 — Finish architecture and portfolio documentation**
  - Scope: actual request-flow diagrams, module/file navigation, schema overview,
    API examples, learning notes, troubleshooting, limitations, and neutral demo
    walkthrough. Review licenses/attribution and choose this repository's license.
    Do not claim features, scale, or security guarantees not verified.
  - Files: README, PROJECT, OpenAPI, `docs/`, license/notice files when approved.
  - Acceptance: another developer can follow the setup; examples match real API;
    owner can explain access/admission/media/end/error flows.
  - Verification: docs/contract review and full walkthrough from a clean checkout.
  - Dependencies: V30, V31; unavailable external checks remain explicit limitations.
  - Commit: `docs: document architecture integration and portfolio walkthrough`.

## Final acceptance checklist

- A fresh environment can run the documented demonstration.
- Project A cannot access project B's meetings, guests, history, or events.
- An organizer receives rights only through trusted server-authorized access.
- A guest can enter without an account but cannot bypass manual admission.
- Organizer departure does not disconnect admitted participants or end the meeting.
- New guests wait until the organizer returns and manually admits them.
- Reconnect, multiple tabs, and host-presence behavior match the agreed contracts.
- Devices, audio/video, screen sharing, chat, and explicit leave are usable.
- Chat has no promised persistent history.
- End, moderation, stale tokens, room recreation, and infrastructure failures
  match verified guarantees and clearly documented limitations.
- Signed integration events can be verified and duplicate deliveries handled.
- Iframe integration is tested across sites and browser permission restrictions.
- Tests and builds are actually run; skipped/manual checks are recorded honestly.
- No secrets, workplace materials, or unrelated changes are included.
- No SDK, billing, recording, AI, or other deferred scope is silently added.

## Questions to resolve at their decision points

1. V01 baseline is recorded in [the decision](decisions/0001-v01-baseline.md).
   No license, remote existence, or publication is implied by the chosen name.
2. V02 toolchain issue resolved: verified Go 1.27.5 is installed locally under
   ignored `.tools/`; the root project passed checks. System Go is unchanged.
3. V03/V11: resolve and pin compatible patches/digests for the selected tools;
   dependency installation belongs to the relevant implementation task.
4. V09 resolved on 2026-12-11: owner accepted limited portfolio guarantees in
   ADR 0004. Later stages retain application access checks and honest best-effort
   media cleanup; strict media exclusion/durable revocation is outside scope.
5. V24/V25: destination policy, event retention, browser session handoff, and
   allowed embedding origins.
6. V27/V30: cleanup/retention, domain/host availability, proxy choice, and desired
   browser/network coverage. Ask before any potentially destructive cleanup.

Questions are asked when they affect the next task. Do not require all answers
before discussing or reviewing this plan.
