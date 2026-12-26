# V08 Implementation Report

Date: 2026-12-11. Status: implemented, reviewed and verified on
`feature/media-foundation`; completion recorded in its authorized V08 commit. The owner merged PR #1 as
`a33039a`; local main was fast-forwarded to that commit before creating this
branch. V08 is marked complete for its authorized commit. V09 has not
started. The repository default branch setting was not changed.

## Changed

- Pinned local LiveKit 1.14.0 in an optional Compose media profile, with independent
  credentials and loopback-only API/TCP/UDP ports.
- Added the official Go SDK adapter for authenticated check and room
  creation/retrieval/deletion.
- Added an internal five-minute join-token primitive with explicit room,
  identity, publish/subscribe/data and source permissions.
- Added optional complete/disabled media configuration and public independent
  `GET /readyz/media` diagnostics.
- Added real LiveKit/API/application integration, focused validation/token/error
  tests, updated OpenAPI and implementation documentation.

No database migration, browser media session, business media-access HTTP route,
room-to-meeting mapping, activation, webhook, guest flow or device claim was
introduced. Commit and push were explicitly authorized after review; no new PR
or subsequent implementation stage is included.

## Files

| File | Responsibility |
| --- | --- |
| `compose.yaml` | Digest-pinned LiveKit media profile and process healthcheck; existing PostgreSQL preserved |
| `deploy/livekit/livekit.yaml` | Local single-node networking/configuration without credentials |
| `.env.example` | Safe illustrative media variables; independent real values stay in ignored `.env` |
| `internal/config/livekit.go` | Optional/atomic URL, API-key and secret validation |
| `internal/media/media.go` | Application-facing room/grant/error values without SDK types |
| `internal/media/livekit/client.go` | Official RoomService API, bounded contexts, safe error mapping and token signing |
| `internal/httpapi/media.go` | Independent authenticated media readiness contract |
| `internal/app/app.go`, `internal/httpapi/handler.go` | Optional adapter wiring and probe route |
| Config, HTTP and adapter tests | Input boundaries, status mapping, explicit JWT permissions and actual LiveKit operations |
| Existing tests | Additional callback argument and isolated media environment |
| `go.mod`, `go.sum` | Pinned official SDK and audited transitive graph |
| README, PROJECT, roadmap, architecture, OpenAPI, ADR 0003 | Actual scope, configuration, commands and next gates |

## Flow

```mermaid
flowchart LR
    ENV[Process LiveKit URL/key/secret] --> CFG[Validate complete or disabled configuration]
    CFG --> APP[app.Run]
    APP --> PROBE[GET /readyz/media]
    PROBE --> ADAPTER[internal/media/livekit]
    ADAPTER --> SDK[Official RoomService client]
    SDK --> LK[LiveKit 1.14.0]
    LK --> RESULT[Safe ok / auth failure / timeout / unavailable]
    RESULT --> PROBE
    FUTURE[Future V10 application authorization] -. not implemented .-> SIGN[Internal scoped join-token primitive]
```

Absent media configuration leaves existing metadata APIs usable and returns
503 `not_configured` from the media probe. Partial configuration fails safely.
Configured probes call authenticated ListRooms with a two-second deadline,
without returning rooms or sensitive configuration. Core `/healthz` and database
`/readyz` retain their old contracts even if LiveKit is offline.

The adapter inherits request cancellation, disables SDK region failover/deadline
resetting and maps SDK errors to static application errors. Credentials appear
only in SDK authorization/signing, never logs, tracked config or error output.
Internal room/identity identifiers are bounded ASCII strings; display names
are validated Unicode. Room empty/departure timeouts are 300/20 seconds and do
not terminate the independently stored business meeting.

Tokens grant only one room/identity with explicit booleans and permitted
camera/microphone/screen/screen-audio sources. Denied publishing gets no source
allowlist because LiveKit sources override that boolean. No room admin/create/
list/record, ingress/agent or own-metadata-update privilege is granted. Tokens
are signed/verified in tests; no browser transport or revocation claim follows.

## Versions, dependencies and security review

| Component | Selected |
| --- | --- |
| Go | Existing local 1.27.5; no toolchain replacement/download |
| LiveKit image | `livekit/livekit-server:v1.14.0@sha256:b0d5e14b41154c43a4b0128f58f82be2aa2ed1eaddbc4bb9aec2913b4fc23df2` |
| Official SDK | `github.com/livekit/server-sdk-go/v2 v2.20.1` |
| Protocol/auth | `github.com/livekit/protocol v1.54.1` |
| Twirp error types | `github.com/twitchtv/twirp v8.1.3+incompatible` |
| Development scanner | Local/ignored `govulncheck v1.11.0` |

The official SDK is the planned production integration, not a new architectural
stack. Its transitive WebRTC/telemetry/RPC libraries do not deploy those services.
The SDK requires Go 1.26.8 and is compatible with the retained toolchain. SDK,
server, protocol and Twirp licenses are Apache-2.0; imported module/image notices
remain in their distributions. The repository's own license is still undecided.

