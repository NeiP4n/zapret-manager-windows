package web

import (
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestUIModeAPIReportsOnboardingAndPersistsSelection(t *testing.T) {
	old := app.S()
	srv, tok := setupPanel(t)
	t.Cleanup(func() { app.Update(func(s *app.Settings) { *s = old }) })
	app.Update(func(s *app.Settings) { s.UIMode = ""; s.OnboardingPending = true })

	resp, status := post(t, srv, tok, "status", `{}`, true)
	if resp.StatusCode != 200 || status["onboarding_pending"] != true || status["ui_mode"] != "" {
		t.Fatalf("pending status = HTTP %d, %#v", resp.StatusCode, status)
	}

	resp, selected := post(t, srv, tok, "ui_mode_set", `{"mode":"simple"}`, true)
	if resp.StatusCode != 200 || selected["ui_mode"] != "simple" {
		t.Fatalf("select simple = HTTP %d, %#v", resp.StatusCode, selected)
	}
	if got := app.S(); got.UIMode != "simple" || got.OnboardingPending {
		t.Fatalf("saved settings = mode %q, pending %v", got.UIMode, got.OnboardingPending)
	}

	resp, invalid := post(t, srv, tok, "ui_mode_set", `{"mode":"unknown"}`, true)
	if resp.StatusCode != 200 || invalid["error"] == nil {
		t.Fatalf("invalid mode = HTTP %d, %#v", resp.StatusCode, invalid)
	}
	if got := app.S(); got.UIMode != "simple" || got.OnboardingPending {
		t.Fatalf("invalid selection changed mode: %#v", got)
	}
}
