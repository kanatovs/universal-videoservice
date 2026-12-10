# Organizer Access and Browser Handoff

Status: V07 backend contract implemented. The browser/UI behavior below is a
contract for V11/V25, not implemented or browser-verified UI.

## Credential classes

| Credential | Issuer/consumer | Lifetime and transport |
| --- | --- | --- |
| Project API key | Trusted integrating backend / project routes | Until revoked; one Authorization bearer header; never in browser |
| Organizer ticket | Backend obtains it; controlled meeting UI consumes it | 60 seconds, latest unused ticket only, one JSON POST exchange |
| Participant session | Exchange returns it to controlled UI | 24 hours absolute, one Authorization bearer header; no sliding renewal |

Tokens have distinct prefixes and are not interchangeable. Organizer tickets are
`otk_<32 lowercase hex>.<64 lowercase hex>`; sessions use the same shape with
`ses_`. IDs use 16 random bytes, secrets use 32 independent random bytes. The
database stores only SHA-256 of the complete credential. Lookup IDs are public;
knowing an ID, display name or external subject does not authenticate a caller.

## Backend-to-session flow

1. The integrating backend authenticates and authorizes its own external user.
2. It calls `POST /v1/meetings/{meeting_id}/organizer-access` with its project key
   and exactly `external_subject` and `display_name` string fields.
3. The first request binds one admitted organizer to the meeting. Later requests
   require the same case-sensitive subject, retain that participant and update
   its display name. Another subject returns 409; role transfer is not supported.
4. Issuance returns `ticket` and UTC `expires_at`. It atomically revokes older
   unused tickets; previously issued sessions remain valid.
5. The controlled UI calls `POST /v1/access/organizer/exchange` with exactly the
   `ticket` string in a JSON body. Project keys are unnecessary and not accepted
   as tickets. This endpoint does not assign a role from anonymous input.
6. Successful exchange atomically consumes the ticket and returns a new
   `session_token`, UTC `expires_at`, and public `participant`. Role, admission,
   project and meeting come only from stored relationships.
7. The UI sends the session in `Authorization: Bearer` to `GET /v1/session`.
   Its verified context contains the stored project/meeting/participant. Browser
   role/project/meeting selectors are ignored and cannot override the identity.

Self-state returns public participant and meeting metadata, session expiry and
`organizer_presence: unknown`. It does not return a credential or external
subject. Acquiring a session does not activate a meeting, connect media or claim
a device. Multiple valid sessions can exist for the same organizer; verified
single-device media ownership is a separate V09/V10 concern.

## Expiry, replacement and failure

Database wall-clock time controls the fixed 60-second and 24-hour intervals.
Exchange checks expiry after locks are acquired. The transaction includes both
ticket consumption and session persistence; errors roll back both. At most one
concurrent exchange can succeed. The latest committed issuance supersedes older
unused tickets; requests that finish out of order must not assume their ticket
is the latest just because their HTTP response arrived last.

Unknown, malformed, expired, superseded, consumed, wrong-secret and
meeting-ineligible tickets share the same 401. Invalid/expired/revoked sessions
also share a 401. The JSON error is `code: unauthorized`,
`message: Invalid or expired access credential.`, plus a generated `request_id`.
The bearer challenge realm distinguishes `organizer-exchange` from
`participant-session`; exchange still requires the ticket in its JSON body.

Malformed JSON/fields/values return 400, bodies over 8192 bytes return 413, and
incorrect/missing Content-Type returns 415. Project-authorized issuance uses the
same 404 for missing and foreign meetings, and 409 for a different organizer or
closing/ended meeting. Operational failures return a safe 503. The route's own
storage work has a three-second request-derived deadline, after any project-key
authentication. Raw request bodies/headers and credentials are not logged.

A successful commit and delivery of its HTTP response cannot be atomic. Secrets
cannot be read back. If an exchange response is lost, request another ticket
through the trusted backend rather than assuming the first ticket is reusable.
An inaccessible session may remain until expiry/revocation. New sessions do not
revoke earlier ones; API-key revocation blocks future backend authentication but
does not implicitly revoke participant sessions. Revocation prevents subsequent
authentications, not work already authenticated by an in-flight request.

New tickets/exchanges are blocked in `ending` and `ended`. A still-valid session
can read its own terminal meeting metadata; that is not permission to acquire
media or reopen a meeting. Future mutating/media routes must recheck eligibility.
V07 adds stored revocation state and validation, without a public logout/revoke
endpoint, renewal endpoint, cleanup worker or automatic media disconnection.

## Future browser contract

The controlled UI and application API share an origin. An integrating parent
platform can be on another site; its backend keeps the project key.

- If navigation carries a ticket, put it only in a URL fragment, never a path or
  query. Capture it, remove the fragment with `history.replaceState` immediately,
  and exchange it through the POST body. Do not leave it in persistent links.
- Keep the returned session in page memory. The controlled UI may use
  `sessionStorage` for same-tab reload recovery; never `localStorage`, URLs or
  third-party cookies. Remove stored credentials on expiry, rejection or explicit
  local exit. Do not claim browser storage enforces one-device ownership.
- Use HTTPS outside loopback, a restrictive referrer policy and no third-party
  scripts on credential capture pages. Credential API responses send `no-store`
  and `Referrer-Policy: no-referrer`; these headers alone do not implement the
  future UI's navigation/storage policy. XSS can compromise bearer sessions.
- V25 must define and test allowed frame origins, iframe permission policy and
  any `postMessage` exchange with exact source/origin/target validation. V07 does
  not add iframe messaging, CORS permissions or an arbitrary navigation target.
- A browser must never submit a role/admission/project choice as authority.
  Invalid self-state ends local use; re-entry requires trusted backend access.

See [README examples](../README.md), [architecture](architecture.md),
[OpenAPI](../api/openapi.yaml), and [V07 verification](report-v07.md).
