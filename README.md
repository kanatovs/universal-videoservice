# Universal Video Conferencing Platform

An independent Go and LiveKit portfolio project. Only V02's HTTP foundation is
implemented: configuration, JSON logs, health endpoints, and graceful shutdown.
Meetings, authentication, PostgreSQL, LiveKit, and the web UI are not implemented.

## Prerequisites

- Go 1.27.5, pinned in `go.mod`. Install a supported Go release before running.
- No external services or production dependencies are needed for V02.

The development machine has a verified Go 1.27.5 installation in ignored
`.tools/go1.27.5/go`. The system Go 1.25.5 was not modified. To use the local
installation in the current PowerShell session:

```powershell
$env:Path = "$PWD\.tools\go1.27.5\go\bin;$env:Path"
$env:GOTOOLCHAIN = 'local'
go version
```

The local installation is not committed. On another machine, install Go 1.27.5
from [the official distribution](https://go.dev/dl/) and verify its checksum.
Do not use the old partial downloads in `.tools/`.

The default Go toolchain setting can download the pinned toolchain when the
installed version is older. `GOTOOLCHAIN=local` prevents automatic downloads;
use it with the required Go version already installed.

The root project passed tests, vet, build, the race detector, and real-process
checks on Go 1.27.5. Exact results are in
[V02 verification](docs/verification-v02.md).

## Run

```powershell
go run ./cmd/server
```

In another terminal:

```powershell
curl.exe -i http://127.0.0.1:8080/healthz
curl.exe -i http://127.0.0.1:8080/readyz
```

Both GET endpoints currently return HTTP 200 and `{"status":"ok"}` with
`Content-Type: application/json` and `Cache-Control: no-store`. Readiness has no
external dependencies at this stage; PostgreSQL readiness belongs to V03.
Unsupported methods return 405; unknown paths return 404. These framework errors
use the standard library's plain-text format. Versioned application error
contracts will be introduced with the application API.

Stop with Ctrl+C, or SIGTERM on supported operating systems. For direct process
signal verification, build and run the executable rather than the `go run` wrapper:

```powershell
go build -o bin/server.exe ./cmd/server
.\bin\server.exe
```

## Configuration

The server reads process environment variables. `.env.example` documents safe
values; neither `.env` nor `.env.example` is loaded automatically.

| Variable | Default | Accepted values |
| --- | --- | --- |
| `HTTP_ADDR` | `127.0.0.1:8080` | Host and numeric port 1..65535; IPv6 uses brackets |
| `HTTP_SHUTDOWN_TIMEOUT` | `10s` | Positive Go duration, such as `500ms` or `10s` |
| `LOG_LEVEL` | `INFO` | DEBUG, INFO, WARN, ERROR; case-insensitive |

Unset variables use defaults; explicitly empty variables are invalid. Invalid
configuration and startup failures exit with code 1. Logs are JSON on stderr;
configuration errors name variables without logging their raw values. There is
no HTTP access log or request-header/body logging in V02.

The default listener is loopback-only and serves plain HTTP for development.
Using `:8080` binds all available interfaces intentionally. Public HTTPS deployment
is outside this task.

HTTP timeouts are fixed initially: request headers 5s, request reading 10s,
response writing 15s, idle connections 60s. Headers are limited to 1 MiB.
On shutdown the listener closes and active requests can complete within the
configured shutdown deadline. After that deadline, active connections are closed
and the process reports an error. These limits must be revisited before long-lived
streaming endpoints are introduced.

## Verify

```powershell
gofmt -l ./cmd ./internal
go test ./...
go vet ./...
go build ./...
```

`gofmt -l` should print no paths. Tests cover configuration, endpoint contracts,
occupied-address startup failure, graceful draining, and forced connection cleanup
after a shutdown deadline. They use real loopback connections and no external
services. On this development machine, the already installed MSYS2 GCC enables
the race detector. Set these variables for the current terminal only:

```powershell
$env:Path = "C:\msys64\ucrt64\bin;$env:Path"
$env:CGO_ENABLED = '1'
$env:CC = 'gcc'
go test -race ./...
```

On other Windows machines, supply a compatible C compiler for race checks.
The application has no third-party Go dependencies.

## Project documents

- [Product scope](PROJECT.md)
- [Architecture](docs/architecture.md)
- [V01 decisions](docs/decisions/0001-v01-baseline.md)
- [Roadmap](docs/ROADMAP.md)
- [API draft](api/openapi.yaml): health endpoints only are implemented; all
  other operations remain design drafts.

No license has been selected yet. No production-readiness or media-security
guarantee is implied by this HTTP foundation.
