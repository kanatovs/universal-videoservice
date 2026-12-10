# V05 Implementation Report

Date: 2026-12-10. Status: implemented, reviewed and verified; completion recorded in the authorized V05 commit.
Branch: `feature/meeting-access`. The preceding V04 commit, `21178c2`
(`feat(projects): add local project and API key administration`), was pushed to
`origin/feature/meeting-access`. V05 is marked complete in the roadmap for its
own explicitly authorized commit. This report describes the V05 snapshot before V06.

## Changed

Project API requests can authenticate with the API keys issued in V04. The
minimal protected endpoint, `GET /v1/project`, returns only the authenticated
project's `id`, `name` and UTC `created_at`. Client-supplied project selectors
cannot override the identity. Health and readiness probes remain public.

No dependency, database migration, configuration variable, meeting handler,
browser session, media integration or public administration API was added.

## Files

| File | Responsibility |
| --- | --- |
| `internal/project/auth.go` | Token format validation, credential lookup contract, digest comparison and revocation checks |
| `internal/postgres/projects.go` | Parameterized key lookup joined to the owning project, safe storage errors |
| `internal/httpapi/auth.go` | Bearer parsing, request ID, bounded authentication, typed project context, safe errors and current-project response |
| `internal/httpapi/handler.go` | Protected endpoint registration; public probes |
| `internal/app/app.go` | Wiring the real store and authenticator to the server |
| `internal/project/auth_test.go` | Credential validation, identity resolution and failure classification |
| `internal/httpapi/auth_test.go` | Header/error contract, context boundaries and rejected client overrides |
| `internal/httpapi/handler_test.go` | Existing probe tests adapted to the additional dependency |
| `internal/postgres/auth_integration_test.go` | Real server, PostgreSQL authentication, revocation, outage/recovery and log checks |
| `api/openapi.yaml`, README, PROJECT, roadmap, architecture | Contract, usage, actual scope and implementation state |

## Flow

```mermaid
sequenceDiagram
    participant Backend as Integrating backend
    participant HTTP as RequireProject
    participant Auth as project.Authenticator
    participant Store as postgres.ProjectStore
    participant DB as PostgreSQL
    Backend->>HTTP: GET /v1/project + Authorization: Bearer
    HTTP->>HTTP: Generate request ID; validate header
    HTTP->>Auth: Authenticate(request-derived lookup context, token)
    Auth->>Auth: Validate token format
    Auth->>Store: FindAPIKey(public key ID)
    Store->>DB: Parameterized key/project join
    DB-->>Auth: Project, digest, revocation state
    Auth->>Auth: Compare SHA-256 digests; reject revoked keys
    Auth-->>HTTP: Stored project or safe error category
    HTTP->>HTTP: Cancel lookup context; attach project to original request
    HTTP-->>Backend: Public project JSON or safe 401/503 JSON
```

Only the public key ID reaches the SQL query. The submitted full token is hashed
in memory; its digest is compared with the fixed-size stored digest using
`crypto/subtle.ConstantTimeCompare`. Unknown IDs use a dummy digest comparison
and the same rejection category. This does not make the entire database/network
authentication path constant-time.

The lookup inherits request cancellation and has a maximum two-second deadline.
The business handler receives the original request context plus public project
metadata under a private typed key; it does not inherit the canceled lookup
context. `ProjectFromContext` provides downstream access. `X-Project-ID` and
`project_id` query values cannot select a different project.

## HTTP contract

Exactly one Authorization header is accepted, with a maximum length of 128 bytes.
The bearer scheme is case-insensitive; the V04 token is case-sensitive and must
match `key_<32 lowercase hex>.<64 lowercase hex>`. URL/body credentials are not
used. The README shows capturing CLI issuance output without printing the token.
Use HTTPS outside loopback development and keep project keys on the backend.

Missing, malformed, unknown, wrong-secret and revoked keys receive the same
HTTP 401 error: `code: unauthorized`, `message: Invalid or missing API key.`.
The response has `WWW-Authenticate: Bearer realm="project-api"`. Dependency
errors, including failed or canceled lookups, receive HTTP 503:
`code: service_unavailable`, `message: Authentication temporarily unavailable.`.
Internal SQL/driver errors are not returned.

Responses use JSON, `Cache-Control: no-store`, and a server-generated
`X-Request-ID`; incoming IDs are not trusted. Error JSON contains `code`,
`message` and matching `request_id`. No API token, digest, database URL or raw
Authorization header is returned or logged by the authentication path.

## Verification

Used the verified local Go 1.27.5 toolchain with `GOTOOLCHAIN=local`, local Go
caches, and existing GCC for the race detector. Database checks used the existing
PostgreSQL service with explicit `TEST_DATABASE_URL`, `GOOSE_BIN` and `ADMIN_BIN`.
These values and generated binaries remain local and ignored.

