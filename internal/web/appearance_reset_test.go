package web

import (
	"context"
	"encoding/base64"
	"errors"
	"github.com/zapretmanager/zmwin/internal/app"
	"reflect"
	"testing"
)

func resetFixtureAssets(t *testing.T) {
	t.Helper()
	img := "data:image/png;base64," + base64.StdEncoding.EncodeToString(fixtureArt(t, ".png", 9))
	if err := setAppearanceExpected("light", app.ThemePalette{Background: "#123456", Font: "serif", SidebarPosition: "right", BlockLayout: "stretch", Glass: true, PanelTransparency: 42}, ""); err != nil {
		t.Fatal(err)
	}
	if err := setAppearanceMediaExpected(img, ""); err != nil {
		t.Fatal(err)
	}
	if err := setStartupImage(img, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := saveStylePreset("Keep me"); err != nil {
		t.Fatal(err)
	}
}
func TestAppearanceResetRoundTripAndScope(t *testing.T) {
	appearanceFixture(t)
	resetFixtureAssets(t)
	if _, err := app.UpdateChecked(func(s *app.Settings) { s.AppIcon = "blue"; s.UIMode = "simple"; s.DirectAll = true; s.Port = 20042 }); err != nil {
		t.Fatal(err)
	}
	before := app.S()
	out, err := resetActiveAppearance(appearanceRevision())
	if err != nil {
		t.Fatal(err)
	}
	if out["startup_wallpaper"] != "" || currentStartupImageExtension() != "" || app.Exists(app.P("state", "appearance", "background.png")) {
		t.Fatal("backgrounds not cleared")
	}
	after := app.S()
	theme, palette := app.DefaultThemeAppearance()
	if after.Theme != theme || after.ThemePalette != palette {
		t.Fatalf("appearance defaults not installed: %s %+v", after.Theme, after.ThemePalette)
	}
	before.Theme = after.Theme
	before.ThemePalette = after.ThemePalette
	if !reflect.DeepEqual(before, after) {
		t.Fatal("non-appearance settings changed")
	}
	if activeStylePreset() != "" {
		t.Fatal("active profile pointer remains")
	}
	if got := listStylePresets(); len(got) != 1 || got[0].Name != "Keep me" {
		t.Fatal("saved preset was removed")
	}
}
func TestAppearanceResetRequiresConfirmationAndCurrentRevision(t *testing.T) {
	appearanceFixture(t)
	resetFixtureAssets(t)
	registerAll()
	before := fileState(t)
	h := routes["ui_appearance_reset"]
	for _, a := range []Args{{"confirm": false, "expectedRevision": appearanceRevision()}, {"confirm": true, "expectedRevision": "0"}, {"confirm": true, "expectedRevision": ""}} {
		if _, err := h(context.Background(), a); err == nil {
			t.Fatalf("unsafe reset accepted: %+v", a)
		}
	}
	assertState(t, before)
}
func TestAppearanceResetRollback(t *testing.T) {
	appearanceFixture(t)
	resetFixtureAssets(t)
	before := fileState(t)
	rev := appearanceRevision()
	appearanceSetPalette = func(string, app.ThemePalette) error { return errors.New("injected fixture settings write fail") }
	if _, err := resetActiveAppearance(rev); err == nil {
		t.Fatal("missing failure")
	}
	assertState(t, before)
	if appearanceRevision() != rev {
		t.Fatal("reset incremented revision even after rollback")
	}
}
