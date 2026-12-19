//go:build windows

package main

import (
	"github.com/zapretmanager/zmwin/internal/monitor"
	"testing"
)

func TestFocusedPing(t *testing.T) {
	ms := 42
	snap := monitor.Snapshot{Rows: []monitor.Row{{Path: `C:\Games\game.exe`, Ping: &ms}}}
	for _, tc := range []struct{ path, want string }{
		{`c:\games\GAME.exe`, "GAME.exe · 42 мс"},
		{`C:\other.exe`, "other.exe · —"},
		{"", "Окно · —"},
	} {
		if got := focusedPing(tc.path, snap); got != tc.want {
			t.Errorf("focusedPing(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

func TestPingSlotStableAcrossReadings(t *testing.T) {
	if pingSlotText("server", "Ping 9 мс") != pingSlotText("server", "Ping 104 мс") {
		t.Fatal("server slot changes with the reading")
	}
	if pingSlotText("focus", "game.exe · 9 мс") != pingSlotText("focus", "game.exe · 104 мс") {
		t.Fatal("focused application slot changes with the reading")
	}
}
