package web

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf16"
)

type uninstallStep struct {
	label string
	run   func() error
}

// Complete independent cleanup steps and preserve all surfaced failures.
// Cancellation prevents starting further steps.
func runUninstallSteps(ctx context.Context, say func(string, ...any), steps []uninstallStep) error {
	var failures []error
	for _, step := range steps {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failures, err)...)
		}
		say("==> %s", step.label)
		if err := step.run(); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", step.label, err))
			say("!! %s: %v", step.label, err)
		}
	}
	return errors.Join(append(failures, ctx.Err())...)
}

type uninstallJobState struct {
	exists, running, failed, ended bool
}

// No action until the job record reports a terminal successful result.
// Recheck after the grace period: a retry or failed job must not arm a worker.
func armDeferredUninstall(ctx context.Context, state func() uninstallJobState, poll, grace time.Duration, arm func() error) error {
	wait := func(d time.Duration) error {
		timer := time.NewTimer(d)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return ctx.Err()
		}
	}
	for ctx.Err() == nil {
		s := state()
		if !s.exists || s.failed {
			return fmt.Errorf("успешное завершение задачи не подтверждено")
		}
		if !s.running {
			if !s.ended {
				return fmt.Errorf("задача не имеет подтверждённого времени завершения")
			}
			if err := wait(grace); err != nil {
				return err
			}
			s = state()
			if !s.exists || s.running || s.failed || !s.ended {
				return fmt.Errorf("результат задачи изменился; удаление отменено")
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			return arm()
		}
		if err := wait(poll); err != nil {
			return err
		}
	}
	return ctx.Err()
}

const uninstallFirewallScript = `$ErrorActionPreference='Stop'; Get-NetFirewallRule | Where-Object { $_.DisplayName -like 'ZM *' } | Remove-NetFirewallRule -ErrorAction Stop; if(@(Get-NetFirewallRule | Where-Object { $_.DisplayName -like 'ZM *' }).Count -ne 0){ throw 'Manager firewall rules remain' }`

// WinDivert is a kernel driver, not an ordinary Win32 service. Query its
// exact two known service names and check the stop request and final state.
const uninstallDriverScript = `$ErrorActionPreference='Stop'
foreach($name in @('WinDivert','WinDivert14')){
  $query="Name='$name'"
  $driver=Get-CimInstance -ClassName Win32_SystemDriver -Filter $query
  if(!$driver -or $driver.State -eq 'Stopped'){ continue }
  if($driver.State -ne 'Stop Pending'){
    & sc.exe stop $name
    if($LASTEXITCODE -ne 0){ throw "Driver stop request failed: $name ($LASTEXITCODE)" }
  }
  $deadline=[DateTime]::UtcNow.AddSeconds(15)
  do {
    $driver=Get-CimInstance -ClassName Win32_SystemDriver -Filter $query
    if(!$driver -or $driver.State -eq 'Stopped'){ break }
    Start-Sleep -Milliseconds 250
  } while([DateTime]::UtcNow -lt $deadline)
  if($driver -and $driver.State -ne 'Stopped'){ throw "Driver did not stop: $name" }
}
`

// Only services corresponding to this manager's local tunnel configs are
// selected; include stopped registrations as well as running ones.
const uninstallTunnelServicesScript = `$ErrorActionPreference='Stop'; Get-Service | Where-Object { $_.Name -like 'AmneziaWGTunnel$*' } | ForEach-Object { $_.Name }`

func registeredUninstallTunnels(owned []string, output string) []string {
	var names []string
	for _, name := range owned {
		for _, line := range strings.Split(output, "\n") {
			if strings.EqualFold(strings.TrimSpace(line), "AmneziaWGTunnel$"+name) {
				names = append(names, name)
				break
			}
		}
	}
	return names
}

