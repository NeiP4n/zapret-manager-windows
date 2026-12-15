package app

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

const DefaultAppIcon = "classic"

// The built-in recolors keep the original Z, transparency, and all ICO sizes.
//
//go:embed icons/blue.ico
var blueAppIcon []byte

//go:embed icons/graphite.ico
var graphiteAppIcon []byte

func ValidAppIcon(id string) bool {
	return id == DefaultAppIcon || id == "blue" || id == "graphite"
}

func NormalizeAppIcon(id string) string {
	if ValidAppIcon(id) {
		return id
	}
	return DefaultAppIcon
}

// AppIconBytes supplies the alternate art to the tray, shortcuts and web.
// Classic keeps the existing executable/tray resources and web styling.
func AppIconBytes(id string) ([]byte, bool) {
	switch id {
	case "blue":
		return blueAppIcon, true
	case "graphite":
		return graphiteAppIcon, true
	default:
		return nil, false
	}
}

// SetAppIconChecked changes only the icon field and publishes it in memory
// only after a successful anchored atomic settings write.
func SetAppIconChecked(id string) error {
	if !ValidAppIcon(id) {
		return fmt.Errorf("неизвестный значок приложения")
	}
	setMu.Lock()
	defer setMu.Unlock()
	loadLocked()
	next := *cur
	next.AppIcon = id
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicAppearanceWrite(settingsPath(), b, 0600); err != nil {
		return err
	}
	cur = &next
	return nil
}
