# Universal Video Conferencing Platform

## Purpose and status

This is an independent learning and portfolio project: a self-hosted video meeting
service built around Go and LiveKit, with a ready-to-use meeting interface and an
integration API. External adoption is welcome but is not a success requirement.

This document consolidates the concept supplied in `Downloads/PROJECT.md` and the
subsequent product discussion. The original file has not been modified. The
implementation plan is in [docs/ROADMAP.md](docs/ROADMAP.md).

V01 decisions and V02's minimal HTTP application are complete and included in
initial commit `9757894`, published on `feature/foundation`.
Implemented: environment configuration, JSON logging, health/readiness endpoints,
and graceful shutdown. V03's PostgreSQL Compose, pgx pooling, SQL migrations and
database readiness are complete in commit `7cdcf5c`. V04's local project/API-key
administration is complete and published in commit `21178c2`. V05 authentication is complete in commit `13f86ac`. V06 meeting creation/retrieval is published as `cba97d7`. V07 organizer access is published as `df8d0e6`; V04-V07 were merged into `main`
as `a33039a`. V08 completes local LiveKit, a server adapter and independent media
readiness on `feature/media-foundation`, recorded in its authorized commit. No browser media participation
or web UI is implemented. V08 completion is recorded in its authorized commit.
Further roadmap tasks, commits, pushes, and deployment require explicit requests.
See [architecture](docs/architecture.md), [accepted decisions](docs/decisions/0001-v01-baseline.md),
and [startup instructions](README.md).

## Independence

Build the implementation independently. Do not copy source code, internal APIs,
schemas, configuration, documentation, design, branding, credentials, or other
private materials from previous workplace projects. Use neutral examples and
synthetic data. Review dependency licenses and preserve required notices.

## Product boundary

External applications keep their own users, authentication, and business rules.
Their trusted backends use this service to create meetings and grant access.
This service owns meeting rules, guest admission, participant permissions, and
integration events. LiveKit owns media transport and signaling. Media does not
pass through the application backend.

The first portfolio release includes:

- Project-scoped REST API and server API keys.
- Meeting creation, retrieval, participation, and explicit termination.
- Organizer and participant roles.
- Guest invitations and manual guest admission.
- Device preview and selection, microphone, camera, and screen sharing.
- Participant display, connection feedback, and reconnection handling.
- Temporary in-meeting text chat without a post-meeting archive.
- Organizer moderation within verified self-hosted LiveKit capabilities.
- Participation history and signed integration webhooks.
- A standalone meeting UI that can also be embedded in an iframe.
- A minimal example integration, reproducible startup, tests, and documentation.

Initial integration methods are REST and iframe. A dedicated public JavaScript or
React SDK, extensive theming, and an administration dashboard are deferred.
Recording, transcription, AI, telephony, billing, native mobile applications,
calendar integrations, recurring meetings, and multi-region operation are outside
the initial release.

## Confirmed meeting rules

- Guest access is required; guests do not need platform accounts.
- Guests require manual admission by the organizer.
- Before the organizer joins, guests wait without media-room access.
- If the organizer disconnects, existing connected participants continue.
- New guests wait until the organizer returns and admits them.
- Organizer disconnection does not itself end the business meeting.
- Organizer return uses the same meeting.
- Post-meeting chat history is not required.

## V01 baseline

Confirmed by the owner on 2026-12-01:

- GitHub owner: `kanatovs`. Retain repository name `universal-videoservice` and
  use `github.com/kanatovs/universal-videoservice` as the intended Go module path.
  This is a naming decision, not evidence that a remote repository exists.
- One organizer identity per meeting; co-hosts and role transfer are deferred.
- One active device per participant at the application claim/issuance boundary;
  copied LiveKit JWTs retain the V09 limitations accepted below.
- A previously admitted participant can reconnect without fresh admission while
  their application session remains valid, admission has not been revoked, and
  the meeting remains open, including while the organizer is absent.
- The lobby is available before the organizer joins. The meeting becomes active
  when the organizer's first media connection is confirmed.
- Explicit termination is permanent for the business meeting; an ended meeting
  cannot be reopened. Media disconnection has the accepted V09 limitations below.
- No automatic termination solely because the organizer or room is absent.
- Shared revocable invitations expire exactly 24 hours after creation; no
  per-invitation lifetime parameter is exposed in the initial API.
- Invitation expiry blocks new invitation exchanges; it does not terminate
  existing participant sessions or the meeting.
- Chat keeps messages in page memory; reload and late join do not restore history.
- Initially support current stable desktop Chrome and Edge; other browsers and
  mobile devices are outside guaranteed initial coverage.
- Use `main` for the primary branch and `feature/foundation` for foundation work.
  Commits and pushes require separate explicit commands.

Engineering choices delegated by the owner:

- Authenticated polling for the lobby; one backend instance and one LiveKit node.
- Reject a second active-device claim rather than deliberately replacing the first.
  Reconnection and stale-claim release follow verified media presence. V09
  established that copied LiveKit JWTs can still displace the first connection;
  the owner accepted that media-boundary limitation for the portfolio scope.
- Tool versions, credential lifetimes other than the fixed invitation lifetime,
  and specific choices are recorded in the accepted V01 decision.

## Architecture

Use a modular Go monolith. Separate HTTP transport, application rules, SQL
storage, and the LiveKit adapter. Introduce interfaces at real external
boundaries; do not create generic repositories or a package per operation.

