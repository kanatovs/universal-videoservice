# ADR 0004: Measured self-hosted media access guarantees

- Date: 2026-12-11
- Status: accepted by the owner on 2026-12-11; V09 complete in its authorized commit
- Scope: V09 experiments and accepted portfolio guarantees; runtime configuration unchanged

## Context

Application sessions and LiveKit join JWTs are separate credentials. PostgreSQL
can refuse a new application request without invalidating an already issued
LiveKit JWT. The V01 requirements include a single active device, exclusion after
moderation, and permanent explicit meeting termination. These cannot be inferred
from a short JWT lifetime or a successful `DeleteRoom` response.

## Experiment boundary

Both isolated servers use LiveKit 1.14.0 and the V08 image digest. The baseline
has token revocation disabled; the comparison enables it with an 11m10s TTL.
Neither uses Redis. The regular `media` profile is unchanged.

Go SDK 2.20.1 creates actual WebRTC participants. A synthetic Opus silence track
and data messages provide positive delivery controls without recording user
media. A test-only loopback WebSocket relay captures actual server-refreshed JWTs
in memory and forwards signalling unchanged. ICE/media bypass the relay. No SDK
fork, reflection, new library version or persistent token file is used.

The static Linux test binary runs in the same Docker network as the isolated
servers. Running the Windows SDK directly against V08's advertised 127.0.0.1
failed ICE connectivity; that is an environment failure, not an authorization
rejection. The isolated servers advertise container addresses and expose no host
ports. These results do not verify the normal Windows/browser media path.

Every fixture owns a random `v09_test_*` room and disconnects clients before room
cleanup. The runner recreates and removes only the two V09 services. It does not
start, stop or migrate PostgreSQL or change normal media rooms.

## Observed behavior

| Experiment | Revocation disabled | Revocation enabled |
| --- | --- | --- |
| Allowed audio and data | Real RTP and data delivered | Same |
| Explicit denied publish/subscribe/data grants | Denied audio publication absent from server state; no denied media subscription or outgoing data observed | Same |
| `CanSubscribe=false` and incoming data | Incoming data still delivered | Same |
| Join JWT used for room administration | Rejected | Same |
| `room` query attempts to override JWT scope | Joins only the granted room | Same |
| Expired/future JWT outside clock tolerance | Handshake rejected with HTTP 401 | Same |
| Original JWT expires during an established session | Connection remains; token alone does not end a session | Same |
| Server refresh | Signed room/identity-scoped JWT with a ten-minute `exp - nbf` | Same |
| Signalling resume | Same participant SID | Same |
| Simulated node failure and full SDK rejoin | New participant SID, same identity; recovery uses cached refresh | Same |
| Second connection with the same identity/JWT | Second joins, first is evicted with duplicate-identity reason | Same |
| Default `RemoveParticipant` | Disconnects; aged original and recent refresh both rejoin | Aged original rejected; recent refresh still rejoins |
| Removal with explicit future cutoff | Disconnects; aged original and recent refresh both rejoin | Original, aged original, recent refresh and newly minted same-identity JWT rejected |
| Permission downgrade | New refresh carries denied permissions; recent pre-update refresh can restore original permissions on rejoin | Same recent-refresh limitation; aged original rejected |
| `DeleteRoom` | Disconnects with protocol `ROOM_DELETED`; original JWT auto-creates the same name; refresh joins after explicit recreation | Same |
| Explicit identity revocation, then delete/recreate | Not applicable | Old JWT remains rejected within the same server process |
| Explicit revocation of never-connected identity | Not applicable | Old JWT rejected before its first connection |
| Cutoff two minutes ahead | Not used | Rejected as invalid argument |

Negative media/data observations are bounded by the SDK's denied-publication
timeout and an additional subscription observation window, with successful RTP
and data delivery as controls. This is not a proof covering all clients,
codecs, track sources, network conditions or concurrent races.

The expiry test retimes only signed test JWT clock claims. It joins within the
verifier's documented one-minute tolerance, then crosses even that tolerance:
the same JWT receives HTTP 401 on a fresh handshake while its established
participant remains connected. It does not wait for a full five-minute token.

The full-rejoin test uses the server-supported node-failure simulator. The
newer SDK's `SimulateLeaveRequestFullReconnect` request is not handled by server
1.14.0 and was replaced after an initial timeout. This experiment does not restart
the actual server process or demonstrate multi-node failover.

## Interpretation

The application issuer's five minutes are not an upper bound on media access.
LiveKit refreshes participant tokens to ten minutes. Connected sessions can live
beyond the original token's expiry, and a client can copy the refreshed JWT.
Revocation retention must account for server refresh lifetime and verifier clock
tolerance, rather than only the application's issuer lifetime.

The pinned server configuration describes default revocation as a cutoff one
minute before removal. Our aged/recent token comparison demonstrates the
resulting gap. Enabling revocation alone is insufficient for immediate exclusion.

