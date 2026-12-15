package osx

import (
	"fmt"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

func prepareAppShortcutIcon(id string) (string, error) {
	return ShortcutIconLocation(app.ExePath(), id)
}

// Existing common desktop / Start menu links only. The installer remains the
// owner of creating links. Do not change their target, args or other fields.
func appShortcutIconScript(target, location string) string {
	return `$ErrorActionPreference='Stop'; $w=New-Object -ComObject WScript.Shell; $changed=@(); $target=` + PSQuote(target) + `; $icon=` + PSQuote(location) + `; ` +
		`try { foreach($d in @([Environment]::GetFolderPath('CommonDesktopDirectory'),(Join-Path $env:ProgramData 'Microsoft\Windows\Start Menu\Programs'))){ ` +
		`if([string]::IsNullOrWhiteSpace($d)){continue}; $p=Join-Path $d 'Zapret Manager.lnk'; if(!(Test-Path -LiteralPath $p -PathType Leaf)){continue}; ` +
		`if((Get-Item -LiteralPath $p).Attributes -band [IO.FileAttributes]::ReparsePoint){throw 'Небезопасный путь ярлыка'}; ` +
		`$s=$w.CreateShortcut($p); if($s.TargetPath -ine $target -or $s.IconLocation -ieq $icon){continue}; ` +
		`$changed+=@(@{Path=$p;Icon=$s.IconLocation}); $s.IconLocation=$icon; $s.Save() } } catch { $cause=$_; $rollback=@(); foreach($item in $changed){try{$s=$w.CreateShortcut($item.Path); $s.IconLocation=$item.Icon; $s.Save()}catch{$rollback+=$_.ToString()}}; if($rollback.Count){throw ("Ошибка ярлыка: "+$cause+"; ошибка отката: "+($rollback -join '; '))}; throw $cause }`
}

func updateAppShortcuts(location string) error {
	out, err := PS(nil, 30*time.Second, appShortcutIconScript(app.ExePath(), location))
	if err != nil {
		return fmt.Errorf("не удалось обновить значок ярлыка: %w: %s", err, out)
	}
	return nil
}
