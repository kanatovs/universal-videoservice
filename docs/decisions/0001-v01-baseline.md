# ADR 0001: V01 product and technical baseline

- Date: 2026-12-01
- Status: accepted; V01 completed and included in initial commit `9757894`
- Scope: V01 only; no implementation or dependency installation

V09 follow-up, accepted by the owner on 2026-12-11: [ADR 0004](0004-v09-access-guarantees.md)
qualifies device enforcement at the application boundary and permanent business
termination with best-effort media disconnection. The original baseline below
records V01 intent; its V09 guarantee gate is resolved by that later decision.

## Authority

The owner confirmed the meeting rules and delegated selection of the most
appropriate stack with Go as the backend foundation. The selected implementation
details below stay within that scope. Major new dependencies or changes to the
agreed behavior still need discussion. Explanations are provided on request.

## Identity and Git

- Intended repository: `kanatovs/universal-videoservice` on GitHub.
- Intended Go module: `github.com/kanatovs/universal-videoservice`.
- One root Go module; the example communicates through public HTTP APIs only.
- Primary branch: `main`; initial feature branch: `feature/foundation`.
- This decision originally authorized no commit, push, remote configuration,
  license choice, or publication. Naming alone did not verify repository ownership.
- Subsequent repository state: the owner manually created initial commit
  `9757894` containing V01/V02 and published `feature/foundation` to the configured
  GitHub origin. Local `main` exists at the same commit. No additional commit or
  push is implied by recording that state; license selection remains deferred.

## Confirmed product behavior

1. One organizer, no co-host or role transfer initially.
2. One active device per participant. The application rejects a second active
   device claim; verified reconnect of the existing participant is allowed.
3. Guests need no account. Each new guest requires a manual organizer decision.
4. Waiting exists before the organizer joins; waiting grants no media token.
5. First confirmed organizer media presence activates the business meeting.
6. Organizer departure leaves admitted participants connected; new guests wait.
7. A previously admitted participant may reconnect while their session remains
   valid and admission is not revoked, even if the organizer is absent.
8. Explicit termination is permanent; empty rooms do not automatically end a
   meeting. A never-started meeting may also be terminated.
9. Shared revocable guest invitation lifetime is fixed at 24 hours from creation.
   It is not configurable per request. Expiry prevents new exchanges only.
10. Chat is temporary, with no database archive, reload restoration, or late-join
    backlog. It remains available to connected admitted participants without host.
11. Initial browser coverage: current stable desktop Chrome and Edge. Do not
    describe other browsers or mobile devices as verified supported targets.

## Chosen stack and version policy

| Component | Selected baseline | Pinning point |
| --- | --- | --- |
| Go | 1.27 supported release line; 1.27.4 observed upstream | V02: exact toolchain after release/compatibility recheck |
| HTTP/logging/config | `net/http`, `log/slog`, environment variables | Standard library; no framework/config library |
| PostgreSQL | 18 supported release line; 18.7 observed upstream | V03: exact image patch and digest |
| Database access | `pgx/v5`, `pgxpool`, handwritten SQL | V03: compatible tagged patch in go.mod/go.sum |
| Migrations | Goose v3 CLI, SQL migrations | V03: tagged version; separate explicit command |
| LiveKit | Self-hosted single node; official server SDK v2 | V08: exact server image and SDK compatibility pair |
| Web runtime | Node.js 24 LTS, npm | V11: supported patch; committed package lock |
| UI | React, TypeScript, Vite, official LiveKit client/React packages | V11/V12: compatible stable versions in package lock |
| UI styles/state | Plain CSS, React state, LiveKit state | No CSS framework/global state dependency initially |
| Web checks | TypeScript, ESLint, Vitest, Testing Library | V11: exact development tool versions |
| Browser tests | Playwright, Chromium automation plus manual Chrome/Edge | V28: exact development version and browser build |
| API contract | OpenAPI 3.0.3 | V01 draft; expand with implemented tasks |
| API validation | Redocly CLI as a development tool | Introduce/pin before automated contract validation |
| Local services | Docker Compose specification | V03 and V08; no app orchestration framework |

No versions are specified as `latest` in future reproducible manifests. Version
baselines do not claim a dependency graph has already been built and tested.
Recheck release status before first use; update this decision if compatibility
requires a different supported line. Do not silently download a Go toolchain.

### Selection rationale and dependency boundary

- Standard library HTTP and logging satisfy current requirements directly.
- The standard library has no PostgreSQL driver: pgx supplies PostgreSQL protocol
  support and connection pooling. Explicit SQL keeps tenant predicates visible.
- Goose tracks schema versions; no custom migration engine is warranted. Treat
  it as a development/operations CLI rather than adding an automatic startup step.
- Official LiveKit SDKs supply server API/signing and browser media behavior.
  Do not implement WebRTC or token signing protocols from scratch.
- React and Vite provide component UI and development/build tooling; plain HTML
  remains sufficient for the separate integration example.
- Vitest/Testing Library, Playwright, and Redocly are development tools for UI,
  browser, and contract checks. Their installation is deferred to relevant tasks.
- Review tagged releases, licenses, advisories, transitive dependencies, and
  compatibility at pinning time. Commit lockfiles and retain required notices.
- Do not add an ORM, Redis for business state, message broker, microservices,
  external identity provider, or public SDK to the initial architecture.
