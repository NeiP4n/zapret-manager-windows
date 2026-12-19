# Windows contract check only. No installation, services or DNS changes.
param(
    [switch]$Race
)
$ErrorActionPreference = 'Stop'
$go = Join-Path (go env GOROOT) 'bin/go.exe'
$old = @{}
foreach ($name in 'ZM_BASE','ZM_LIVE','GOWORK','GOPROXY','GOTOOLCHAIN') {
    $old[$name] = [Environment]::GetEnvironmentVariable($name,'Process')
}
Push-Location (Split-Path -Parent $PSScriptRoot)
try {
    $env:ZM_BASE = [IO.Directory]::CreateTempSubdirectory('zm-astra-').FullName
    $env:ZM_LIVE = ''
    $env:GOWORK = 'off'
    $env:GOPROXY = 'off'
    $env:GOTOOLCHAIN = 'local'
    $options = @()
    if ($Race) {$options += '-race'}
    & $go test -mod=readonly -p 1 -count=1 @options -run '^(TestASTRA|TestConsoleReleaseTrust)' -v ./internal/astra ./internal/app ./internal/web
    if ($LASTEXITCODE -ne 0) {throw 'ASTRA local test failed'}
} finally {
    Pop-Location
    foreach ($name in $old.Keys) {[Environment]::SetEnvironmentVariable($name,$old[$name],'Process')}
}
