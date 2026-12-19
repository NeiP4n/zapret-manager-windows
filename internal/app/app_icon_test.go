package app

import (
	"bytes"
	"testing"
)

func TestAppIconPersistence(t *testing.T) {
	useUIModeTestBase(t)
	if S().AppIcon != DefaultAppIcon {
		t.Fatal("legacy default changed")
	}
	Update(func(s *Settings) { s.Theme = "light"; s.UIMode = "simple" })
	for _, id := range []string{"blue", "graphite", DefaultAppIcon} {
		if err := SetAppIconChecked(id); err != nil {
			t.Fatal(err)
		}
		ReloadSettings()
		s := S()
		if s.AppIcon != id || s.Theme != "light" || s.UIMode != "simple" {
			t.Fatalf("unexpected settings after reload: %#v", s)
		}
	}
	if err := SetAppIconChecked("../evil"); err == nil {
		t.Fatal("invalid id accepted")
	}
	if S().AppIcon != DefaultAppIcon {
		t.Fatal("invalid choice changed state")
	}
	if err := WriteText(settingsPath(), `{"app_icon":"invalid"}`); err != nil {
		t.Fatal(err)
	}
	ReloadSettings()
	if S().AppIcon != DefaultAppIcon {
		t.Fatal("invalid persisted ID did not fall back")
	}
}

func TestAppIconAssets(t *testing.T) {
	blue, bok := AppIconBytes("blue")
	gray, gok := AppIconBytes("graphite")
	if !bok || !gok || len(blue) < 6 || len(gray) < 6 || bytes.Equal(blue, gray) {
		t.Fatal("invalid variant assets")
	}
	for _, id := range []string{"classic", "../evil", ""} {
		if _, ok := AppIconBytes(id); ok {
			t.Fatalf("unexpected asset: %q", id)
		}
	}
}