Initial `govulncheck` found no reachable vulnerable calls, but reported cel-go
0.29.0 (package advisory), x/net 0.62.0 and x/crypto 0.58.0 (module advisories).
These were not ignored: the final graph pins cel-go 0.30.0, x/net 0.64.0 and
x/crypto 0.61.0; MVS also selects x/sys 0.51.0 and x/text 0.45.0. Final verbose
scan of 75 modules plus the Go standard library reports no vulnerabilities.
Upstream repository advisory endpoints returned no published entries; that
alone was not treated as a clean dependency scan. No container OS/image scan
or guarantee against undisclosed vulnerabilities is claimed.

References for reviewed findings:
[cel-go](https://pkg.go.dev/vuln/GO-2026-6094),
[IDNA](https://pkg.go.dev/vuln/GO-2026-7051),
[proxy trailers](https://pkg.go.dev/vuln/GO-2026-7052),
[unused OpenPGP package](https://pkg.go.dev/vuln/GO-2026-5932).
Pinned upstream version/port/configuration sources are listed in
[ADR 0003](decisions/0003-v08-livekit.md).

## Verification

Used existing Docker Desktop, GCC and local Go/Goose binaries/caches. No volumes
were deleted, no database credentials were changed and no migrations were added
or rolled back in the development database. Only missing local media variables
were generated in ignored `.env`, without printing their values.

| Command/check | Result |
| --- | --- |
| `gofmt` on changed Go files; `gofmt -l` | Passed |
| `go mod tidy` | Passed; graph/checksums updated |
| `docker compose --profile media config --quiet` | Passed; no resolved secrets printed |
| `docker compose --profile media up -d --wait postgres livekit` | Passed; both containers healthy |
| `docker compose --profile media exec -T livekit /livekit-server --version` | Passed; 1.14.0 |
| `go test -race -tags=integration -count=1 -timeout=120s ./...` | Passed on the final graph after security updates; real LiveKit/PostgreSQL and race checks |
| `go test ./...`, `go vet ./...`, `go build ./...` before the authorized commit | Passed; completed integration/race checks were not rerun for documentation changes |
| `go vet -tags=integration ./...` | Passed |
| `go build ./...` | Passed |
| `govulncheck -show verbose ./...` | Final graph: no vulnerabilities found |
| OpenAPI structural checks, links, secret/scope scan, `git diff --check` | Passed; no full OpenAPI validator configured |

The first complete Go suite passed. Security review then justified one repeat
after changing the transitive graph; no load/browser suite or unrelated feature
tests were added. Final output is saved in ignored `.tools/v08-final-checks.log`;
the resolved advisory scan is in `.tools/v08-final-vulnerabilities.log`.

Tests verify real authenticated RoomService availability, creating/getting/
deleting a random test-owned room, real wrong-secret rejection, distinguishing
an offline endpoint, and the real application's media-probe wiring. Token tests
verify signature, identity/room, exact lifetime, explicit booleans, sources and
absence of administrative grants. Unit transport tests check deadline/cancellation
and safe errors; probe tests ensure media failure does not change core readiness.
Existing PostgreSQL/CLI/organizer-session tests also pass with the SDK graph.

Media integration removes only its own `v08_test_*` room. PostgreSQL fixtures
remain in their own random scratch databases. No business meeting is connected
to LiveKit by this stage. The containers remain running for local review.

## Important concepts

- Business meeting state, application sessions, SFU rooms and media JWTs are
  separate lifecycles/credential boundaries.
- A successful unauthenticated process healthcheck does not verify API keys;
  authenticated readiness does.
- Optional JWT pointers can default to allowed in an SDK, so explicit false
  values and source-list semantics must be tested.
- Dependency selection includes the transitive graph and advisory fixes, not
  just the top-level SDK tag.

## Risks and limits

- Browser audio/video, ICE over Windows Docker, TURN, LAN/public access and TLS
  are not verified; only the local server API is exercised here.
- The signing primitive is internal; V10 must enforce session, meeting and
  single-device eligibility before making it reachable from a browser.
- V09 must evaluate removal, stale/refreshed tokens, reconnect and room recreation.
  The pinned release has opt-in token revocation; V08 does not enable/test that
  option or infer immediate exclusion from a short token TTL.
- The SDK uses the process default HTTP transport, with trusted configured
  origins; no separate adapter-owned transport/redirect policy is introduced.
- No schema, activation, webhook or application media-token endpoint is added.
- Full OpenAPI validation and production deployment remain later work.

## Interview preparation

1. **Why separate media readiness?** A media outage need not prevent API-key,
   project or meeting metadata operations; the media probe checks its own dependency.
2. **Why use the official SDK?** It supplies the supported authenticated RoomService
   and signing contracts while the adapter keeps vendor types out of business code.
3. **Does a five-minute token guarantee removal?** No. Reconnect, refreshed tokens
   and configured revocation behavior require the V09 real-media experiments.

## Next step

Next implementation is V09: verify
self-hosted access and revocation behavior before organizer media access in V10.
V09 has not started. V08 is recorded as complete in its authorized commit. See the
[roadmap](ROADMAP.md), [architecture](architecture.md), [decision](decisions/0003-v08-livekit.md)
and [startup commands](../README.md).
