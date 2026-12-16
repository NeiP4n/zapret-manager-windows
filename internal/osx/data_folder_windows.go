//go:build windows

package osx

import (
	"github.com/zapretmanager/zmwin/internal/app"
	"golang.org/x/sys/windows"
)

func OpenDataFolder() error {
	if app.ServiceMode {
		return spawnInteractive(app.ExePath(), "open-data-folder")
	}
	verb, _ := windows.UTF16PtrFromString("open")
	folder, err := windows.UTF16PtrFromString(app.Base)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, folder, nil, nil, windows.SW_SHOWNORMAL)
}
