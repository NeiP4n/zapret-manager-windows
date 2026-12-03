package awg

import (
	"reflect"
	"testing"
)

// Package 1.3.7 (hunt, H4): core.Shutdown stops running tunnels for
// every host via StopAllRunning; the selection of what to stop is
// this pure function.
func TestRunningTunnelNames(t *testing.T) {
	ts := []Tunnel{
		{Name: "alpha", Running: true},
		{Name: "beta", Running: false},
		{Name: "warp", Running: true},
		{Name: "gamma", Running: false},
	}
	if got := RunningTunnelNames(ts); !reflect.DeepEqual(got, []string{"alpha", "warp"}) {
		t.Fatalf("RunningTunnelNames = %v, want [alpha warp]", got)
	}
	if got := RunningTunnelNames(nil); len(got) != 0 {
		t.Fatalf("RunningTunnelNames(nil) = %v, want empty", got)
	}
	if got := RunningTunnelNames([]Tunnel{{Name: "x"}}); len(got) != 0 {
		t.Fatalf("RunningTunnelNames(all stopped) = %v, want empty", got)
	}
}
