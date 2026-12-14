package app

import (
	"os"
	"path/filepath"
	"testing"
)

func useUIModeTestBase(t *testing.T) string {
	t.Helper()
	oldBase := Base
	Base = t.TempDir()
	ReloadSettings()
	t.Cleanup(func() {
		Base = oldBase
		ReloadSettings()
	})
	return Base
}

func TestInitializeUIModeOnFreshBase(t *testing.T) {
	useUIModeTestBase(t)
	if err := InitializeUIMode(); err != nil {
		t.Fatal(err)
	}
	s := S()
	if s.UIMode != "" || !s.OnboardingPending {
		t.Fatalf("fresh base = mode %q, pending %v; want empty mode and pending onboarding", s.UIMode, s.OnboardingPending)
	}
	if !Exists(settingsPath()) {
		t.Fatal("fresh-install onboarding state was not persisted")
	}
}

func TestInitializeUIModeLegacyAndSavedModes(t *testing.T) {
	tests := []struct {
		name       string
		settings   string
		installed  bool
		wantMode   string
		wantPrompt bool
	}{
		{name: "legacy settings without ui mode", settings: `{"theme":"light"}`, wantMode: "advanced"},
		{name: "legacy installed state without settings", installed: true, wantMode: "advanced"},
		{name: "saved simple mode", settings: `{"ui_mode":"simple"}`, wantMode: "simple"},
		{name: "saved advanced mode", settings: `{"ui_mode":"advanced"}`, wantMode: "advanced"},
		{name: "onboarding pending survives restart", settings: `{"onboarding_pending":true,"ui_mode":""}`, wantPrompt: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := useUIModeTestBase(t)
			if tt.settings != "" {
				if err := WriteText(filepath.Join(base, "state", "settings.json"), tt.settings); err != nil {
					t.Fatal(err)
				}
			}
			if tt.installed {
				if err := WriteText(filepath.Join(base, "state", "installed_version.json"), `{"version":"1.0.0"}`); err != nil {
					t.Fatal(err)
				}
			}
			ReloadSettings()
			if err := InitializeUIMode(); err != nil {
				t.Fatal(err)
			}
			s := S()
			if s.UIMode != tt.wantMode || s.OnboardingPending != tt.wantPrompt {
				t.Fatalf("mode %q, pending %v; want mode %q, pending %v", s.UIMode, s.OnboardingPending, tt.wantMode, tt.wantPrompt)
			}
		})
	}
}

func TestSetUIModeCompletesOnboardingAndPreservesSettings(t *testing.T) {
	useUIModeTestBase(t)
	if err := InitializeUIMode(); err != nil {
		t.Fatal(err)
	}
	Update(func(s *Settings) { s.Expert = true; s.Theme = "dark" })
	if err := SetUIMode("simple"); err != nil {
		t.Fatal(err)
	}
	got := S()
	if got.UIMode != "simple" || got.OnboardingPending {
		t.Fatalf("mode %q, pending %v; want simple and completed", got.UIMode, got.OnboardingPending)
	}
	if !got.Expert || got.Theme != "dark" {
		t.Fatalf("unrelated settings changed: expert=%v theme=%q", got.Expert, got.Theme)
	}
	if err := SetUIMode("bogus"); err == nil {
		t.Fatal("invalid UI mode was accepted")
	}
	if _, err := os.Stat(settingsPath()); err != nil {
		t.Fatalf("settings were not persisted: %v", err)
	}
}
