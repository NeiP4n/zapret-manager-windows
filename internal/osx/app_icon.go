package osx

import (
	"fmt"

	"github.com/zapretmanager/zmwin/internal/app"
)

// ShortcutIconPath returns only owned, built-in asset paths. It does not write.
func ShortcutIconPath(target, id string) string {
	if app.NormalizeAppIcon(id) == app.DefaultAppIcon {
		return target
	}
	return app.P("icons", id+".ico")
}

// ShortcutIconLocation is also used by the installer/mode switch when creating
// shortcuts. Runtime changes use the same path and asset bytes.
func ShortcutIconLocation(target, id string) (string, error) {
	if !app.ValidAppIcon(id) {
		return "", fmt.Errorf("неизвестный значок приложения")
	}
	path := ShortcutIconPath(target, id)
	if id != app.DefaultAppIcon {
		if _, ok := app.AppIconBytes(id); !ok {
			return "", fmt.Errorf("файл значка недоступен")
		}
	}
	if data, ok := app.AppIconBytes(id); ok {
		if err := app.WriteAppearanceFile(path, data); err != nil {
			return "", fmt.Errorf("не удалось сохранить значок ярлыка: %w", err)
		}
	}
	return path + ",0", nil
}

// SetAppIcon serializes with settings/appearance backup restoration. No
// Windows filesystem or shell action is performed by the dev adapter.
func SetAppIcon(id string) error {
	if !app.ValidAppIcon(id) {
		return fmt.Errorf("неизвестный значок приложения")
	}
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	return applyAppIconChoice(app.NormalizeAppIcon(app.S().AppIcon), id, prepareAppShortcutIcon, updateAppShortcuts, app.SetAppIconChecked)
}

// SyncAppIconShortcuts reconciles persisted selection at host start, including
// a restart after an interrupted settings/shortcut transaction.
func SyncAppIconShortcuts() error {
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	location, err := prepareAppShortcutIcon(app.S().AppIcon)
	if err != nil {
		return err
	}
	return updateAppShortcuts(location)
}