- Redis required by a selected LiveKit deployment, if any, must be evaluated in
  V08 rather than conflated with an application cache requirement.

## Deployment and browser access

Use one application process and one LiveKit node initially. PostgreSQL is the
durable state store. Background cleanup, reconciliation, and delivery execute
in the Go process, with persisted work where restart survival is required.

UI and its application API share an origin. The external integrating site may
have a different origin/site. Browser API calls use opaque application bearer
sessions, not project keys or LiveKit tokens. No dependence on third-party cookies.
Keep the session in page memory; the controlled UI may use sessionStorage for
same-tab reload recovery, never localStorage or URLs. Treat XSS as credential
compromise. Exact iframe handoff/origin contract is finalized and tested in V25.

Local service dependencies run under Compose; Go and Vite can run on the host
for development. Go serves built UI assets for the full local bundle. Public
HTTPS/reverse proxy and TURN routing are decided and verified in V30. No hosting
purchase or public deployment is implied.

## Initial engineering policies

| Item | Initial decision |
| --- | --- |
| Guest invitation | Fixed 24 hours; revoke individually; no lifetime request field |
| Organizer one-time ticket | 60 seconds, atomic single consumption |
| Application bearer session | 24 hours absolute, meeting/participant scoped, revocable; does not extend invitation validity |
| Initial LiveKit token | Target 5 minutes; subject to V09 refresh/reconnect verification |
| Lobby polling | Initially 2 seconds, stop on terminal state; back off on failures |
| Participant identity | Server-issued stable ID per participant; display names are not unique identities |
| Device claim | Server-issued connection ownership, reject competing claims; stale claim recovery based on verified presence |
| Meeting timestamp | UTC instants; API RFC 3339; PostgreSQL timestamptz |
| Public identifier | Opaque server-generated string; clients must not infer tenant or media room |
| Request errors | Stable code, safe message, request ID; never SQL/SDK internals |
| Tenant mismatch | Resource lookup behaves as not found, without tenant enumeration |

Session expiry prevents future API/media credential issuance; it is not a claim
that already connected media is instantly disconnected. Guest re-entry without
a valid session creates a new admission request through a valid invitation.

One-device enforcement covers the application claim/issuance boundary. Direct
LiveKit connection and token-reuse behavior is a V09 gate. Do not promise the
first connection can never be displaced until tested against pinned versions.

## Deferred decisions and gates

| Gate | Required before |
| --- | --- |
| Local Go upgrade to selected supported release | V02 verification |
| Pin database image, pgx, Goose and exercise migrations | V03 |
| Single-device lease/refresh and SDK duplicate-identity behavior | V09/V10 |
| Self-hosted token revocation, refreshed credentials, room recreation, termination guarantees | V09, before shipping V20/V21 |
| Exact packages and compatibility, keyboard/device checks | V11/V12 |
| Outgoing webhook destinations, SSRF controls, retry/retention policy | V24 |
| Cross-site frame handoff, allowed origins and browser matrix | V25 |
| Retention/cleanup, license, remote publication, hosting and proxy | Relevant later tasks |

These gates do not block documentation or minimal HTTP startup. They prevent
claims or dependent implementations that require unverified decisions.

## Environment observed during V01

| Command | Observed result |
| --- | --- |
| `go version` | go1.25.5 windows/amd64; below selected baseline |
| `node --version` | v24.20.0 |
| `npm.cmd --version` | 11.19.0 |
| `docker --version` | 29.8.0 |
| `docker compose version` | v5.5.1 |
| `git --version` | 2.45.1.windows.1 |
| `python --version` | 3.12.10; used only for documentation checks |

Only executable versions were inspected. Docker daemon readiness, image pulls,
database startup, builds, media, and networking were not tested. No dependency
or toolchain was installed. No Go module or frontend manifest exists yet.

## Primary references checked

- [Go stable downloads](https://go.dev/dl/?mode=json)
- [Node.js release support](https://nodejs.org/en/about/previous-releases)
- [PostgreSQL supported releases](https://www.postgresql.org/support/versioning/)
- [LiveKit Go SDK module requirements](https://github.com/livekit/server-sdk-go/blob/main/go.mod)
- [LiveKit tokens and grants](https://docs.livekit.io/frontends/reference/tokens-grants/)
- [Goose](https://github.com/pressly/goose)
- [Vite](https://vite.dev/guide/)
- [OpenAPI 3.0.3](https://spec.openapis.org/oas/v3.0.3.html)

Upstream main branches are context, not dependency pins or proof of tagged-release
compatibility. Recheck the exact chosen release at its introduction task.

## V02 toolchain pin

On 2026-12-09, the Go release manifest reports Go 1.27.5. V02 pins the module's
language baseline to `go 1.27.0` and the preferred toolchain to `go1.27.5`.
The system Go remains 1.25.5; use the selected toolchain explicitly and set
`GOTOOLCHAIN=local` during verification to avoid implicit downloads. Local
toolchain preparation is restricted to ignored `.tools/`; no system PATH or
machine-wide installation is modified. See [README](../../README.md).

The initial full-download attempts failed, but range downloads subsequently
completed. The assembled archive matched the official manifest's SHA256 and
the local executable reported Go 1.27.5. The root project, without changing its
module baseline, passed V02 verification. Existing MSYS2 GCC was discovered and
used for race checks; no C compiler was installed. See the
[verification report](../verification-v02.md).
