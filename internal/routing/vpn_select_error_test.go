package routing

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestVPNAutoSelectionReportsControllerFailure(t *testing.T) {
	p1312Base(t)
	oldConfig := Load()
	oldSelect, oldRunning := vpnSelectNode, engineProcRunning
	t.Cleanup(func() {
		vpnSelectNode, engineProcRunning = oldSelect, oldRunning
		if err := save(oldConfig); err != nil {
			t.Error(err)
		}
	})
	failure := errors.New("injected controller failure")
	for _, tc := range []struct {
		name                   string
		enabled, running, fail bool
		wantCalls              int
	}{
		{"running-controller-error", true, true, true, 1},
		{"running-success", true, true, false, 1},
		{"stopped", true, false, true, 0},
		{"disabled", false, true, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := oldConfig
			c.VPN.Enabled = tc.enabled
			c.VPN.ActiveSub, c.VPN.ActiveName = "sub", "node"
			if err := save(c); err != nil {
				t.Fatal(err)
			}
			engineProcRunning = func() bool { return tc.running }
			calls := 0
			vpnSelectNode = func(_ context.Context, group, node string) error {
				calls++
				if group != vpnGroup || node != vpnAutoGroup {
					t.Fatalf("unexpected selection %q %q", group, node)
				}
				if tc.fail {
					return failure
				}
				return nil
			}
			err := VPNSelect("")
			if tc.fail && tc.wantCalls > 0 {
				if !errors.Is(err, failure) || !strings.Contains(err.Error(), "сохранён, но не применён") {
					t.Fatalf("controller error hidden: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if calls != tc.wantCalls {
				t.Fatalf("controller calls=%d want=%d", calls, tc.wantCalls)
			}
			got := Load()
			if got.VPN.ActiveSub != "" || got.VPN.ActiveName != "" || got.VPN.Enabled != tc.enabled {
				t.Fatalf("selection was not saved or enable flag changed: %+v", got.VPN)
			}
		})
	}
}
