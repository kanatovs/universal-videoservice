# ADR 0003: Local LiveKit and Server Adapter

- Date: 2026-12-11
- Status: accepted and implemented; V08 commit/push explicitly authorized after review
- Scope: local deployment, RoomService adapter, token-signing primitive and diagnostics

## Versions and sources

- LiveKit server: `v1.14.0`, stable upstream release published 2026-12-10.
- OCI image index: `sha256:b0d5e14b41154c43a4b0128f58f82be2aa2ed1eaddbc4bb9aec2913b4fc23df2`.
- Official Go server SDK: `github.com/livekit/server-sdk-go/v2 v2.20.1`.
- SDK-selected protocol: `github.com/livekit/protocol v1.54.1`.
- SDK transport error classification: `github.com/twitchtv/twirp v8.1.3+incompatible`.
- Existing Go 1.27.5 is retained; SDK requires Go 1.26.8. `GOTOOLCHAIN=local`
  prevents an automatic toolchain download.

The standard library does not implement LiveKit RoomService or its token grant
contract. The already planned official SDK supplies authenticated server API
calls; protocol/auth supplies maintained grant definitions and signing. Handwritten
HTTP/JWT protocol code is unnecessary. The SDK includes WebRTC and telemetry/RPC
libraries transitively; this introduces no gRPC service, metrics stack, Redis
deployment or new application transport. PostgreSQL/pgx remain unchanged. MVS
raises existing indirect x/sync and x/text to the versions required by the SDK.
Advisory review additionally pins cel-go 0.30.0, x/net 0.64.0 and x/crypto 0.61.0
instead of the SDK's older transitive selections. MVS consequently selects
x/sys 0.51.0 and x/text 0.45.0. The final Go graph reports no known vulnerabilities
in `govulncheck`; the initial findings and exact checks are recorded in the report.

LiveKit server, Go SDK, protocol and Twirp use Apache-2.0. Dependencies are used
as modules/images rather than copied/vendored source; upstream licenses/notices
remain in those distributions. Upstream published advisory endpoints were checked;
no published repository advisories were returned. The Go graph is also checked
with pinned `govulncheck v1.11.0`; the actual result is in the V08 report. These
checks are not a guarantee that every future vulnerability is known.

## Local deployment

Use one LiveKit node with its local in-memory routing/room state, without Redis.
The optional Compose `media` profile leaves PostgreSQL-only workflows available.
Publish only loopback: 7880/TCP (RoomService/WebSocket), 7881/TCP (ICE fallback)
and 7882/UDP (ICE mux). Configure node IP 127.0.0.1 and disable external-IP
discovery. This is for a browser on the same host, not a LAN/public deployment.
Actual browser audio/video and Windows Docker ICE reachability are not claimed
verified in V08. TURN, production TLS and remote networking remain V30 work.

`deploy/livekit/livekit.yaml` contains no credentials. Compose passes independent
credentials through `LIVEKIT_KEYS`, populated from ignored `.env`. API key/secret
validation permits alphanumeric/underscore/hyphen values and requires a secret
of 32–256 characters; this also avoids YAML-map injection in that environment
value. Empty profile credentials do not prevent parsing PostgreSQL-only Compose,
but are not a usable media setup. A fresh setup must replace `.env.example` values.
Existing local database values are preserved; new media secrets are generated
without printing or committing them.

The Docker healthcheck uses the unauthenticated HTTP root to verify the process
is serving. The application probe separately calls authenticated ListRooms, so
a running container with incorrect application credentials does not look ready.

## Application boundary

`internal/media` contains small application-facing data/error types.
`internal/media/livekit` isolates SDK types, validates internal identifiers,
and supplies authenticated check/create/get/delete operations. Room creation
uses a 300-second empty timeout and 20-second departure timeout. Deleting an
empty media room never updates/ends a business meeting.

All RPCs inherit cancellation and have a maximum total two-second budget.
`lksdk.WithFailover(ctx, false)` explicitly disables SDK region retries/deadline
resetting for this self-hosted adapter. It does not modify global HTTP state.
The SDK uses its default shared HTTP transport; there is no adapter-owned pool
or background media connection to close. Configuration is trusted server-side,
with HTTP(S)-origin validation and no embedded credentials/query/fragment.
Raw SDK/transport errors are mapped to static safe errors, never wrapped with
their URL or upstream message. Authentication, unavailable service, timeout,
not-found and cancellation remain distinguishable.

`IssueJoinToken` is an internal primitive, not a browser endpoint. It signs one
explicit room/identity for five minutes with individually specified publish,
subscribe and data permissions. Allowed publication sources, when publishing is
enabled, are camera, microphone, screen and screen audio. Denied publishing gets
no source allowlist because LiveKit sources supersede the publish boolean.
No room admin/create/list/record, ingress, agent, hidden/recorder or metadata
update privilege is granted. V10 must enforce application-session/meeting/device
eligibility before invoking this primitive.

## Diagnostics and optional configuration

All three missing `LIVEKIT_URL`, `LIVEKIT_API_KEY`, `LIVEKIT_API_SECRET` disable
the Go integration. Partial configuration is rejected with a safe configuration
error. The server reads process environment only, not `.env` automatically.

`GET /readyz/media` returns JSON 200 `status: ok`, or 503 with a bounded reason:
`not_configured`, `authentication_failed`, `timeout`, `unavailable`. It is public
like existing health probes, but contains no URL, key, token, room list or raw
upstream detail. `/healthz` and PostgreSQL `/readyz` keep their existing meaning;
media failure does not disable meeting/project metadata APIs.

## Boundaries and next gates

No schema migration, media-access endpoint, browser SDK, guest flow, organizer
activation, room-to-business mapping, webhook or device claim is added here.
The server v1.14.0 sample documents opt-in token revocation, disabled by default.
V09 must evaluate its actual configuration/dependencies and stale/refreshed-token
behavior before changing exclusion/termination guarantees. Short JWT lifetime
does not by itself establish immediate revocation.

## References

- [Server release](https://github.com/livekit/livekit/releases/tag/v1.14.0)
- [Pinned server configuration reference](https://github.com/livekit/livekit/blob/v1.14.0/config-sample.yaml)
- [Server Dockerfile](https://github.com/livekit/livekit/blob/v1.14.0/Dockerfile)
- [SDK tag and Go requirements](https://github.com/livekit/server-sdk-go/blob/v2.20.1/go.mod)
- [SDK RoomService client](https://github.com/livekit/server-sdk-go/blob/v2.20.1/roomclient.go)
- [SDK failover behavior](https://github.com/livekit/server-sdk-go/blob/v2.20.1/failover.go)
- [Local development](https://docs.livekit.io/transport/self-hosting/local/)
- [LiveKit ports](https://docs.livekit.io/transport/self-hosting/ports-firewall/)
