package main

import "testing"

// Package 1.3.4: the launcher's downgrade gate. The loop it closes: the
// panel updated the service to a newer version, then a hand-started older
// exe reinstalled itself over it and the panel offered the update again.
func TestShouldInstall(t *testing.T) {
	cases := []struct {
		name         string
		launched     string
		installed    string
		serviceExist bool
		want         bool
	}{
		{"ручной апгрейд новее", "1.3.4", "1.3.3", true, true},
		{"старый exe при живой новой установке", "1.2.0", "1.3.3", true, false},
		{"та же версия — ремонт", "1.3.3", "1.3.3", true, true},
		{"службы нет — первая установка", "1.2.0", "1.3.3", false, true},
		{"нет записи о версии", "1.2.0", "", true, true},
		{"v-префикс у установленной", "1.2.0", "v1.3.3", true, false},
	}
	for _, c := range cases {
		if got := shouldInstall(c.launched, c.installed, c.serviceExist); got != c.want {
			t.Errorf("%s: shouldInstall(%q, %q, %v) = %v, want %v",
				c.name, c.launched, c.installed, c.serviceExist, got, c.want)
		}
	}
}

// Package 1.3.7 (hunt, H7): the fast path must not spawn the tray
// companion from an installed copy that predates the `tray` command —
// a pre-1.3.6 exe answers an unknown command with an elevation prompt
// and a usage printout, not with an icon.
func TestTrayCompanionSupported(t *testing.T) {
	cases := []struct {
		name      string
		installed string
		known     bool
		want      bool
	}{
		{"первый трей — 1.3.6", "1.3.6", true, true},
		{"новее", "1.3.7", true, true},
		{"старее — 1.3.5", "1.3.5", true, false},
		{"старьё — 1.2.0", "1.2.0", true, false},
		{"записи нет (до-1.3.4 установка)", "", false, false},
		{"v-префикс", "v1.3.6", true, true},
	}
	for _, c := range cases {
		if got := trayCompanionSupported(c.installed, c.known); got != c.want {
			t.Errorf("%s: trayCompanionSupported(%q, %v) = %v, want %v",
				c.name, c.installed, c.known, got, c.want)
		}
	}
}

// 1.3.8: the windowless split — terminal tools may attach to the
// parent console, the hidden machinery must never do it.
func TestTerminalCommand(t *testing.T) {
	for _, cmd := range []string{"tray", "service", "console",
		"restart-helper", "console-restart-helper", "to-service-helper"} {
		if terminalCommand(cmd) {
			t.Errorf("terminalCommand(%q) = true, want false (machinery)", cmd)
		}
	}
	for _, cmd := range []string{"", "open", "version", "help", "h", "?",
		"menu", "status", "run", "install", "update", "uninstall", "bogus"} {
		if !terminalCommand(cmd) {
			t.Errorf("terminalCommand(%q) = false, want true (terminal tool)", cmd)
		}
	}
}
