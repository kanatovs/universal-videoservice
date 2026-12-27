# Universal Video Conferencing Platform

[![CI](https://github.com/kanatovs/universal-videoservice/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/kanatovs/universal-videoservice/actions/workflows/ci.yml)

A self-hosted backend, written in Go, that lets other applications add video
meetings through a REST API. The service owns projects, meetings and access rules;
[LiveKit](https://livekit.io/) handles the media.

> **Status: in development.** An organizer and guests can hold a call in the browser
> on one machine. Packaging and HTTPS deployment are next.
> See the [roadmap](docs/ROADMAP.md).

## What works today

- **Project isolation:** each client application has its own project and API keys.
  Keys can be revoked, and only their SHA-256 digests are stored.
- **Meetings:** create and retrieve meetings that are visible only to their project.
- **Organizer access:** a single-use 60-second ticket is exchanged for a 24-hour
  session. Consuming the ticket and creating the session is one transaction.
- **Guests:** a shared 24-hour invitation puts each guest in a waiting list. Only an
  organizer who is in the call can admit or reject them.
- **Media access:** an admitted participant receives a five-minute LiveKit token for
  one meeting. A second tab or device is refused while the first one is active.
- **Reliable ending:** the organizer or the client application ends a meeting for
  everyone. Access closes at once; the call is closed in the background and retried
  after LiveKit outages and server restarts.
- **Web client:** guest waiting room, organizer's admit and reject controls, device
  preview, the call itself, screen sharing and chat. It resumes after a reload and
  explains expired links and blocked devices.
- **LiveKit adapter:** room management, room-scoped tokens and a readiness probe
  that checks real credentials.
- **Operations:** JSON logs, health and readiness probes, request deadlines and
  graceful shutdown.

## Stack

Go · `net/http` · PostgreSQL 18 · pgx (no ORM) · Goose migrations · LiveKit ·
React · TypeScript · Vite · Docker Compose · OpenAPI · GitHub Actions

## How it fits together

```mermaid
flowchart LR
    Client[Client application backend] -->|API key| API[Go API]
    Web[Web client] -->|ticket or invitation, then session| API
    Web <-->|audio and video| LK
    API --> DB[(PostgreSQL)]
    API -->|rooms and presence| LK[LiveKit]
```

HTTP handlers call domain services, which use PostgreSQL stores through `pgx`.
Details are in the [architecture document](docs/architecture.md).

## API

| Method and path | Credential | Purpose |
| --- | --- | --- |
| `GET /healthz` | None | Process liveness |
| `GET /readyz` | None | PostgreSQL readiness |
| `GET /readyz/media` | None | LiveKit readiness |
| `GET /v1/project` | Project API key | Current project |
| `POST /v1/meetings` | Project API key | Create a meeting |
| `GET /v1/meetings/{meeting_id}` | Project API key | Retrieve a meeting |
| `POST /v1/meetings/{meeting_id}/end` | Project API key or organizer session | End a meeting permanently |
| `POST /v1/meetings/{meeting_id}/organizer-access` | Project API key | Issue an organizer ticket |
| `POST /v1/access/organizer/exchange` | Ticket | Exchange a ticket for a session |
| `POST /v1/meetings/{meeting_id}/invitations` | Project API key | Create a guest invitation |
| `DELETE /v1/meetings/{meeting_id}/invitations/{invitation_id}` | Project API key | Revoke an invitation |
| `POST /v1/access/guest/exchange` | Invitation | Join the waiting list as a guest |
| `GET /v1/session` | Session token | Current participant and meeting |
| `POST /v1/session/media-access` | Session token | Issue a LiveKit token |
| `GET /v1/meetings/{meeting_id}/waiting-participants` | Organizer session | List waiting guests |
| `POST /v1/meetings/{meeting_id}/participants/{participant_id}/admit` | Organizer session | Admit a guest |
| `POST /v1/meetings/{meeting_id}/participants/{participant_id}/reject` | Organizer session | Reject a guest |

The [OpenAPI document](api/openapi.yaml) also contains a draft of the planned route that ends a meeting.

## Quick start

Requires Go 1.27.5 and Docker with Compose. In Bash:

```bash
cp .env.example .env    # local example values only
docker compose up -d --wait postgres

export DATABASE_URL="$(grep '^DATABASE_URL=' .env | cut -d= -f2-)"
go run github.com/pressly/goose/v3/cmd/goose@v3.30.2 -env none -dir migrations postgres "$DATABASE_URL" up
go run ./cmd/admin project create --name "Demo platform"
go run ./cmd/server
```

Then, in another terminal:

```bash
curl -i http://127.0.0.1:8080/readyz
```

To open a call in the browser, follow
[Join from the browser](docs/development.md#join-from-the-browser).
The [development guide](docs/development.md) has PowerShell commands, API key and
meeting examples, LiveKit setup and the configuration reference.

## Tests

```bash
go test ./...
go vet ./...
cd web && npm ci && npm run typecheck && npm run lint && npm test -- --run
```

CI also runs the integration suite with the race detector against real PostgreSQL
and LiveKit containers. It covers project isolation, concurrent ticket use, guest
admission, expiry, revocation and migration rollback. See [how to run it locally](docs/development.md#verify).

## Known limitations

- Access guarantees were tested against a real LiveKit server. An already issued
  media token can sometimes be reused after a participant is removed; the
  [decision record](docs/decisions/0004-v09-access-guarantees.md) explains what the
  service will and will not promise.
- The Compose setup is for local development, not production.
- No license has been selected yet.

## Documentation

[Development guide](docs/development.md) · [Architecture](docs/architecture.md) ·
[Product scope](PROJECT.md) · [Roadmap](docs/ROADMAP.md) ·
[Decisions](docs/decisions/) · [OpenAPI](api/openapi.yaml)
