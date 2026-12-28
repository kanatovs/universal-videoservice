# Development guide

Detailed setup, API usage, configuration and verification for local development.
For an overview, start with the [README](../README.md). Run every command from the
repository root. Stage labels such as V08 refer to the [roadmap](ROADMAP.md).

## Run the packaged application (V29)

The [README quick start](../README.md#quick-start) needs only Docker. It builds one image
and starts the Compose profile `app`: PostgreSQL, LiveKit, a container that applies
migrations and exits, and the server with the web client on `127.0.0.1:8080`.

```powershell
docker compose --profile app up -d --build --wait
docker compose --profile app exec server admin meeting open --title "Planning" --name "Alice"
docker compose --profile app logs server
docker compose --profile app down
```

`down` keeps the database volume. The profile uses the same volume as the development
setup below. `meeting open` also creates a project; pass `--project-id` to use an existing
one. Stop the packaged server before running the Go server on the same port. Everything
is reachable from this computer only.

The two exchange routes return 429 `rate_limited` with `Retry-After` after 30 quick
requests from one address. The reasons for this design are in
[ADR 0008](decisions/0008-v29-local-package.md).

Checked on 2026-12-28 from a clean copy with an empty database: startup, stored data after
`down` and `up`, and a call between Edge and Chrome with synthetic devices.

The rest of this guide runs the server and the web client without containers.

## Prerequisites

- Go 1.27.5, pinned in `go.mod`.
- Docker Desktop with its Linux engine and Docker Compose.
- PostgreSQL 18.7, started by the pinned Compose service below.
- Goose v3.30.2 CLI for explicit SQL migrations.

Install Go from [the official distribution](https://go.dev/dl/) and verify its
checksum. With the default `GOTOOLCHAIN=auto`, a recent Go installation downloads
the version pinned in `go.mod` automatically.

## Start PostgreSQL

```powershell
if (-not (Test-Path .env)) { Copy-Item .env.example .env }
```

Use your own local password in the ignored `.env`, updating both
`POSTGRES_PASSWORD` and `DATABASE_URL` consistently. The committed values are
synthetic examples, not production credentials. An existing `.env` must not be
overwritten.

```powershell
docker compose config --quiet
docker compose up -d --wait postgres
```

The service binds only `127.0.0.1:15432` by default. PostgreSQL 18 stores data in
named volume `universal-videoservice_postgres_data`, mounted at
`/var/lib/postgresql`. The image patch and OCI digest are pinned in `compose.yaml`.
Changing `POSTGRES_PORT` also requires changing the URL port. Changing init
credentials does not rewrite credentials inside an already initialized volume.

## Apply migrations

Install the pinned standalone migration tool in the ignored local tool directory:

```powershell
$env:GOBIN = "$PWD\.tools\bin"
go install -tags 'no_clickhouse no_libsql no_mysql no_mssql no_sqlite3 no_vertica no_ydb' github.com/pressly/goose/v3/cmd/goose@v3.30.2
$env:Path = "$PWD\.tools\bin;$env:Path"
goose -version
```

This excludes unneeded database drivers. Goose is an operations/development CLI,
not a dependency linked into the server. The server uses `pgx/v5` v5.13.0.

The Go server reads process environment variables, not `.env`. For the simple
unquoted single-line format in `.env.example`, load only its URL into this terminal
without printing it:

```powershell
$env:DATABASE_URL = ((Get-Content .env | Where-Object { $_ -like 'DATABASE_URL=*' }) -split '=', 2)[1]
$env:GOOSE_DRIVER = 'postgres'
$env:GOOSE_DBSTRING = $env:DATABASE_URL
goose -env none -dir migrations up
goose -env none -dir migrations status
```

Do not put real connection credentials in command arguments or logs. Keep URLs
properly percent-encoded when passwords contain reserved URL characters.
The URL must use `postgres://` or `postgresql://`, an explicit host and database.
`sslmode=disable` is for this loopback-only local setup; use appropriate TLS for
external database connections.

Migration `00001_create_app_schema.sql` creates the `app` namespace. Migration
`00002_create_projects_and_api_keys.sql` adds projects and API-key metadata with
32-byte secret digests. Goose records applied versions in its own metadata table.
Migration `00003_create_meetings.sql` adds project-scoped meeting metadata and
lifecycle constraints. Migration `00004_create_organizer_access.sql` adds organizer
participants, single-use tickets and participant sessions with scoped foreign
keys. Migration `00005_create_media_claims.sql` adds media connection ownership.
Repeating `up` does not reapply a migration.
Migrations never run automatically on server startup. Rollback is a manual
operation and is exercised only on isolated scratch databases in tests; the
initial rollback intentionally has no `CASCADE`.

## Local project and API-key administration

Apply migrations and set `DATABASE_URL` as above. The command is for a trusted
local database operator; it does not expose a public admin API. It reads only
database configuration, so HTTP address/log-level settings do not affect it.

```powershell
go run ./cmd/admin project create --name "Demo platform"
```

Use the returned project ID for key creation:

```powershell
go run ./cmd/admin key create --project-id "prj_<32 lowercase hex characters>" --name "Backend integration"
```

Replace the placeholder with the actual ID. Successful commands emit one JSON
object on stdout. Key creation returns public metadata plus `api_key` exactly
once; save that field securely. There is no secret retrieval command. Never use
API keys or passwords as names, copy them into logs, or commit captured output.

Revoke by project ID and the public key ID, not by passing the secret:

```powershell
go run ./cmd/admin key revoke --project-id "prj_<32 lowercase hex characters>" --key-id "key_<32 lowercase hex characters>"
```

Revocation returns metadata including `revoked_at` and no secret. Repeating the
same revocation preserves its original timestamp. A key ID belonging to another
project is reported as not found and is not changed. A project can have multiple
keys, and revoking one does not revoke the others. Names are trimmed, limited to
100 Unicode characters, and reject control characters; names need not be unique.

The token format is `key_<32 lowercase hex characters>.<64 lowercase hex characters>`.
The secret is 32 cryptographically random bytes; the database stores only a SHA-256
digest of the full token. Project/key IDs use independent random 16-byte values.
API keys have no automatic expiry initially; revocation is explicit. HTTP
authentication checks this stored state on each request without a cache.

Each command has a ten-second operation deadline and closes its pool. Exit codes
are 0 for success/help, 2 for command syntax errors, and 1 for other failures.
Errors go to stderr without raw SQL, URLs, or secret values. If the database write
succeeds but stdout fails, the operation may have completed; an issued secret is
not recoverable. Do not blindly retry ambiguous creation failures.

## Authenticate a backend request

`GET /v1/project` returns the project resolved from an active project API key:
`id`, `name`, and UTC `created_at`. It does not accept a project selector. A caller
cannot override ownership with `X-Project-ID`, a `project_id` query value, or a
client-provided role. Those project selectors are ignored.

After starting the server, use an existing project ID in `$projectID` and capture
the one-time issuance result without printing its secret:

```powershell
$issued = go run ./cmd/admin key create --project-id $projectID --name "Backend" | ConvertFrom-Json
Invoke-RestMethod -Method Get -Uri http://127.0.0.1:8080/v1/project -Headers @{ Authorization = "Bearer $($issued.api_key)" }
```

Project API keys belong in the integrating backend, not a browser. Only the
Authorization bearer header is accepted; URL/body credentials are not used.
Use HTTPS outside loopback development. Do not print headers or captured keys.

Missing, malformed, unknown, wrong-secret and revoked keys receive HTTP 401 with
the same `unauthorized` code and `Invalid or missing API key.` message. The JSON
also contains a server-generated `request_id` matching the `X-Request-ID` response
header. The response includes `WWW-Authenticate: Bearer realm="project-api"`.
Duplicate Authorization headers and headers exceeding 128 bytes are rejected.
Bearer scheme casing is ignored; the opaque token itself is case-sensitive.

Database/lookup failures return HTTP 503 with `service_unavailable` and
`Authentication temporarily unavailable.`; internal errors are not exposed.
Authentication has a maximum two-second lookup deadline and inherits request
cancellation; that short deadline is not imposed on the subsequent handler.
Protected responses use JSON and `Cache-Control: no-store`.

Key revocation affects subsequent authentications after its database commit;
already authenticated requests are not retroactively canceled. No user sessions,
OAuth server, meeting access, API-key creation/revocation HTTP routes, or key
expiry feature were added. `/healthz` and `/readyz` remain public.

## Create and retrieve a meeting

Apply all migrations before using the current API. With the server running
and `$issued.api_key` captured as above:

```powershell
$meeting = Invoke-RestMethod -Method Post -Uri http://127.0.0.1:8080/v1/meetings -Headers @{ Authorization = "Bearer $($issued.api_key)" } -ContentType 'application/json' -Body (@{ title = 'Planning' } | ConvertTo-Json -Compress)
Invoke-RestMethod -Method Get -Uri "http://127.0.0.1:8080/v1/meetings/$($meeting.id)" -Headers @{ Authorization = "Bearer $($issued.api_key)" }
```

Creation returns 201, a relative `Location: /v1/meetings/<meeting_id>` header,
and JSON with `id`, `title`, `state`, `created_at`, `activated_at`, `ended_at`.
The initial state is `created`; activation/end timestamps are null. Retrieval
returns the same stored metadata with 200. Timestamps are UTC; the service
generates opaque `mtg_` IDs followed by 32 lowercase hexadecimal characters.

The title is required, trimmed at both ends, and limited to 1–200 Unicode code
points without control characters after trimming. Duplicate titles are allowed;
each POST creates a new meeting. Ambiguous failures must not be retried blindly:
the API does not provide an idempotency key or duplicate-creation guarantee.

Send UTF-8 `application/json` with exactly one case-sensitive `title` string
field. Unknown/duplicate fields, invalid types, malformed JSON/UTF-8 and trailing
JSON values return 400. The body is limited to 8192 bytes (413 on excess);
missing/incorrect Content-Type returns 415. Invalid meeting IDs return 400.
Missing and other projects' meetings use the same safe 404. Storage failures
return safe 503 errors. The database operation inherits request cancellation with
a maximum three-second deadline. Responses have the V05 request ID/error format
and `Cache-Control: no-store`.

Project ownership comes only from the API key. Creation rejects a `project_id`
body field; header/query selectors cannot override it. Meeting creation adds no
organizer participant, access link, media room, activation or automatic expiry.
The 24-hour invitation rule does not expire a meeting.

## Open organizer access

The integrating backend must authenticate and authorize its own user before
requesting access with its project API key. Use a stable `external_subject` for
that user; the first issuance binds the meeting to this organizer. Another
subject returns 409. A repeated request for the same subject retains its
participant ID and updates its display name.

With `$issued.api_key` and `$meeting.id` captured as above, keep all credentials
in variables and print only public self-state:

```powershell
$ticket = Invoke-RestMethod -Method Post -Uri "http://127.0.0.1:8080/v1/meetings/$($meeting.id)/organizer-access" -Headers @{ Authorization = "Bearer $($issued.api_key)" } -ContentType 'application/json' -Body (@{ external_subject = 'demo-user-1'; display_name = 'Organizer' } | ConvertTo-Json -Compress)
$session = Invoke-RestMethod -Method Post -Uri http://127.0.0.1:8080/v1/access/organizer/exchange -ContentType 'application/json' -Body (@{ ticket = $ticket.ticket } | ConvertTo-Json -Compress)
Invoke-RestMethod -Method Get -Uri http://127.0.0.1:8080/v1/session -Headers @{ Authorization = "Bearer $($session.session_token)" }
```

Tickets expire exactly 60 seconds after database creation and can be consumed
once. New issuance revokes earlier unused tickets. Exchange atomically consumes
the ticket and creates a session lasting 24 hours, without sliding renewal.
Older valid sessions remain valid. This does not implement the later single-device
media claim. The database stores only SHA-256 credential digests.

`external_subject` is case-sensitive, 1–256 Unicode code points with no control
characters or surrounding whitespace. Display names are trimmed, then require
1–100 code points without control characters. Names do not identify/authenticate
users. POST bodies follow the strict UTF-8 JSON/8192-byte limits described above.
Wrong/missing Content-Type returns 415, oversized bodies 413, and invalid data 400.
Foreign/missing meetings return the same 404; a closed meeting or conflicting
organizer returns 409 to the trusted backend.

Exchange returns 201 with `session_token`, `expires_at` and public `participant`.
Invalid, expired, superseded, used or meeting-ineligible tickets share a safe 401.
Session self-state returns public participant/meeting metadata, session expiry and
`organizer_presence: unknown`. A valid session can observe closing/ended metadata;
new issuance/exchange is blocked in those states. No media access is granted.
Invalid/expired/revoked sessions return 401; unavailable storage returns safe 503.
Session lookup and access mutations inherit cancellation with a three-second
deadline. There is no authentication cache or secret readback.

Project keys, tickets and sessions are not interchangeable. Participant sessions
cannot authenticate project-key routes; revoking a project
key blocks new backend requests but does not itself revoke participant sessions.
Credential responses use `no-store` and `Referrer-Policy: no-referrer`. Never
print response credentials or log request bodies/headers. Require HTTPS outside
loopback development. The [browser handoff contract](access-v07.md) describes
future URL-fragment capture, POST exchange and memory/sessionStorage handling;
V07 adds no UI, iframe code, cookies, logout endpoint or public session-revoke API.

## Local LiveKit (V08)

The optional `media` Compose profile uses pinned LiveKit 1.14.0. It does not use
Redis. Configure `LIVEKIT_URL=http://127.0.0.1:7880`, an independent
`LIVEKIT_API_KEY`, and a random `LIVEKIT_API_SECRET` in ignored `.env`. Key values
use letters/digits/underscore/hyphen; the secret must be 32–256 characters
(32 random bytes encoded as 64 hex characters is suitable). Never use a project
API key here or keep the example placeholders for a real instance.

```powershell
docker compose --profile media config --quiet
docker compose --profile media up -d --wait postgres livekit
```

Do not print resolved Compose configuration: it contains credentials. The
healthcheck probes the LiveKit HTTP process; application readiness additionally
validates credentials with an authenticated RoomService call.

The Go server still reads process environment, not `.env`. After setting
`DATABASE_URL` as above, import only the media entries without evaluating the
file as shell code or printing values:

```powershell
foreach ($line in Get-Content -LiteralPath .env) {
    if ($line -match '^(LIVEKIT_URL|LIVEKIT_API_KEY|LIVEKIT_API_SECRET)=(.*)$') {
        [Environment]::SetEnvironmentVariable($Matches[1], $Matches[2], 'Process')
    }
}
go run ./cmd/server
```

In another terminal, `curl.exe -i http://127.0.0.1:8080/readyz/media` returns
200 with `{"status":"ok"}`, or 503 with `status: unavailable` and one safe
`reason`: `not_configured`, `authentication_failed`, `timeout`, `unavailable`.
The probe returns no credentials or room names. `/healthz` and database `/readyz`
remain independent of media availability. Removing all three media variables
from the Go process disables integration; a partial configuration is rejected.

Ports 7880/TCP, 7881/TCP and 7882/UDP are bound to loopback. The tracked local
configuration advertises 127.0.0.1, for clients on this host only. No
cross-device access, TURN, TLS or revocation guarantee is verified
by this stage. The internal adapter can create/read/delete rooms and sign a
five-minute room-scoped token with explicit permissions. See the
[V08 decision](decisions/0003-v08-livekit.md) and
[V08 report](report-v08.md).

To stop only media while keeping PostgreSQL data:

```powershell
docker compose --profile media stop livekit
```

## Request media access (V10)

With LiveKit configured and `$session` captured as above:

```powershell
$attempt = [guid]::NewGuid().ToString('N')
$media = Invoke-RestMethod -Method Post -Uri http://127.0.0.1:8080/v1/session/media-access -Headers @{ Authorization = "Bearer $($session.session_token)" } -ContentType 'application/json' -Body (@{ connection_attempt_id = $attempt } | ConvertTo-Json -Compress)
$media | Select-Object server_url, expires_at, participant_id
```

The response also contains `token`; do not print or log it. Repeating the same
attempt ID is a retry. Another attempt ID returns 409 `device_active` with
`Retry-After` while the first attempt is connecting or present in LiveKit. See
[ADR 0005](decisions/0005-v10-media-claims.md) for the rules and their limits.
Without LiveKit configuration this route returns 503 `media_unavailable`.

## Invite and admit a guest (V14, V15)

With `$issued`, `$meeting` and `$session` (the organizer) captured as above:

```powershell
$api = 'http://127.0.0.1:8080'
$invitation = Invoke-RestMethod -Method Post -Uri "$api/v1/meetings/$($meeting.id)/invitations" -Headers @{ Authorization = "Bearer $($issued.api_key)" }
$guest = Invoke-RestMethod -Method Post -Uri "$api/v1/access/guest/exchange" -ContentType 'application/json' -Body (@{ invitation_token = $invitation.invitation_token; display_name = 'Guest' } | ConvertTo-Json -Compress)

$organizer = @{ Authorization = "Bearer $($session.session_token)" }
(Invoke-RestMethod -Uri "$api/v1/meetings/$($meeting.id)/waiting-participants" -Headers $organizer).participants
Invoke-RestMethod -Method Post -Uri "$api/v1/meetings/$($meeting.id)/participants/$($guest.participant.id)/admit" -Headers $organizer
```

The last request returns 409 `organizer_absent` until the organizer is connected to
the call. Use `reject` instead of `admit` to refuse a guest. The guest polls
`GET /v1/session`, and after admission requests media access with their own session.

To stop new guests, send `DELETE` to `/v1/meetings/{meeting_id}/invitations/{id}` with
the project API key. Guests who already used the link keep their sessions. The rules
are in [ADR 0006](decisions/0006-v14-guest-admission.md).

## End a meeting (V21)

The organizer ends the call with **End meeting** in the browser. A backend uses its
project key:

```powershell
Invoke-RestMethod -Method Post -Uri "$api/v1/meetings/$($meeting.id)/end" -Headers @{ Authorization = "Bearer $($issued.api_key)" }
```

The answer is 202 with state `ending`; reading the meeting shows `ended` about a second
later. To see the recovery, run `docker compose --profile media stop livekit`, end a
meeting and start LiveKit again: the state stays `ending` until LiveKit returns. The
rules are in [ADR 0007](decisions/0007-v21-meeting-termination.md).

Checked on 2026-12-27 in Edge and Chrome with synthetic devices: a normal end, LiveKit
stopped with the Go server killed during the outage, and LiveKit frozen so that requests
timed out.

## Join from the browser

Requires Node.js 24, applied migrations, the running `media` profile and the Go
server started with the LiveKit variables, as described above. Start the web client
in another terminal:

```powershell
cd web
npm ci
npm run dev
```

Then, from the repository root, create a meeting and open it as the organizer:

```powershell
powershell -ExecutionPolicy Bypass -File scripts/open-meeting.ps1
```

On first use the script creates a "Local demo" project and saves its API key in
ignored `.tools/demo-api-key`. Every run creates a new meeting. The organizer link
works once, for 60 seconds; after that, reloading the same tab resumes the session.

The script also prints a guest link that works for 24 hours. Open it in another window
and enter a name. Join as the organizer, then admit the guest from the list above the
call. With `-PassThru` the script opens nothing and returns both links as an object.

Vite serves the UI on `127.0.0.1:5173` and forwards `/v1` to `127.0.0.1:8080`. If
port 8080 is taken, start the server with another `HTTP_ADDR`, set `API_URL` for
`npm run dev`, and pass `-ApiUrl` to the script, for example
`http://127.0.0.1:18080`.

While a guest waits, their page and the organizer's list each ask the server every two
seconds. After a failure the delay doubles up to 30 seconds. Polling stops when the
guest is admitted, rejected or leaves, and when the organizer leaves the call. A guest
who leaves the waiting room stays in the organizer's list until the session expires.

How the client treats credentials:

- The ticket or invitation arrives in the URL fragment and is removed from the address
  at once. An invitation stays in `sessionStorage` until the guest enters a name, so a
  reload does not lose it. Opening the link again adds a new guest.
- The session token stays in `sessionStorage` of the tab until it expires or the
  user chooses Finish. LiveKit tokens stay in memory.
- The connection attempt ID stays in memory, so a duplicated tab is refused while
  the first is in the call. A reload within 20 seconds of joining also waits for
  that window; the client retries automatically.
- LiveKit components save the device choices and the displayed name in
  `localStorage`. No credentials are stored there.

`localhost` and `127.0.0.1` may use a camera without HTTPS. Other devices cannot
join this setup: LiveKit advertises `127.0.0.1` and browsers require HTTPS.

Checked on 2026-12-27 in Edge on Windows with a synthetic camera: preview, two-way
audio and video with a second test participant, leaving, a competing tab, reload,
a used link and blocked devices. The guest scenario was checked the same day with the
organizer in Edge and guests in Chrome: waiting, admission, rejection, two-way audio and
video, the organizer leaving and returning, and a guest returning without the organizer.
Real devices and screen sharing were not checked.

For such scripted checks start the browsers with `--disable-gpu`. Without it, the
synthetic camera sometimes disappeared, even on a page without this client.

## LiveKit access experiments (V09)

V09 adds isolated real WebRTC experiments, not a media-access HTTP endpoint.
Run only this stage's checks with Docker Desktop and the existing local Go
toolchain/ignored `.env` credentials:

```powershell
./scripts/test-livekit-security.ps1
```

The runner repeats the security matrix twice against two temporary, digest-pinned
LiveKit servers on the Docker network (revocation off/on), then removes them.
It uses no PostgreSQL, browser, microphone, new image type, Redis or host ports.
The normal `media` profile is unchanged. A Linux test binary avoids the observed
Windows SDK/loopback ICE failure; host/browser connectivity is still unverified.

Measured limitations: copied JWTs replace an existing connection with the same
identity; default removal can leave recent tokens reusable even with revocation
enabled; `DeleteRoom` allows old JWTs to recreate the same room name. An explicit
participant cutoff rejects captured original/refreshed JWTs within the running
revocation-enabled server. On 2026-12-11 the owner accepted limited portfolio
guarantees: later application APIs must reject competing device claims and new
access after exclusion/end; media disconnection is best effort, cached JWT reuse
remains possible, and durable revocation is not promised. Business meeting end
remains permanent. V09 is complete and included in its authorized commit;
V10 is not started.
See [ADR 0004](decisions/0004-v09-access-guarantees.md) for the accepted
decision, matrix and reproduction details, and the [V09 report](report-v09.md).

## Run

With `DATABASE_URL` set in the current terminal:

```powershell
go run ./cmd/server
```

In another terminal:

```powershell
curl.exe -i http://127.0.0.1:8080/healthz
curl.exe -i http://127.0.0.1:8080/readyz
```

- `/healthz`: HTTP 200, `{"status":"ok"}`; checks the application process only.
- `/readyz`: pings PostgreSQL with a maximum two-second deadline. Success returns
  HTTP 200, `{"status":"ok"}`; database failure returns HTTP 503,
  `{"status":"unavailable"}` without internal error details.
- Both endpoints use JSON and `Cache-Control: no-store`.
- Readiness checks connectivity, not the migration version. Apply migrations
  explicitly before using future application features.
- The process can start while PostgreSQL is offline if the connection configuration
  is valid; liveness remains available and readiness recovers when PostgreSQL does.
- Unsupported methods return 405; unknown paths return 404, currently using
  standard-library plain-text errors.

Stop with Ctrl+C, or SIGTERM on supported systems. For direct signal checks,
build and run the executable rather than the `go run` wrapper:

```powershell
go build -o bin/server.exe ./cmd/server
.\bin\server.exe
```

The server drains HTTP requests before closing its PostgreSQL pool. The pool is
limited to 10 connections, has a two-second connection timeout, one-hour maximum
connection lifetime, and 30-minute maximum idle time. Request cancellation is
passed to readiness checks. Database parse errors never log the raw URL.

To stop only this database while retaining its data:

```powershell
docker compose stop postgres
```

Do not delete volumes to fix startup or migration errors. Normal stop preserves
data; never run destructive cleanup against an existing developer database.

## Configuration

`.env.example` documents the variables. Compose reads `.env` for its PostgreSQL
service; the Go process reads only its own environment.

| Variable | Default | Accepted values |
| --- | --- | --- |
| `HTTP_ADDR` | `127.0.0.1:8080` | Host and numeric port 1..65535; bracket IPv6 |
| `HTTP_SHUTDOWN_TIMEOUT` | `10s` | Positive Go duration |
| `LOG_LEVEL` | `INFO` | DEBUG, INFO, WARN, ERROR; case-insensitive |
| `DATABASE_URL` | Required | PostgreSQL URL with explicit host and database |
| `WEB_DIR` | Unset, API only | Directory with the built web client, such as `web/dist` |
| `PUBLIC_URL` | `http://127.0.0.1:8080` | HTTP(S) origin for links printed by `admin meeting open` |
| `APP_PORT` | `8080` | Loopback port of the packaged application |
| `POSTGRES_DB` | `video` | Compose initialization database |
| `POSTGRES_USER` | `video` | Compose initialization user; local superuser for development |
| `POSTGRES_PASSWORD` | Required | Compose initialization password; never committed |
| `POSTGRES_PORT` | `15432` | Published loopback port |
| `LIVEKIT_URL` | Unset, disabled | HTTP(S) origin without credentials, path, query or fragment |
| `LIVEKIT_PUBLIC_URL` | `LIVEKIT_URL` with `ws`/`wss` | WS(S) origin returned to browsers |
| `LIVEKIT_API_KEY` | Unset | Independent LiveKit key, 1–128 letters/digits/underscore/hyphen |
| `LIVEKIT_API_SECRET` | Unset | Independent LiveKit secret, 32–256 letters/digits/underscore/hyphen |

Invalid configuration and startup failures exit 1. Logs are JSON on stderr;
no request headers, bodies, passwords, or connection URLs are logged. There is no
HTTP access log yet. HTTP request-header/read/write/idle timeouts are 5s/10s/15s/60s;
headers are limited to 1 MiB. Shutdown waits up to `HTTP_SHUTDOWN_TIMEOUT`, then
closes unfinished HTTP connections and reports a timeout. Long-lived streaming
will require revisiting these limits in its own task.

## Verify

Web client, from `web/`:

```powershell
npm run typecheck
npm run lint
npm test -- --run
npm run build
```

Backend, from the repository root:

```powershell
gofmt -l ./cmd ./internal
go test ./...
go vet ./...
go build ./...
docker compose config --quiet
```

For database integration tests, start PostgreSQL, install pinned Goose, and set
the URL as above. This must point to a dedicated local development instance with
rights to create test databases:

```powershell
$env:TEST_DATABASE_URL = $env:DATABASE_URL
$env:TEST_LIVEKIT_URL = $env:LIVEKIT_URL
$env:TEST_LIVEKIT_API_KEY = $env:LIVEKIT_API_KEY
$env:TEST_LIVEKIT_API_SECRET = $env:LIVEKIT_API_SECRET
$env:GOOSE_BIN = (Resolve-Path .tools/bin/goose.exe).Path
go build -o .tools/admin-v04.exe ./cmd/admin
$env:ADMIN_BIN = (Resolve-Path .tools/admin-v04.exe).Path
# Requires both PostgreSQL and the running media profile:
go test -race -tags=integration -count=1 -timeout=120s ./...
```

Tests create uniquely named `video_v03_test_*` databases, apply/rollback/reapply
migrations there, simulate unavailable connections, verify readiness recovery and
pool cleanup, and exercise the actual admin executable and protected key storage.
HTTP authentication checks cover project isolation, revocation and recovery after
a database outage, including safe responses and credential-free application logs.
Meeting checks exercise actual creation/retrieval, project isolation, validation,
initial metadata, SQL constraints and migration 3 rollback/reapplication.
Access checks cover real ticket/session exchange, cross-project and role boundaries,
last-ticket replacement, expiry/revocation, concurrent issuance/consumption,
transaction rollback on failed persistence and migration 4 down/up.
Media access checks use a real room: token issuance and join, a competing tab,
concurrent takeover, a revoked session and a closed meeting.
Media integration requires explicit `TEST_LIVEKIT_*` settings and exercises the
real authenticated RoomService, a random test-owned room, incorrect credentials,
an unavailable endpoint and the application's media probe. It removes only its
own `v08_test_*` room. These are API tests, not browser media/revocation tests.
They remove only their own scratch databases. They never roll back,
terminate connections to, or drop the database named in `TEST_DATABASE_URL`.
Missing integration configuration fails explicitly; tests are not silently skipped.

On Windows, race checks need a C compiler, for example MSYS2 GCC:

```powershell
$env:Path = "C:\msys64\ucrt64\bin;$env:Path"
$env:CGO_ENABLED = '1'
$env:CC = 'gcc'
go test -race ./...
go test -race -tags=integration -count=1 -timeout=120s ./internal/postgres
```

No ORM, cache, or message
broker was added.

## Project documents

- [Product scope](../PROJECT.md)
- [Architecture](architecture.md)
- [V01 decisions](decisions/0001-v01-baseline.md)
- [V03 storage decision](decisions/0002-v03-postgresql.md)
- [V03 completion report](report-v03.md)
- [V04 completion report](report-v04.md)
- [V05 completion report](report-v05.md)
- [V06 completion report](report-v06.md)
- [V07 completion report](report-v07.md)
- [V08 local media decision](decisions/0003-v08-livekit.md)
- [V08 implementation report](report-v08.md)
- [V10 media claims decision](decisions/0005-v10-media-claims.md)
- [Acceptance checklist and browser tests](acceptance.md)
- [V29 packaging decision](decisions/0008-v29-local-package.md)
- [Organizer access and browser handoff](access-v07.md)
- [Roadmap](ROADMAP.md)
- [V02 verification](verification-v02.md): historical foundation checks.
- [API contract/draft](../api/openapi.yaml): health/readiness, current-project
  authentication, meeting creation/retrieval, organizer access/session routes and
  the media probe and media access are implemented; other operations remain design drafts.

No license has been selected. The local superuser setup is for development, not
production deployment or a production security guarantee.
