package web

import "testing"

func TestShutdownAction(t *testing.T) {
	for _, tc := range []struct {
		service, console bool
		want             string
	}{
		{true, false, "service"},
		{false, true, "console"},
		{true, true, "service"}, // service wins: the SCM owns the lifecycle
		{false, false, "none"},
	} {
		if got := ShutdownAction(tc.service, tc.console); got != tc.want {
			t.Errorf("ShutdownAction(%v, %v) = %q, want %q", tc.service, tc.console, got, tc.want)
		}
	}
}
