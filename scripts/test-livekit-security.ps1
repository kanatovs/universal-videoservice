param(
    [ValidateRange(1, 2)]
    [int]$Repeat = 2,
    [string]$TestPattern = '^TestLiveKitSecurity$'
)

$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location $repoRoot
$savedEnvironment = @{}
$environmentNames = @('GOOS', 'GOARCH', 'CGO_ENABLED', 'GOTOOLCHAIN', 'GOCACHE', 'GOMODCACHE',
    'TEST_LIVEKIT_URL', 'TEST_LIVEKIT_REVOCATION_URL', 'TEST_LIVEKIT_API_KEY', 'TEST_LIVEKIT_API_SECRET')
foreach ($name in $environmentNames) {
    $savedEnvironment[$name] = [Environment]::GetEnvironmentVariable($name, 'Process')
}
$composeFiles = @('-f', 'compose.yaml', '-f', 'compose.v09.yaml', '--profile', 'v09')
$services = @('livekit-v09-baseline', 'livekit-v09-revocation')
$started = $false
try {
    $localSettings = @{}
    foreach ($line in Get-Content -LiteralPath '.env') {
        if ($line -match '^(LIVEKIT_API_KEY|LIVEKIT_API_SECRET)=(.*)$') {
            $localSettings[$Matches[1]] = $Matches[2]
        }
    }
    if (-not $localSettings['LIVEKIT_API_KEY'] -or -not $localSettings['LIVEKIT_API_SECRET']) {
        throw 'Set independent LIVEKIT_API_KEY and LIVEKIT_API_SECRET in ignored .env first.'
    }
    $env:TEST_LIVEKIT_API_KEY = $localSettings['LIVEKIT_API_KEY']
    $env:TEST_LIVEKIT_API_SECRET = $localSettings['LIVEKIT_API_SECRET']
    $env:TEST_LIVEKIT_URL = 'http://livekit-v09-baseline:7900'
    $env:TEST_LIVEKIT_REVOCATION_URL = 'http://livekit-v09-revocation:7890'
    $env:GOOS = 'linux'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    $env:GOTOOLCHAIN = 'local'
    $env:GOCACHE = Join-Path $repoRoot '.tools/gocache'
    $env:GOMODCACHE = Join-Path $repoRoot '.tools/gomodcache'
    $goCommand = Join-Path $repoRoot '.tools/go1.27.5/go/bin/go.exe'
    if (-not (Test-Path -LiteralPath $goCommand)) {
        $goCommand = (Get-Command go -ErrorAction Stop).Source
    }
    $binaryPath = Join-Path $repoRoot '.tools/v09-livekit.test'
    & $goCommand test -c '-tags=livekit_security' "-o=$binaryPath" ./internal/media/livekit
    if ($LASTEXITCODE -ne 0) { throw 'V09 test compilation failed.' }
    & docker compose @composeFiles config --quiet
    if ($LASTEXITCODE -ne 0) { throw 'V09 Compose validation failed.' }
    $started = $true
    & docker compose @composeFiles up -d --wait --force-recreate @services
    if ($LASTEXITCODE -ne 0) { throw 'V09 test servers did not become healthy.' }
    # Use the same pinned image as the servers, with our static Go binary as
    # entrypoint. Both ICE peers have routable addresses on the Docker network.
    # Pass credential variable names, never their values in CLI arguments.
    & docker run --rm --name universal-v09-tests --network universal-videoservice_default `
        --mount "type=bind,source=$binaryPath,target=/v09.test,readonly" --entrypoint /v09.test `
        -e TEST_LIVEKIT_URL -e TEST_LIVEKIT_REVOCATION_URL -e TEST_LIVEKIT_API_KEY -e TEST_LIVEKIT_API_SECRET `
        livekit/livekit-server:v1.14.0@sha256:b0d5e14b41154c43a4b0128f58f82be2aa2ed1eaddbc4bb9aec2913b4fc23df2 `
        "-test.run=$TestPattern" "-test.count=$Repeat" '-test.v' '-test.timeout=240s' '-test.failfast'
    if ($LASTEXITCODE -ne 0) { throw 'V09 LiveKit security experiments failed.' }
}
finally {
    if ($started) {
        & docker compose @composeFiles rm --stop --force @services
        if ($LASTEXITCODE -ne 0) { Write-Warning 'Could not remove the isolated V09 services.' }
    }
    foreach ($name in $environmentNames) {
        [Environment]::SetEnvironmentVariable($name, $savedEnvironment[$name], 'Process')
    }
    Pop-Location
}
