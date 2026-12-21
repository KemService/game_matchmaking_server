# Runs the Phase 1 end-to-end acceptance tests (E2E-01 .. E2E-39) with Docker Compose on Windows.
# The stack runs under a separate Compose project with generated credentials,
# so the local .env file and its volumes are left untouched.
$ErrorActionPreference = "Stop"

$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

$project = if ($env:E2E_COMPOSE_PROJECT) { $env:E2E_COMPOSE_PROJECT } else { "game_matchmaking_server_e2e" }
$envFile = Join-Path ([System.IO.Path]::GetTempPath()) ("mm-e2e-" + [guid]::NewGuid().ToString("N") + ".env")
$logFile = if ($env:E2E_LOG_FILE) { $env:E2E_LOG_FILE } else { Join-Path $root "e2e-results.log" }

function New-Secret {
    $bytes = New-Object byte[] 18
    [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
    return (($bytes | ForEach-Object { $_.ToString("x2") }) -join "")
}

function Invoke-Compose {
    param([Parameter(ValueFromRemainingArguments = $true)][string[]]$ComposeArgs)
    & docker compose --env-file $envFile -p $project @ComposeArgs
}

$exitCode = 1
try {
    $values = @{
        "POSTGRES_PASSWORD"   = New-Secret
        "REDIS_PASSWORD"      = New-Secret
        "ADMIN_INIT_PASSWORD" = New-Secret
        "GAME_SERVER_SECRET"  = New-Secret
        "AUTH_MODE"           = "mock"
    }
    $lines = Get-Content (Join-Path $root ".env.example") | ForEach-Object {
        $line = $_
        foreach ($key in $values.Keys) {
            if ($line -match "^$key=") {
                $line = "$key=$($values[$key])"
            }
        }
        $line
    }
    [System.IO.File]::WriteAllLines($envFile, $lines, (New-Object System.Text.UTF8Encoding $false))

    $env:E2E_COMPOSE_PROJECT = $project
    $env:E2E_COMPOSE_ENV_FILE = $envFile
    $env:ADMIN_INIT_PASSWORD = $values["ADMIN_INIT_PASSWORD"]
    $adminUser = ($lines | Where-Object { $_ -match "^ADMIN_INIT_USER=" } | Select-Object -First 1)
    if ($adminUser) {
        $env:ADMIN_INIT_USER = (($adminUser -replace "^ADMIN_INIT_USER=", "") -split "\s+")[0]
    }

    Write-Host "==> Removing leftovers from a previous E2E run"
    $ErrorActionPreference = "Continue"
    Invoke-Compose --profile dev down -v --remove-orphans *> $null

    Write-Host "==> Starting the stack with profile dev"
    Invoke-Compose --profile dev up -d --build --wait --wait-timeout 240
    if ($LASTEXITCODE -ne 0) {
        Invoke-Compose --profile dev ps -a
        Invoke-Compose --profile dev logs --no-color --tail 40
        throw "docker compose up failed"
    }

    Write-Host "==> Waiting for services to become healthy"
    $deadline = (Get-Date).AddSeconds(240)
    while ($true) {
        $ready = $true
        foreach ($svc in @("postgres", "redis", "admin-api")) {
            $cid = (Invoke-Compose ps -q $svc | Out-String).Trim()
            if (-not $cid) { $ready = $false; continue }
            $health = (& docker inspect --format "{{.State.Health.Status}}" $cid | Out-String).Trim()
            if ($health -ne "healthy") { $ready = $false }
        }
        foreach ($url in @("http://127.0.0.1:8080/healthz", "http://127.0.0.1:8081/healthz")) {
            try {
                $resp = Invoke-WebRequest -Uri $url -UseBasicParsing -TimeoutSec 3
                if ($resp.StatusCode -ne 200) { $ready = $false }
            } catch {
                $ready = $false
            }
        }
        if ($ready) { break }
        if ((Get-Date) -ge $deadline) {
            Invoke-Compose --profile dev ps
            throw "services did not become healthy in time"
        }
        Start-Sleep -Seconds 3
    }

    Write-Host "==> Running E2E tests"
    & go test -tags=e2e -count=1 -timeout 40m -v ./test/e2e/... 2>&1 | Tee-Object -FilePath $logFile | Out-Host
    $exitCode = $LASTEXITCODE

    Write-Host "==> Results"
    Select-String -Path $logFile -Pattern "RESULT E2E-|--- (PASS|FAIL)|^(ok|FAIL|PASS)" | ForEach-Object { $_.Line }
}
finally {
    Write-Host "==> Stopping the stack and removing its volumes"
    $ErrorActionPreference = "Continue"
    Invoke-Compose --profile dev down -v --remove-orphans *> $null
    # Remove volumes of the E2E project that Compose did not remove.
    $leftover = & docker volume ls -q --filter "label=com.docker.compose.project=$project"
    foreach ($volume in $leftover) {
        if ($volume) { & docker volume rm -f $volume *> $null }
    }
    & docker rm -f e2e-pending-gs *> $null
    Remove-Item -Force -ErrorAction SilentlyContinue $envFile
}

exit $exitCode
