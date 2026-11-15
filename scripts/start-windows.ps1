param([string]$RuntimeRoot = '', [switch]$SkipModels)
$ErrorActionPreference = 'Stop'
$project = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$stateDir = Join-Path $project 'data/windows'
New-Item -ItemType Directory -Force -Path $stateDir | Out-Null
$configFile = Join-Path $stateDir 'runtime.json'
if (-not $RuntimeRoot -and (Test-Path $configFile)) {
    $RuntimeRoot = (Get-Content $configFile -Raw | ConvertFrom-Json).root
}
if (-not $RuntimeRoot) { throw 'Pass -RuntimeRoot with the native dependency directory on first launch.' }
$RuntimeRoot = (Resolve-Path $RuntimeRoot).Path
$pgBin = Join-Path $RuntimeRoot 'runtime/Library/bin'
$ollama = Join-Path $pgBin 'ollama.exe'
foreach ($file in @((Join-Path $pgBin 'pg_ctl.exe'), (Join-Path $pgBin 'pdftotext.exe'), $ollama)) {
    if (-not (Test-Path $file)) { throw "Missing native dependency: $file" }
}
@{ root = $RuntimeRoot } | ConvertTo-Json | Set-Content $configFile
$env:PATH = "$pgBin;$env:PATH"

# Load the existing secrets without printing them.
$envFile = Join-Path $project '.env'
if (-not (Test-Path $envFile)) { throw 'Create .env with the secrets from .env.example first.' }
foreach ($line in Get-Content $envFile) {
    if ($line -match '^([A-Z_]+)=(.*)$') {
        [Environment]::SetEnvironmentVariable($Matches[1], $Matches[2], 'Process')
    }
}
$dbPath = Join-Path $stateDir 'postgres'
$env:PGPASSWORD = $env:POSTGRES_PASSWORD
if (-not (Test-Path (Join-Path $dbPath 'PG_VERSION'))) {
    $passwordFile = Join-Path $stateDir 'init-password.tmp'
    try {
        [IO.File]::WriteAllText($passwordFile, $env:POSTGRES_PASSWORD)
        & (Join-Path $pgBin 'initdb.exe') -D $dbPath -U manualmate --encoding=UTF8 --locale=C --auth=scram-sha-256 "--pwfile=$passwordFile"
        if ($LASTEXITCODE -ne 0) { throw 'PostgreSQL initialization failed.' }
    } finally {
        Remove-Item -LiteralPath $passwordFile -ErrorAction SilentlyContinue
    }
}
& (Join-Path $pgBin 'pg_ctl.exe') -D $dbPath status *> $null
if ($LASTEXITCODE -ne 0) {
    $pgArgs = @('-D', "`"$dbPath`"", '-l', "`"$(Join-Path $stateDir 'postgres.log')`"", '-o', '"-h 127.0.0.1 -p 54329 -c shared_buffers=32MB -c max_connections=20"', '-w', 'start')
    $process = Start-Process (Join-Path $pgBin 'pg_ctl.exe') -ArgumentList $pgArgs -WindowStyle Hidden -PassThru
    if (-not $process.WaitForExit(60000)) { throw 'PostgreSQL startup timed out.' }
    if ($process.ExitCode -ne 0) { throw 'PostgreSQL did not start. Check data/windows/postgres.log.' }
}
$exists = & (Join-Path $pgBin 'psql.exe') -h 127.0.0.1 -p 54329 -U manualmate -d postgres -tAc "SELECT 1 FROM pg_database WHERE datname='manualmate'"
if ($LASTEXITCODE -ne 0) { throw 'Could not connect to the local database.' }
if ($exists -ne '1') {
    & (Join-Path $pgBin 'createdb.exe') -h 127.0.0.1 -p 54329 -U manualmate manualmate
    if ($LASTEXITCODE -ne 0) { throw 'Could not create the database.' }
}

$env:OLLAMA_HOST = '127.0.0.1:11434'
$env:OLLAMA_MODELS = Join-Path $stateDir 'models'
$env:OLLAMA_NUM_PARALLEL = '1'
$env:OLLAMA_MAX_LOADED_MODELS = '1'
$env:OLLAMA_KEEP_ALIVE = '30s'
$env:OLLAMA_CONTEXT_LENGTH = '2048'
$ollamaReady = $false
try { $null = Invoke-RestMethod 'http://127.0.0.1:11434/api/tags' -TimeoutSec 2; $ollamaReady = $true } catch {}
if (-not $ollamaReady) {
    $process = Start-Process $ollama -ArgumentList 'serve' -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $stateDir 'ollama.log') -RedirectStandardError (Join-Path $stateDir 'ollama-error.log')
    $process.Id | Set-Content (Join-Path $stateDir 'ollama.pid')
    for ($attempt = 0; $attempt -lt 40; $attempt++) {
        try { $null = Invoke-RestMethod 'http://127.0.0.1:11434/api/tags' -TimeoutSec 2; $ollamaReady = $true; break } catch { Start-Sleep -Milliseconds 500 }
    }
}
if (-not $ollamaReady) { throw 'Ollama did not start. Check data/windows/ollama-error.log.' }
if (-not $SkipModels) {
    & $ollama pull $env:EMBED_MODEL
    if ($LASTEXITCODE -ne 0) { throw 'Embedding model download failed.' }
    if ($env:LLM_PROVIDER -eq 'ollama') {
        & $ollama pull $env:CHAT_MODEL
        if ($LASTEXITCODE -ne 0) { throw 'Chat model download failed.' }
    }
}

$env:DATABASE_URL = "postgres://manualmate:$($env:POSTGRES_PASSWORD)@127.0.0.1:54329/manualmate?sslmode=disable"
$env:UPLOAD_DIR = Join-Path $project 'data/uploads'
$env:OLLAMA_URL = 'http://127.0.0.1:11434'
$env:ADDR = '127.0.0.1:8080'
$env:APP_ORIGIN = 'http://localhost:8080'
$env:COOKIE_SECURE = 'false'
$env:GOMEMLIMIT = '128MiB'
$env:GOMAXPROCS = '1'
$appExe = Join-Path $project 'bin/manualmate.exe'
if (Test-Path (Join-Path $stateDir 'app.pid')) {
    $appProcess = Get-Process -Id ([int](Get-Content (Join-Path $stateDir 'app.pid'))) -ErrorAction SilentlyContinue
    if ($appProcess -and $appProcess.Path -eq $appExe) {
        Write-Output 'ManualMate is already running at http://localhost:8080'
        exit 0
    }
}
Push-Location $project
try {
    New-Item -ItemType Directory -Force -Path 'bin' | Out-Null
    go build -trimpath -o $appExe ./cmd/manualmate
    if ($LASTEXITCODE -ne 0) { throw 'Go build failed.' }
} finally { Pop-Location }
$process = Start-Process $appExe -WorkingDirectory $project -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $stateDir 'app.log') -RedirectStandardError (Join-Path $stateDir 'app-error.log')
$process.Id | Set-Content (Join-Path $stateDir 'app.pid')
for ($attempt = 0; $attempt -lt 40; $attempt++) {
    try {
        $null = Invoke-RestMethod 'http://127.0.0.1:8080/healthz' -TimeoutSec 2
        Write-Output 'ManualMate is running at http://localhost:8080'
        Write-Output 'Sign in using APP_PASSWORD from .env.'
        exit 0
    } catch { Start-Sleep -Milliseconds 500 }
}
throw 'ManualMate did not become healthy. Check data/windows/app-error.log.'
