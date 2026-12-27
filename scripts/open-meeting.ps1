# Creates a meeting in the local demo project, opens it as the organizer and prints a guest link.
# Requires a migrated database, the Go server and the web client to be running.
param(
    [string]$Title = 'Demo meeting',
    [string]$Name = 'Organizer',
    [string]$ApiUrl = 'http://127.0.0.1:8080',
    [string]$WebUrl = 'http://127.0.0.1:5173',
    # Returns both links as an object instead of opening a browser.
    [switch]$PassThru
)

$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
# Ignored by Git. The key belongs only to the local demo project.
$keyPath = Join-Path $repoRoot '.tools/demo-api-key'

function Invoke-Admin([string[]]$Arguments) {
    $goCommand = Join-Path $repoRoot '.tools/go1.27.5/go/bin/go.exe'
    if (-not (Test-Path -LiteralPath $goCommand)) { $goCommand = 'go' }
    $savedUrl = $env:DATABASE_URL
    Push-Location $repoRoot
    try {
        if (-not $env:DATABASE_URL) {
            $line = Get-Content -LiteralPath '.env' | Where-Object { $_ -like 'DATABASE_URL=*' }
            $env:DATABASE_URL = ($line -split '=', 2)[1]
        }
        $output = & $goCommand run ./cmd/admin @Arguments
        if ($LASTEXITCODE -ne 0) { throw 'Admin command failed. Check the database and its migrations.' }
        $output | ConvertFrom-Json
    }
    finally {
        $env:DATABASE_URL = $savedUrl
        Pop-Location
    }
}

function Invoke-Api([string]$Path, [hashtable]$Body) {
    # Windows PowerShell does not send a string body as UTF-8 by default.
    $bytes = [Text.Encoding]::UTF8.GetBytes(($Body | ConvertTo-Json -Compress))
    Invoke-RestMethod -Method Post -Uri "$ApiUrl$Path" -Headers @{ Authorization = "Bearer $apiKey" } `
        -ContentType 'application/json' -Body $bytes
}

if (-not (Test-Path -LiteralPath $keyPath)) {
    $project = Invoke-Admin @('project', 'create', '--name', 'Local demo')
    $key = Invoke-Admin @('key', 'create', '--project-id', $project.id, '--name', 'open-meeting.ps1')
    New-Item -ItemType Directory -Force (Split-Path -Parent $keyPath) | Out-Null
    [IO.File]::WriteAllText($keyPath, $key.api_key)
}
$apiKey = [IO.File]::ReadAllText($keyPath)

try {
    $meeting = Invoke-Api '/v1/meetings' @{ title = $Title }
}
catch {
    if ($_.Exception.Response -and [int]$_.Exception.Response.StatusCode -eq 401) {
        throw "The saved demo key is not valid for this database. Delete $keyPath and run the script again."
    }
    throw
}
$access = Invoke-Api "/v1/meetings/$($meeting.id)/organizer-access" @{ external_subject = 'local-demo'; display_name = $Name }
$invitation = Invoke-Api "/v1/meetings/$($meeting.id)/invitations" @{}
$organizerLink = "$WebUrl/#ticket=$($access.ticket)"
$guestLink = "$WebUrl/#invitation=$($invitation.invitation_token)"
if ($PassThru) { return [pscustomobject]@{ OrganizerLink = $organizerLink; GuestLink = $guestLink } }
Start-Process $organizerLink
Write-Host "Opened '$Title'. The organizer link works once, for 60 seconds."
Write-Host 'Guest link for the next 24 hours; open it in another window:'
Write-Host $guestLink