const uninstallShortcutsScript = `$ErrorActionPreference='Stop'; foreach($d in @([Environment]::GetFolderPath('CommonDesktopDirectory'),(Join-Path $env:ProgramData 'Microsoft\Windows\Start Menu\Programs'))){ if(!$d){ throw 'Shortcut directory unavailable' }; $p=Join-Path $d 'Zapret Manager.lnk'; if(Test-Path -LiteralPath $p){ Remove-Item -LiteralPath $p -Force -ErrorAction Stop } }`

func uninstallPSLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func encodeUninstallScript(s string) string {
	units := utf16.Encode([]rune(s))
	b := make([]byte, len(units)*2)
	for i, unit := range units {
		binary.LittleEndian.PutUint16(b[i*2:], unit)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// The worker is not an authoritative uninstall result until it has actually
// run. Its log lives outside the deleted tree. It only deletes after the
// exact host process has exited and SCM reports the service stopped.
func deferredUninstallScript(base, service string, pid int, serviceMode bool) string {
	stopService := "$false"
	if serviceMode {
		stopService = "$true"
	}
	return fmt.Sprintf(`$ErrorActionPreference='Stop'
try {
  $base=%s
  $service=%s
  $stopHostService=%s
  $hostProcess=Get-Process -Id %d -ErrorAction Stop
  $null=$hostProcess.Handle
  if([Console]::ReadLine() -cne 'uninstall-confirmed'){ throw 'Uninstall not authorized by completed job' }
  if($stopHostService){
    $svc=@(Get-Service -ErrorAction Stop | Where-Object { $_.Name -eq $service })
    if($svc.Count -ne 1){ throw 'Host service not found; files preserved' }
    if($svc[0].Status -ne 'Stopped' -and $svc[0].Status -ne 'StopPending'){
      & sc.exe stop $service
      if($LASTEXITCODE -ne 0){ throw "Service stop request failed: $LASTEXITCODE" }
    }
  }
  if(!$hostProcess.WaitForExit(60000)){ throw 'Host did not exit; files preserved' }
  if(Test-Path -LiteralPath (Join-Path $base 'state\running.lock')){ throw 'Clean host exit not confirmed; files preserved' }
  $item=Get-Item -LiteralPath $base -Force -ErrorAction Stop
  if(!$item.PSIsContainer -or ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) -or $item.FullName -eq [IO.Path]::GetPathRoot($item.FullName)){ throw 'Unsafe installation directory; files preserved' }
  if(!(Test-Path -LiteralPath (Join-Path $base 'ZapretManager.exe') -PathType Leaf)){ throw 'Installed executable not found; files preserved' }
  $svc=@(Get-Service -ErrorAction Stop | Where-Object { $_.Name -eq $service })
  if($svc.Count -ne 0){
    $svc[0].WaitForStatus([System.ServiceProcess.ServiceControllerStatus]::Stopped,[TimeSpan]::FromSeconds(60))
    $svc[0].Refresh()
    if($svc[0].Status -ne 'Stopped'){ throw 'Service not stopped; files preserved' }
    & sc.exe delete $service
    if($LASTEXITCODE -ne 0){ throw "Service deletion request failed: $LASTEXITCODE" }
    Write-Output 'Service deletion request accepted (SCM may defer final removal).'
  }
  if(Test-Path -LiteralPath (Join-Path $base 'state\running.lock')){ throw 'Another host may have started; files preserved' }
  Remove-Item -LiteralPath $base -Recurse -Force -ErrorAction Stop
  if(Test-Path -LiteralPath $base){ throw 'Installation directory still exists' }
  Write-Output 'Installation directory removed. Network restoration was not independently verified.'
  exit 0
} catch {
  Write-Output ("Deferred uninstall failed: " + $_.Exception.Message)
  exit 1
}
`, uninstallPSLiteral(base), uninstallPSLiteral(service), stopService, pid)
}

func appendUninstallLog(path string, err error) {
	f, openErr := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	if openErr == nil {
		_, _ = fmt.Fprintf(f, "\nНе удалось подтвердить передачу управления: %v\n", err)
		_ = f.Close()
	}
}
