package awg

import (
	"testing"
	"time"
)

func TestProbeHandshakeFreshness(t *testing.T) {
	start := time.Unix(1000, 0)
	now := time.Unix(1010, 0)
	tests := []struct {
		name              string
		previous, current int64
		want              bool
	}{
		{"zero", 0, 0, false},
		{"stale_nonzero", 900, 900, false},
		{"unchanged_same_second", 1000, 1000, false},
		{"old_even_if_newly_observed", 0, 999, false},
		{"fresh", 900, 1002, true},
		{"first_handshake_at_start", 0, 1000, true},
		{"future", 900, 1011, false},
		{"negative", 0, -1, false},
		{"previous_newer", 1010, 1009, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := probeHandshakeFresh(tt.current, tt.previous, start, now); got != tt.want {
				t.Fatalf("fresh=%v, want %v", got, tt.want)
			}
		})
	}
}
