package main

import (
	"testing"

	"github.com/zapretmanager/zmwin/internal/osx"
)

// The 1.3.5 host-mode resolver: an explicit setting wins; without one
// the mode is derived from the service state so existing installations
// keep their behaviour and only new ones land in console mode.
func TestResolveHostMode(t *testing.T) {
	auto := svcFacts{Installed: true, StartType: osx.StartTypeAutomatic}
	manual := svcFacts{Installed: true, StartType: osx.StartTypeManual}
	disabled := svcFacts{Installed: true, StartType: osx.StartTypeDisabled}
	none := svcFacts{}

	cases := []struct {
		name     string
		explicit string
		facts    svcFacts
		want     string
	}{
		{"explicit console beats auto service", "console", auto, "console"},
		{"explicit service beats no service", "service", none, "service"},
		{"derived: auto service", "", auto, "service"},
		{"derived: manual service", "", manual, "console"},
		{"derived: disabled service", "", disabled, "console"},
		{"derived: no service", "", none, "console"},
		{"derived: unknown start type", "", svcFacts{Installed: true, StartType: osx.StartTypeUnknown}, "console"},
		{"garbage setting is not explicit", "banana", auto, "service"},
	}
	for _, c := range cases {
		if got := resolveHostMode(c.explicit, c.facts); got != c.want {
			t.Errorf("%s: resolveHostMode(%q, %+v) = %q, want %q", c.name, c.explicit, c.facts, got, c.want)
		}
	}
}

// The launch fork matrix (§11.8): a running service is never displaced
// silently; an auto-start stopped service asks; everything else is a
// plain console.
func TestConsoleFork(t *testing.T) {
	cases := []struct {
		name  string
		facts svcFacts
		want  forkKind
	}{
		{"running, automatic", svcFacts{Installed: true, Running: true, StartType: osx.StartTypeAutomatic}, forkAskRunning},
		{"running, manual", svcFacts{Installed: true, Running: true, StartType: osx.StartTypeManual}, forkAskRunning},
		{"stopped, automatic", svcFacts{Installed: true, StartType: osx.StartTypeAutomatic}, forkAskAutoStopped},
		{"stopped, manual", svcFacts{Installed: true, StartType: osx.StartTypeManual}, forkConsole},
		{"stopped, disabled", svcFacts{Installed: true, StartType: osx.StartTypeDisabled}, forkConsole},
		{"not installed", svcFacts{}, forkConsole},
	}
	for _, c := range cases {
		if got := consoleFork(c.facts); got != c.want {
			t.Errorf("%s: consoleFork(%+v) = %v, want %v", c.name, c.facts, got, c.want)
		}
	}
}

// 1.3.8: a launch with no terminal takes the fork's Enter defaults —
// the mapping is the whole contract of the windowless fork.
func TestForkAutoAction(t *testing.T) {
	if got := forkAutoAction(forkAskRunning); got != "panel" {
		t.Errorf("forkAutoAction(forkAskRunning) = %q, want panel", got)
	}
	if got := forkAutoAction(forkAskAutoStopped); got != "console" {
		t.Errorf("forkAutoAction(forkAskAutoStopped) = %q, want console", got)
	}
	if got := forkAutoAction(forkConsole); got != "console" {
		t.Errorf("forkAutoAction(forkConsole) = %q, want console", got)
	}
}
