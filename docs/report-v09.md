# V09 Implementation Report

Date: 2026-12-11. Branch: `feature/media-foundation`, based on V08 commit
`dda86b0`. Status: complete. On 2026-12-11 the owner accepted limited portfolio
guarantees and explicitly requested marking V09 complete without a commit or push.
The roadmap checkbox is checked and the V09 guarantee decision gate is resolved.
The owner subsequently authorized the V09 commit and push; this report accompanies
that focused commit. V10 is not started.

## Changed

- Added the explicit `livekit_security` test tag and 16 real WebRTC security
  scenarios across revocation-disabled and revocation-enabled LiveKit 1.14.0.
- Verified grants with synthetic audio/data controls, clock expiry, actual
  server JWT refresh, signalling resume and full SDK rejoin after simulated
  node failure.
- Verified duplicate-identity takeover, original/refreshed JWT reuse after
  removal, permission-downgrade replay, room deletion/recreation, explicit
  cutoffs and revocation of identities that have never connected.
- Added isolated Compose services and a repeatable PowerShell runner that builds
  a static Linux test binary and runs it using the existing pinned server image.
- Documented measured guarantees, unsupported claims, reproduction commands and
  the accepted product decision in ADR 0004, architecture, PROJECT and roadmap.

The owner accepted application device/access enforcement, permanent business
closure with best-effort media disconnection, copied-JWT reuse/takeover limits,
and no durable revocation guarantee. No strict media enforcement infrastructure
is required for this scope. The runtime adapter, business API, PostgreSQL schema
and regular media profile are unchanged. No new module/version is introduced.
`go.mod` only promotes five already pinned indirect modules to direct imports
used by the new tests; `go.sum` is unchanged.

## Files

| File | Responsibility |
| --- | --- |
| `internal/media/livekit/security_test.go` | Behavior matrix with real participants and assertions |
| `internal/media/livekit/security_helpers_test.go` | Fixtures, signed test clock changes, safe handshake checks, refresh relay and cleanup |
| `compose.v09.yaml` | Two isolated, digest-pinned test servers with no host ports |
| `deploy/livekit/v09-baseline.yaml` | Revocation-disabled comparison configuration |
| `deploy/livekit/v09-revocation.yaml` | Revocation-enabled comparison with 11m10s retention |
| `scripts/test-livekit-security.ps1` | Linux cross-compilation, Compose startup, repeated test execution, cleanup/environment restoration |
| `docs/decisions/0004-v09-access-guarantees.md` | Evidence matrix, sources, limitations and owner decision |
| `docs/architecture.md` | Actual verification architecture and separation from production |
| `README.md`, `PROJECT.md`, `docs/ROADMAP.md` | Commands and current gate/status |
| `go.mod` | Existing test imports marked direct, without version changes |

## Flow

1. The runner loads only local LiveKit credentials from ignored `.env` without
   printing values and saves/restores affected process environment variables.
2. Go cross-compiles this package's tagged tests to an ignored Linux binary.
   Compose validates configuration and creates only the isolated test servers.
3. Each test creates a cryptographically random `v09_test_*` room. The existing
   application issuer signs scoped JWTs; the SDK establishes real WebRTC sessions.
4. A test-only loopback relay copies signalling unchanged and captures refreshed
   JWTs in memory. ICE, RTP and data travel directly between clients and LiveKit.
5. Test-only official RoomService calls remove/update participants or delete
   rooms. Assertions check authentication responses, connection state, server
   participant state, data/media delivery and disconnect reasons.
6. Clients disconnect, their room is deleted, and the runner removes only the
   V09 services. PostgreSQL and the normal media server are untouched.

## Verification

Implementation verification used V09-specific checks. No PostgreSQL integration
suite, browser suite, race suite or new security scan was run for V09.
The owner-decision completion update changed documentation only; the existing
runtime test results below were retained rather than rerun. That update was
checked with `git diff --check`, local Markdown reference checks and a consistency
review of the decision/status wording.

