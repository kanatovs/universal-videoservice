# ADR 0007: Ending a meeting outlives media outages

- Date: 2026-12-27
- Scope: V21

## Context

Ending a meeting changes two systems: PostgreSQL closes access and LiveKit disconnects
people. One transaction cannot cover both, and LiveKit may be down at that moment.
[ADR 0004](0004-v09-access-guarantees.md) also showed that a deleted room comes back when
a client reconnects with a cached token. This happens in practice: after a LiveKit restart
browsers reconnect on their own and recreate the room of an ended meeting.

## Decision

**Request.** `POST /v1/meetings/{meeting_id}/end` accepts a project key or the organizer's
session. One transaction moves the meeting to `ending` and stores a cleanup row. From then
on tickets, invitations, admission and media tokens are refused. The answer is 202 with
the current state; repeating the request is safe.

**Cleanup.** A background task in the server deletes the media room. The meeting becomes
`ended` only after LiveKit confirms that the room is gone.

- Each attempt first schedules the next one, 2 to 32 seconds later. A failure or a crash
  therefore needs no further write to be retried.
- Work is claimed with `FOR UPDATE SKIP LOCKED`, so several servers may run it.
- After the first success the room is checked again: every 5 seconds for a minute, then
  every 30 seconds. A recreated room is deleted and the count starts again.
- The row is removed after the room has been absent for 11 minutes: the ten-minute life of
  a refreshed LiveKit token plus one minute of clock tolerance.

## Alternatives

- **Delete the room inside the request:** an outage would lose the work or block the user.
- **Stop after the first successful deletion:** reconnecting browsers would continue the
  call in an ended meeting.
- **A queue or Redis:** the project has one small job, and PostgreSQL already stores it.

## Consequences

- During an outage the meeting stays `ending`, which is visible in the API.
- A person with a cached token can still return for up to 30 seconds at a time. Strict
  exclusion stays outside the accepted scope of ADR 0004.
- Without LiveKit settings the server runs no cleanup, so an ended meeting stays `ending`
  until a server with these settings starts.
- `ended_at` is the time of the confirmed cleanup, not of the request.