Proposed components:

| Area | Direction |
| --- | --- |
| Backend | Go 1.27 baseline, `net/http`, `log/slog` |
| Storage | PostgreSQL 18, `pgx/v5`, `pgxpool`, explicit SQL, Goose SQL migrations |
| Media | Self-hosted LiveKit and official Go/client SDKs |
| Meeting UI | React, TypeScript, Vite, suitable LiveKit React components; Node.js 24 LTS |
| Browser state | React state and LiveKit state; no additional global store initially |
| Contract | OpenAPI, maintained with implemented endpoints |
| Development | Docker Compose for external services |
| Deployment | Container images, HTTPS, reverse proxy, verified media networking |

The owner delegated stack selection; V01 selects the tools without installing
them. Exact library patches and container digests are pinned when each component
is introduced, after compatibility and license checks. The reverse proxy is
deferred to V30. Prefer the standard library; obtain approval before adding an
unplanned production dependency or making a major architecture change.

## Repository direction

```text
cmd/server/                  application entry point
cmd/admin/                   local administrative bootstrap, when needed
internal/app/                component wiring and lifecycle
internal/config/             validated configuration
internal/project/            client projects and API keys
internal/access/             invitations, application sessions, access exchange
internal/meeting/            meeting rules, admission, roles, participation
internal/httpapi/            routes, middleware, request and response mapping
internal/postgres/           concrete SQL implementations
internal/media/livekit/      LiveKit SDK adapter and event verification
migrations/                  versioned SQL migrations
web/src/                     meeting UI
examples/basic-integration/  small Go backend and plain HTML/JavaScript
api/openapi.yaml             integration contract
deploy/                      deployment configuration and instructions
docs/                        architecture, decisions, roadmap, verification
```

Create directories only when implementation requires them. Start with one root
Go module. The integration example uses public HTTP APIs, never internal product
packages or direct database access.

## Access and reliability requirements

Distinguish project API keys, guest invitations, one-time access exchanges,
application sessions, and LiveKit tokens. Do not reuse one credential across all
these boundaries. Never put project API keys or LiveKit secrets in the browser.
Store protected representations of opaque credentials where applicable. Redact
credentials from logs and avoid durable credentials in URLs.

Scope every project operation and query to its authenticated project. Enforce
roles and admission on the server, including when media tokens are requested.
An iframe waiting screen alone is not an access control mechanism.

Accepted lifecycle: `created -> active -> ending -> ended`, with `created ->
ending` also permitted. Activation requires confirmed organizer media presence.
`ending` blocks new access while media termination is
pending. A PostgreSQL transaction cannot make a LiveKit request atomic; partial
failures require explicit state, retries, and reconciliation.

LiveKit event delivery is not a durable source of truth on its own. Verify event
authenticity, deduplicate events, and reconcile observed media state after gaps.
Do not rewrite confirmed historical facts based on an unverifiable inference.

V09's real LiveKit 1.14.0 experiments confirm that default removal leaves recent
JWTs reusable even with opt-in revocation, copied JWTs replace the same identity's
first connection, and `DeleteRoom` does not prevent JWT-driven room recreation.
Explicit participant cutoffs reject captured original/refreshed tokens within
the running revocation-enabled server. Process-restart durability is not proven;
the current no-Redis store is process-local. Short token lifetime and refusing
new issuance do not prove immediate exclusion.

On 2026-12-11 the owner accepted these limited guarantees for the portfolio and
completed V09. Later stages must refuse new application access after exclusion
or end and reject competing application device claims. An ended business meeting
remains closed, while media disconnection is best effort: cached/refreshed JWTs
may permit direct re-entry, permission restoration or room recreation. Neither
immediate exclusion, a fixed maximum media-access duration nor durable revocation
is promised. The normal revocation-disabled profile remains unchanged; strict
media enforcement and additional infrastructure are outside the current scope.
The V09 decision gate is resolved; see
[ADR 0004](docs/decisions/0004-v09-access-guarantees.md). Never label best-effort
exclusion as strict revocation.

Embedding requires an explicit session handoff, allowed frame origins, permission
policy, and validation of any `postMessage` source/origin. Test with genuinely
different sites and restrictive browser cookie settings.

## Learning and delivery workflow

Implement one explicitly selected roadmap task at a time. Before editing, inspect
instructions, Git state, prerequisites, and existing code. Explain the purpose,
request flow, and new concepts. Keep changes small and explain new files when
they become necessary.

After implementation, report the result, changed files, checks, limitations,
and the next task briefly. The owner currently requests conceptual explanations,
learning material, and interview questions only when explicitly asked. Never
claim an unexecuted check passed. Do not commit or push without the user's
explicit workflow command. Mark a task complete only during the authorized
commit workflow after its criteria and checks pass.

Repository code, comments, commit messages, and documentation are in English.
Discussion and teaching are in Russian. Explain mechanisms through experiments,
failure scenarios, and tracing requests, rather than requiring memorization.

## Definition of portfolio success

From a clean checkout, another developer can follow the documented setup, run
the service and example, create a meeting, join as organizer and guest, admit the
guest, use media/chat/screen sharing, observe organizer departure and return, and
end the meeting. The owner can explain and debug that complete flow. Published
limitations match actual behavior; production-scale reliability is not implied.