| Command | Result |
| --- | --- |
| `gofmt -w internal/media/livekit/security_helpers_test.go internal/media/livekit/security_test.go` | Passed |
| `go vet -tags livekit_security ./internal/media/livekit` | Passed using local Go 1.27.5 |
| `./scripts/test-livekit-security.ps1 -Repeat 2` | Passed: all 16 scenarios twice, 32 scenario executions; each full repetition about 47s |
| `./scripts/test-livekit-security.ps1 -Repeat 1 -TestPattern '^TestLiveKitSecurity$/(baseline\|revocation)/expiry_refresh_and_reconnect$'` | Passed after final relay cleanup adjustment: both scenarios, 24.19s |
| `docker compose -f compose.yaml -f compose.v09.yaml --profile v09 config --quiet` | Passed inside each runner execution, without resolved credential output |
| `git diff --check` | Passed; Git emits informational LF-to-CRLF conversion warnings |
| PowerShell parser check and changed-file credential scan | Passed; no local LiveKit credential values in changed/new files |
| `docker compose --profile media ps` and V09 container filters | Normal LiveKit/PostgreSQL healthy; no V09 containers remain |

For the separately authorized commit, the following checks were also executed
with local Go 1.27.5: `go test ./...`, `go vet -tags livekit_security ./...` and
`go build ./...` all passed. These are ordinary tests/static/build checks, not a
rerun of the PostgreSQL integration suite. A final
`./scripts/test-livekit-security.ps1 -Repeat 1` also passed all 16 real scenarios
in 47.37s; its isolated containers were removed successfully.

The final focused follow-up passed and checks the relay's shutdown synchronization after
review: worker registration and closing state share the same lock, preventing a
new worker from being added while cleanup waits. The full matrix had already
passed twice before this cleanup-only adjustment. Results must not be presented
as a race-detector run.

Earlier diagnostic failures were corrected rather than ignored:

- Windows-host SDK ICE could not reach the advertised loopback candidates;
  the isolated Linux/Docker-network harness fixes the experiment environment.
  It does not certify V08 host/browser connectivity.
- The SDK full-reconnect simulator is newer than the pinned server's supported
  simulator switch. The supported node-failure simulator now proves full rejoin
  by a changed participant SID.
- The room query is ignored in favor of the signed room grant, rather than
  rejected outright. The test checks the actual granted room in the join response.
- `DeleteRoom` emits protocol `ROOM_DELETED`, which the SDK's coarse enum maps
  to `OtherReason`; the test now checks the raw protocol reason.
- Initial test compilation used the SDK token option as a context helper;
  the corrected administrative rejection test uses `NewLiveKitAPI(WithToken(...))`.
  PowerShell binary test flags are quoted to preserve their dotted names.

## Important concepts

- Application authorization versus bearer JWT authority at the media server.
- JWT `nbf`, `exp`, clock tolerance and integer-second cutoff equality.
- Initial token lifetime versus server-refreshed lifetime and established sessions.
- Signalling resume versus full WebRTC rejoin and participant SID changes.
- Revocation cutoff, retention and process-local versus durable state.
- Business meeting identity versus a replaceable LiveKit room instance/name.
- Positive controls, bounded negative observations and reproducible experiments.

## Risks

- Copying a valid JWT lets another connection replace the first identity.
  An application device claim cannot itself enforce reject-second behavior at
  the media boundary.
- Baseline removal is not revocation. Default opt-in removal/update still leaves
  recent JWTs replayable; old permission-bearing refreshes can restore privileges.
- Explicit future cutoffs reject captured JWTs but also delay legitimate token
  reissue for that identity. The tested 30s offset is not a production policy.
- `DeleteRoom` alone does not prevent old JWTs from auto-creating the same name.
- No actual process-restart, revocation-TTL expiry, multi-node, network-partition,
  concurrent token-issuance/removal or browser/client compatibility experiment was
  added. Upstream local storage is in memory; durable revocation is unsupported
  by the current configuration and not claimed as experimentally verified.
- Go-SDK synthetic microphone RTP is verified only inside Docker networking.
  Camera, screen sharing, browsers and the Windows host path remain later checks.

## Interview preparation

1. **Why does a five-minute JWT not imply a five-minute call?** JWT expiry is
   checked for admission; established connections continue and LiveKit issues
   longer-lived refreshed tokens for recovery.
2. **Why is `DeleteRoom` insufficient for permanent termination?** It removes one
   instance; a still-valid room-name JWT can authorize creation/join of another
   instance with the same name.
3. **What does an explicit cutoff add?** It rejects JWTs issued before a selected
   `nbf` threshold, including captured refreshes, while introducing clock,
   retention, persistence and legitimate reissue constraints.

## Next step

The next incomplete task is V10: organizer media access within the accepted
portfolio guarantees. It is not implemented or automatically started. The V09
roadmap completion marker was updated at the owner's explicit request. The owner
then authorized one focused V09 commit and a push of the current branch. No merge
or next-stage implementation is included.
