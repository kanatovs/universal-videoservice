# ADR 0008: One image and one command for the local demonstration

- Date: 2026-12-28
- Scope: V29, and the public-route limits from V27

## Context

Starting a call needed Go, Node.js, a migration tool, two servers and a script. A person
who evaluates the project should need only Docker.

## Decision

**One image.** It holds the server, the `admin` command, Goose with the migrations, and the
built web client. The Compose profile `app` starts PostgreSQL, LiveKit, a migration
container and the server. Profiles for development are unchanged.

**The Go server serves the web client** when `WEB_DIR` is set. The page and the API share
one origin, so no CORS rules or extra proxy are needed. Only `/` and `/assets/` are added.
The page has a content security policy that allows connections to this origin and LiveKit.
It cannot be shown in a frame; V25 will add an allowlist.

**Migrations run in their own container** before the server starts. The server itself still
never changes the schema.

**`admin meeting open`** creates a meeting and prints both links. It uses the same services
as the API and is available only to someone who can already run commands on the server.

**Request limits.** The two public exchange routes allow 30 requests at once and then one
every two seconds, for each client address (each /64 network for IPv6). The counters are in
memory, which is enough for the single server this project supports.

## Alternatives

- **Nginx for the web client:** another container and configuration for a few static files.
- **Files embedded in the Go binary:** `go build` would then require a web build first.
- **Migrations at server startup:** simpler, but every restart could change the schema.
- **Trusting `X-Forwarded-For`:** any client can send it and avoid the limit.

## Consequences

- The package works only on the computer that runs it: ports use loopback, and LiveKit
  advertises `127.0.0.1`. HTTPS and other devices belong to V30.
- Behind Docker or a reverse proxy, clients may share one address and therefore one limit.
  V30 must add a trusted proxy setting.
- The database password becomes part of a URL, so it must not need URL encoding.
