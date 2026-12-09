# Initial Architecture

Status: V01 design baseline with V02's HTTP foundation implemented for review.
Only configuration, logging, health/readiness, and shutdown are implemented;
the remaining architecture below is a design. Product rules are in
[PROJECT.md](../PROJECT.md); tooling and policies are in
[ADR 0001](decisions/0001-v01-baseline.md). The
[OpenAPI draft](../api/openapi.yaml) describes the initial HTTP boundary; only
`GET /healthz` and `GET /readyz` currently exist. All paths are relative to the
service origin. V02 startup and checks are documented in [README](../README.md).

## Components and trust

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
| internal/config | Environment reading and validation | Secret logging |
| internal/project | Project/key administration and verification | Participant roles |
| internal/access | Invitations, tickets, application sessions | Media transport |
| internal/meeting | Lifecycle, admission, participant permissions | HTTP/SQL/SDK specifics |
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
| Meeting | Project, title, state, organizer participant ID, internal media-room mapping, activation/end timestamps | V06/V07 |
| Participant | Project/meeting, ID, role, name, optional external subject, admission state | V07/V14 |
| AccessTicket | Meeting/organizer, secret digest, expiry, consumed_at | V07 |
| ParticipantSession | Meeting/participant, secret digest, fixed expiry, revoked_at | V07 |
| Invitation | Meeting, secret digest, expiry=created_at+24h, revoked_at | V14 |
| ConnectionClaim | Participant, current ownership/fence, expiry/freshness and release state | V10; final semantics after V09 |
| Connection | Participant, LiveKit connection SID, join/leave observations and completeness | V13 |
| ReceivedMediaEvent | Unique event ID, processing information and bounded retention | V13 |
| PendingMediaOperation | Meeting, operation identity/state, retry schedule | V21 |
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
    created --> active: First confirmed organizer media connection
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
| LiveKit token | LiveKit browser client | One internal room/identity, explicit grants; target TTL 5 minutes | No application logging; runtime client handling |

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
6. Confirmed LiveKit organizer presence activates the meeting and enables admission.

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
may be late; V15 defines a bounded freshness policy and direct media confirmation
when needed. The presence check cannot eliminate every network race: if host
disconnects after a valid admission decision, the existing admission stands.

### Reconnect and device ownership

An SDK reconnect of the existing connection is different from a second device
claim. The application must not issue competing connection credentials while a
valid active claim exists. A page reload may resume only through its existing
session and verified stale/owned-claim recovery. Duplicated tabs cannot become
trusted merely by copying browser storage. Final claim fencing and refresh rules
are an explicit V09/V10 implementation gate, not a proven feature of this draft.

### End and partial failure

Organizer or trusted project backend requests end. Transactionally move an open
meeting to `ending`, persist required cleanup intent, and block new admission,
tickets, invitation exchanges, and media issuance. Return an honest pending state.
Call LiveKit outside the transaction, retry persisted work after failures/restart,
and only mark `ended` after the agreed media policy is satisfied. Repeated end
requests do not create duplicate operations. Expired/stale media tokens and room
recreation must be tested; application state alone cannot invalidate an existing
self-hosted LiveKit credential.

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