| Command/check | Result |
| --- | --- |
| `gofmt` on changed Go files; `gofmt -l` | Passed; no unformatted files |
| `go build -o .tools/admin-v04.exe ./cmd/admin` | Passed; existing CLI integration fixture |
| `go test -race -tags=integration -count=1 -timeout=120s ./...` | Passed in all packages; real PostgreSQL/HTTP/CLI checks, no races reported |
| `go vet -tags=integration ./...` | Passed |
| `go build ./...` | Passed |
| OpenAPI JSON parsing and local reference resolution | Passed; no full OpenAPI validator is configured |
| Local Markdown links, scope/credential review, `git diff --check` | Passed |
| `git ls-remote origin refs/heads/feature/meeting-access` | Confirmed published V04 commit `21178c2` |

Tests cover malformed input before storage access, unknown/wrong/revoked keys,
operational errors, duplicate/oversized headers, safe uniform rejection, generated
request IDs and context cancellation/deadline boundaries. Real HTTP integration
checks two independent projects, forged selectors, revocation without affecting
another key, safe 503 during a scratch-database outage, subsequent recovery and
absence of fixture credentials in captured application logs.

Integration tests create and drop their own random scratch databases. The outage
test disables connections only to its scratch database. The development database,
its credentials and volume are preserved. No new development fixture key was
issued manually. No browser/load suite or additional infrastructure was needed.

The subsequent V05 review reran the full unit/integration/race suite, vet and
build successfully after strengthening the tests. Docker Desktop was initially
stopped; the existing engine and PostgreSQL service were started before running
the suite. No credentials, migrations or volumes were changed. The confirmed
review output is saved locally in ignored `.tools/v05-review-checks.log`.

## Review findings and corrections

No blocking correctness, security, SQL, concurrency or resource-cleanup issue
was found in the implemented V05 path. The review checked the current uncommitted
diff, including project scoping, safe error handling, request cancellation,
pool/server ownership, credential exposure, dependency boundaries and contract
consistency. Production code did not require a change during this review.

The original header-error tests used an authenticator that always rejected its
input, so they could miss accidental calls to authentication for malformed or
duplicate headers. The oversized case also lacked a bearer scheme, meaning it
could pass without testing the length limit. Corrected `auth_test.go` to:

- Assert authentication call counts for each named header case.
- Use an otherwise parseable oversized bearer header and cover combined headers.
- Verify that URL/body credentials cannot authenticate or appear in responses.
- Assert that successful parsing forwards the exact opaque bearer token.

The HTTP input boundary rejects these invalid headers before calling domain
authentication; valid syntax reaches authentication, which validates the token
and loads its project. The corrected tests now distinguish these two behaviors.
The README's integration-test description also includes the implemented HTTP
authentication scenarios. All review corrections are included in the authorized V05 commit.

## Important concepts

- Authentication resolves the calling project; future meeting authorization must
  still scope every resource operation to that authenticated project.
- SHA-256 is appropriate here for cryptographically random, high-entropy tokens;
  it is not a password-storage scheme.
- Middleware controls the HTTP boundary; domain authentication and SQL storage
  remain separately testable.
- Derived context deadlines bound a dependency call without shortening unrelated
  downstream work.

## Risks and limitations

- Every authentication queries PostgreSQL; a storage outage fails closed with 503.
- No cache is used. Revocation affects lookups after commit, but does not cancel
  work that already authenticated successfully.
- Automatic key expiry/rotation and rate limiting are not implemented in V05.
- Request IDs are returned for correlation; this task adds no access-log or
  authentication metrics pipeline.
- Unknown routes and unsupported methods retain the existing Go ServeMux
  behavior; the JSON error contract applies to this implemented protected route.
- Other product routes in OpenAPI remain design drafts. No production deployment
  or broad constant-time authentication guarantee is claimed.

## Interview preparation

1. **How is project impersonation prevented?** The project is loaded through the
   verified key's database relationship, never chosen from client selectors.
2. **Why distinguish 401 from 503?** Invalid credentials are an authentication
   failure; unavailable storage prevents verification and must fail closed
   without falsely declaring the credential invalid.
3. **How does revocation take effect?** Every authentication reads current stored
   revocation state. Subsequent lookups reject the key after commit; requests
   already authenticated retain their identity for that request.

## Next step

The next authorized implementation task is V06: project-scoped meeting creation
and retrieval. It is not part of the V05 commit.
See the [roadmap](ROADMAP.md), [architecture](architecture.md), and
[usage instructions](../README.md).
