$env:PYTHONUTF8 = "1"
$env:PYTHONIOENCODING = "utf-8"
$conn = Get-NetTCPConnection -LocalPort 6276 -State Listen -ErrorAction SilentlyContinue
if ($conn) {
    $conn | Select-Object -ExpandProperty OwningProcess -Unique | ForEach-Object { Stop-Process -Id $_ -Force -ErrorAction SilentlyContinue; Write-Host "killed $_" }
}
Start-Sleep -Seconds 2
Start-Process -FilePath C:/Users/Isako/.local/bin/mcpm.exe -ArgumentList "profile run --http --host 100.110.55.38 --port 6276 zapret" -WindowStyle Hidden -RedirectStandardOutput $env:TEMP/mcpm-zapret-out.log -RedirectStandardError $env:TEMP/mcpm-zapret-err.log
Write-Host "STARTED"
