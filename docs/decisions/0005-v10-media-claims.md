# ADR 0005: One active device through media claims

- Date: 2026-12-27
- Scope: V10, `POST /v1/session/media-access`

## Context

Each participant may use one active device. [ADR 0004](0004-v09-access-guarantees.md)
limits this rule to the application boundary: LiveKit itself lets a copied token
replace the first connection. The application must therefore decide when it may
sign another token, including after a page reload or a crashed tab.

## Decision

Every page load generates a random `connection_attempt_id` and keeps it in memory.
`app.media_claims` stores one owning attempt per participant.

| Situation | Result |
| --- | --- |
| No claim, or the same attempt repeats | Token issued |
| Another attempt, claim younger than 20 seconds | 409 `device_active` |
| Another attempt, participant present in LiveKit | 409 `device_active` |
| Another attempt, participant absent | Takeover, token issued |
| Presence cannot be checked | 503, claim unchanged |

The 20-second window covers the time between receiving a token and appearing in
LiveKit. Responses with 409 `device_active` include `Retry-After`.

The LiveKit call runs outside the database transaction. A takeover names the claim
version it observed, and storage accepts it only if that version is still current.
Two concurrent takeovers therefore have one winner. The claim transaction also
rechecks the session, admission and meeting state.

## Consequences

- A reload can wait up to 20 seconds, or until LiveKit notices the disconnect.
- The attempt ID is not a credential. A caller with the same session and the same
  attempt ID is treated as the same tab, so the UI must not put it in storage that
  duplicated tabs copy, such as `sessionStorage`.
- Tokens issued to an earlier attempt stay valid until they expire. The limits
  accepted in ADR 0004 still apply.
- Issuing access does not activate the meeting. That needs confirmed presence.
