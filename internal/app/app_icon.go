package app

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
)

const DefaultAppIcon = "classic"

// The built-in recolors keep the original Z, transparency, and all ICO sizes.
//
//go:embed icons/blue.ico
var blueAppIcon []byte

//go:embed icons/graphite.ico
var graphiteAppIcon []byte

var customIconPattern = regexp.MustCompile("^custom-[0-9a-f]{16}$")

func ValidAppIcon(id string) bool {
	if customIconPattern.MatchString(id) {
		return true
	}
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
		if customIconPattern.MatchString(id) {
			b, err := os.ReadFile(P("icons", id+".ico"))
			return b, err == nil && len(b) > 22
		}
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
