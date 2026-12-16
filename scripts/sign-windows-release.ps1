<#
.SYNOPSIS
Signs a release copy using a publisher's Windows code-signing certificate.
.DESCRIPTION
Requires Microsoft SignTool and a certificate with an accessible private key.
The source executable is left unchanged. No private keys are exported.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Executable,
    [Parameter(Mandatory)][string]$OutputDirectory,
    [Parameter(Mandatory)][string]$Thumbprint,
    [Parameter(Mandatory)][string]$TimestampUrl,
    [string]$SignTool,
    [switch]$MachineStore
)

$ErrorActionPreference = 'Stop'
$thumb = $Thumbprint -replace '\s', ''
if ($thumb -notmatch '^[0-9a-fA-F]{40}$') { throw 'Укажите отпечаток сертификата из 40 шестнадцатеричных символов.' }
$uri = $null
if (-not [Uri]::TryCreate($TimestampUrl, [UriKind]::Absolute, [ref]$uri) -or $uri.Scheme -notin @('http','https')) {
    throw 'Укажите URL сервера меток времени RFC 3161.'
}
$source = (Resolve-Path -LiteralPath $Executable).ProviderPath
if ([IO.Path]::GetExtension($source) -ne '.exe') { throw 'Ожидается файл EXE.' }
$store = if ($MachineStore) { 'Cert:\LocalMachine\My' } else { 'Cert:\CurrentUser\My' }
$cert = Get-Item -LiteralPath "$store\$thumb"
if (-not $cert.HasPrivateKey -or $cert.NotAfter -le (Get-Date)) { throw 'Сертификат просрочен или недоступен закрытый ключ.' }
if (-not $SignTool) {
    $command = Get-Command signtool.exe -ErrorAction SilentlyContinue
    if (-not $command) { throw 'Установите Windows SDK SignTool или передайте -SignTool с полным путём.' }
    $SignTool = $command.Source
}
$SignTool = (Resolve-Path -LiteralPath $SignTool).ProviderPath
New-Item -ItemType Directory -Force -Path $OutputDirectory | Out-Null
$outDir = (Resolve-Path -LiteralPath $OutputDirectory).ProviderPath
$name = [IO.Path]::GetFileName($source)
$destination = Join-Path $outDir $name
$manifest = Join-Path $outDir ($name + '.sha256')
if ((Test-Path -LiteralPath $destination) -or (Test-Path -LiteralPath $manifest)) {
    throw 'Выходной файл или контрольная сумма уже существуют. Выберите другую папку.'
}
$stage = Join-Path $outDir ('.sign-' + [Guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $stage | Out-Null
$copy = Join-Path $stage $name
$sum = Join-Path $stage ($name + '.sha256')
try {
    Copy-Item -LiteralPath $source -Destination $copy
    $signArgs = @('sign','/sha1',$thumb,'/s','My','/fd','SHA256','/tr',$TimestampUrl,'/td','SHA256')
    if ($MachineStore) { $signArgs += '/sm' }
    & $SignTool @signArgs $copy
    if ($LASTEXITCODE -ne 0) { throw 'SignTool не смог подписать файл или получить метку времени.' }
    & $SignTool verify /pa /v $copy
    if ($LASTEXITCODE -ne 0) { throw 'Проверка подписи SignTool завершилась ошибкой.' }
    $signature = Get-AuthenticodeSignature -LiteralPath $copy
    if ($signature.Status -ne 'Valid' -or -not $signature.TimeStamperCertificate) {
        throw 'Подпись или метка времени не прошла проверку.'
    }
    $hash = (Get-FileHash -LiteralPath $copy -Algorithm SHA256).Hash.ToLowerInvariant()
    [IO.File]::WriteAllText($sum, "$hash  $name`n", [Text.Encoding]::ASCII)
    Move-Item -LiteralPath $copy -Destination $destination
    Move-Item -LiteralPath $sum -Destination $manifest
    Write-Output "Подписанный файл: $destination"
    Write-Output "SHA-256: $hash"
} finally {
    foreach ($file in @($copy,$sum)) {
        if (Test-Path -LiteralPath $file) { Remove-Item -LiteralPath $file }
    }
    if (Test-Path -LiteralPath $stage) { [IO.Directory]::Delete($stage, $false) }
}
