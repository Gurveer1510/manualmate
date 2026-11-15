$ErrorActionPreference = 'Stop'
$project = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$stateDir = Join-Path $project 'data/windows'
$config = Get-Content (Join-Path $stateDir 'runtime.json') -Raw | ConvertFrom-Json
$paths = @{
    app = Join-Path $project 'bin/manualmate.exe'
    ollama = Join-Path $config.root 'runtime/Library/bin/ollama.exe'
}
foreach ($service in @('app', 'ollama')) {
    $pidFile = Join-Path $stateDir "$service.pid"
    if (Test-Path $pidFile) {
        $process = Get-Process -Id ([int](Get-Content $pidFile)) -ErrorAction SilentlyContinue
        # A reused PID must never stop an unrelated program.
        if ($process -and $process.Path -eq $paths[$service]) { Stop-Process -Id $process.Id }
        Remove-Item -LiteralPath $pidFile
    }
}
$pgBin = Join-Path $config.root 'runtime/Library/bin'
$env:PATH = "$pgBin;$env:PATH"
& (Join-Path $pgBin 'pg_ctl.exe') -D (Join-Path $stateDir 'postgres') -m fast -w stop
Write-Output 'ManualMate stopped. Saved manuals and chats were kept.'
