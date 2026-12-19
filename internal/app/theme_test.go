package app

import "testing"

func TestThemeSettingsDefaultAndExplicitAuto(t *testing.T) {
	// Use a private settings file, never the application's actual state.
	setMu.Lock()
	oldBase, oldCur := Base, cur
	Base, cur = t.TempDir(), nil
	setMu.Unlock()
	t.Cleanup(func() {
		setMu.Lock()
		Base, cur = oldBase, oldCur
		setMu.Unlock()
	})

	if got := S().Theme; got != "dark" {
		t.Fatalf("new settings theme = %q, want dark", got)
	}
	for _, tc := range []struct {
		json string
		want string
	}{
		{`{}`, "dark"},
		{`{"theme":""}`, "dark"},
		{`{"theme":"auto"}`, "auto"},
		{`{"theme":"light"}`, "light"},
		{`{"theme":"dark"}`, "dark"},
		{`{"theme":"ultrakill"}`, "ultrakill"},
	} {
		if err := WriteText(settingsPath(), tc.json); err != nil {
			t.Fatal(err)
		}
		ReloadSettings()
		if got := S().Theme; got != tc.want {
			t.Fatalf("settings %s: theme = %q, want %q", tc.json, got, tc.want)
		}
	}
	Update(func(s *Settings) { s.Theme = "auto" })
	ReloadSettings()
	if got := S().Theme; got != "auto" {
		t.Fatalf("explicit auto after reload = %q, want auto", got)
	}
}