The explicit experiment cutoff is `now + 30s`, inside the server's permitted
60-second range and strictly after captured JWT `nbf` values. This avoids
integer-second equality and also blocks immediate legitimate reissue for that
identity. Thirty seconds is an experiment parameter, not an adopted production
delay. A production implementation must define clock assumptions, cutoff
selection, retention, acknowledgement failures and re-admission deliberately.

`DeleteRoom` terminates one room instance, not the authority embedded in JWTs for
that room name. Renaming the next business room does not stop an old JWT from
auto-creating its old room. Preventing this media-room recreation would require
separate media-access enforcement, outside the limited guarantee accepted below.

Without Redis, the pinned upstream code wires revocation to `LocalStore`, an
in-memory map. That is a source-level persistence limitation, not a measured
restart experiment. We do not claim revocation survives process replacement,
retention expiry, lost state or another node.

## Accepted product decision

On 2026-12-11 the owner explicitly accepted limited guarantees for this portfolio
project and requested completion of V09 without a commit or push. This decision
resolves the V09 guarantee gate and qualifies the earlier V01 wording as follows.
These are requirements for later stages, not claims that their APIs already exist:

1. The application will reject a competing active-device claim and refuse new
   media credentials after participant exclusion or meeting end. Direct reuse of
   a copied LiveKit JWT can still replace the first connection; reject-second
   enforcement at the media boundary is outside the accepted guarantee.
2. Explicit termination remains permanent for the business meeting: it cannot
   be reopened or receive fresh access through the application. Cleanup will
   disconnect participants in the current media room, subject to acknowledged
   API results and recoverable failures. This is best-effort media termination:
   cached JWTs can still recreate/join a room with the same name without reopening
   the business meeting.
3. Moderation and permission changes will remain application-authorized, but
   immediate exclusion of every cached original/refreshed JWT is not guaranteed.
   Recent pre-update tokens may restore media permissions on rejoin. No fixed
   maximum time for continued media access is promised: established connections
   and server refreshes are not bounded by the original five-minute issuer TTL.
4. Durable or cross-node revocation is not guaranteed. The no-Redis store is
   process-local; the explicit-cutoff observations apply within the tested server
   process. The experiments do not establish behavior after restart or retention
   expiry. Strict revocation, an admission gateway, and additional infrastructure
   for those guarantees are outside the current portfolio scope.

The normal media profile continues with revocation disabled. Accepting this
decision does not enable the experiment configuration, adopt its 30-second
cutoff, add Redis or a gateway, or implement V10/V20/V21. The comparison remains
available as evidence if the scope is expanded later.

V20/V21 must preserve honest failure handling: failed media cleanup remains
pending and recoverable, rather than being reported as success. Their UI and
documentation must distinguish permanent application closure from best-effort
media disconnection and must not claim strict token revocation. The earlier
alternative of adding durable media enforcement is deferred, not a V09 blocker.

## Reproduction

Prerequisites: Docker Desktop with Linux containers, V08's local Go 1.27.5 (or
that toolchain on PATH), and independent LiveKit credentials in ignored `.env`.
The script uses the existing `.tools` Go caches. From the repository root:

```powershell
./scripts/test-livekit-security.ps1
```

The default repeats only `TestLiveKitSecurity` twice, with a 240-second binary
timeout. The runner validates Compose without printing resolved credentials,
cross-compiles a static test binary under ignored `.tools`, and uses the already
pinned LiveKit image as its container runtime. Credential values are passed via
environment variables, not literal command arguments or test output. Do not use
resolved `docker compose config`, `docker inspect`, or raw SDK debug logs when
sharing results: they can expose environment credentials or signalling tokens.

For a targeted diagnosis, use Go's slash-separated subtest pattern:

```powershell
./scripts/test-livekit-security.ps1 -Repeat 1 -TestPattern '^TestLiveKitSecurity$/(baseline|revocation)/explicit_remove$'
```

No database URL, API application process, browser, camera or microphone is needed.
Do not run this tag through the general PostgreSQL integration suite. Missing
explicit configuration fails rather than silently skipping experiments.

## References

- [Pinned server configuration, including cutoff and retention](https://github.com/livekit/livekit/blob/v1.14.0/config-sample.yaml)
- [Pinned RoomService removal/update behavior](https://github.com/livekit/livekit/blob/v1.14.0/pkg/service/roomservice.go)
- [Pinned process-local revocation store](https://github.com/livekit/livekit/blob/v1.14.0/pkg/service/localstore.go)
- [Pinned store wiring](https://github.com/livekit/livekit/blob/v1.14.0/pkg/service/wire.go)
- [Pinned SDK recovery behavior](https://github.com/livekit/server-sdk-go/blob/v2.20.1/connection_manager.go)
- [Pinned server-supported simulators](https://github.com/livekit/livekit/blob/v1.14.0/pkg/rtc/room.go)
- [Reproducible experiments](../../internal/media/livekit/security_test.go)
