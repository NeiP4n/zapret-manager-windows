package web

import (
	"context"
	"fmt"
	"github.com/zapretmanager/zmwin/internal/app"
)

func registerAppearanceReset() {
	reg("ui_appearance_reset", func(_ context.Context, a Args) (any, error) {
		if len(a) != 2 || a["confirm"] != true {
			return nil, fmt.Errorf("подтвердите сброс оформления")
		}
		return resetActiveAppearance(appearanceExpected(a))
	})
}
func resetActiveAppearance(expected string) (M, error) {
	app.AppearanceMu.Lock()
	defer app.AppearanceMu.Unlock()
	if err := checkExpectedRevisionLocked(expected, true); err != nil {
		return nil, err
	}
	theme, palette := app.DefaultThemeAppearance()
	var changes []app.FileChange
	// Clear only assets that the corresponding upload APIs can write.
	// Named profiles and asset libraries intentionally remain untouched.
	for _, ext := range []string{"png", "jpg", "gif", "webp", "mp4", "webm"} {
		changes = append(changes, app.FileChange{Path: app.P("state", "appearance", "background."+ext), Remove: true})
	}
	for _, ext := range startupImageExtensions {
		changes = append(changes, app.FileChange{Path: startupImagePath(ext), Remove: true})
	}
	if err := commitAppearancePalette(changes, "", theme, &palette, nil); err != nil {
		return nil, err
	}
	snapshot, err := currentAppearanceLocked()
	if err != nil {
		return nil, err
	}
	return M{"appearance": appearanceMap(snapshot), "startup_wallpaper": ""}, nil
}
