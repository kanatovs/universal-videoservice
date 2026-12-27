# ADR 0006: Guest admission checks organizer presence directly

- Date: 2026-12-27
- Scope: V14 and V15; replaces their planned dependency on V13

## Context

A guest needs no account, so the organizer decides about every guest by hand. Only an
organizer who is really in the call may decide, and their first confirmed presence
starts the meeting. The roadmap planned to learn about presence from LiveKit webhooks
(V13).

## Decision

**Presence.** Admit and reject ask LiveKit whether the organizer is in the room at
that moment. This needs no webhook delivery, deduplication or freshness rules.

| Organizer in LiveKit | Result |
| --- | --- |
| Present | Decision stored; a `created` meeting becomes `active` |
| Absent | 409 `organizer_absent`, guest keeps waiting |
| Unknown | 503 `media_unavailable`, guest keeps waiting |

The LiveKit call runs outside the database transaction. The transaction then locks the
meeting and rechecks the organizer session, the meeting state and the guest. Repeating
a decision succeeds; the opposite decision returns 409 `admission_conflict`.

**Invitations.** One link serves many guests for exactly 24 hours. Every exchange
creates a new waiting participant, because a name is not an identity. Revocation and
expiry stop new exchanges only.

**Lobby size.** At most 100 guests with a live session may wait for one meeting. The
next one gets 409 `lobby_full`. The waiting list therefore needs no paging.

## Consequences

- A meeting becomes `active` at the first admission decision, not at the moment the
  organizer joins. Until then no guest could enter anyway.
- The organizer may disconnect between the check and the commit. That decision stands.
- A rejected guest can open the link again and wait as a new participant. The
  organizer's application can revoke the invitation.
- A guest who closes the tab stays in the list until the session expires.
- Anyone with a valid link can fill the lobby. Rate limits belong to V27.
- `GET /v1/session` still reports `organizer_presence: unknown`, so guest polling
  causes no LiveKit requests.
- Connection history still needs V13.
