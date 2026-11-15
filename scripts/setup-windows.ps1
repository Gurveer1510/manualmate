param([string]$RuntimeRoot = '')
$ErrorActionPreference = 'Stop'
$project = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
if (-not $RuntimeRoot) { $RuntimeRoot = Join-Path $project 'data/windows-runtime' }
New-Item -ItemType Directory -Force -Path $RuntimeRoot | Out-Null
$RuntimeRoot = (Resolve-Path $RuntimeRoot).Path
$mamba = Join-Path $RuntimeRoot 'Library/bin/micromamba.exe'
if (-not (Test-Path $mamba)) {
    $archive = Join-Path $RuntimeRoot 'micromamba.tar.bz2'
    Invoke-WebRequest 'https://micro.mamba.pm/api/micromamba/win-64/latest' -OutFile $archive
    tar -xjf $archive -C $RuntimeRoot Library/bin/micromamba.exe
    if ($LASTEXITCODE -ne 0) { throw 'Could not unpack micromamba.' }
}
$env:MAMBA_ROOT_PREFIX = Join-Path $RuntimeRoot 'mamba'
& $mamba create -y -p (Join-Path $RuntimeRoot 'runtime') -c conda-forge --override-channels 'postgresql=16' pgvector poppler 'ollama=0.32.15=cpu*'
if ($LASTEXITCODE -ne 0) { throw 'Native dependency installation failed.' }

function New-HexSecret([int]$Length) {
    $bytes = New-Object byte[] $Length
    $rng = [Security.Cryptography.RandomNumberGenerator]::Create()
    try { $rng.GetBytes($bytes) } finally { $rng.Dispose() }
    return [BitConverter]::ToString($bytes).Replace('-', '').ToLowerInvariant()
}
$envFile = Join-Path $project '.env'
if (-not (Test-Path $envFile)) {
    $text = Get-Content (Join-Path $project '.env.example') -Raw
    foreach ($key in @('POSTGRES_PASSWORD', 'APP_PASSWORD', 'SESSION_SECRET')) {
        $secret = New-HexSecret 24
        $text = [regex]::Replace($text, "(?m)^$key=`r?$", "$key=$secret")
    }
    [IO.File]::WriteAllText($envFile, $text)
}
& (Join-Path $PSScriptRoot 'start-windows.ps1') -RuntimeRoot $RuntimeRoot
