package routing

import (
	"context"
	"errors"
	"github.com/zapretmanager/zmwin/internal/app"
	"strings"
	"testing"
)

func TestManualVPNEnableRejectsDNSBeforeWritingOrReplacingActiveMode(t *testing.T) {
	oldBase, oldKV, oldProbe := app.Base, kv, manualVPNResolve
	app.Base = t.TempDir()
	kv = app.NewKV("routing")
	app.ReloadSettings()
	t.Cleanup(func() { app.Base = oldBase; kv = oldKV; manualVPNResolve = oldProbe; app.ReloadSettings() })
	previous := Load()
	previous.Mixomo.Enabled = true
	previous.VPN.Enabled = false
	previous.VPN.Buckets.Direct = "synthetic.example"
	if err := save(previous); err != nil {
		t.Fatal(err)
	}
	before := app.ReadText(app.P("state", "routing.json"))
	if before == "" {
		t.Fatal("missing temporary config fixture")
	}
	checked := false
	manualVPNResolve = func(_ context.Context, c Config) error {
		checked = true
		if !c.VPN.Enabled || c.Mixomo.Enabled || c.VPN.Buckets.Direct != "synthetic.example" {
			t.Fatalf("incorrect candidate: %+v", c)
		}
		if persisted := Load(); persisted.VPN.Enabled || !persisted.Mixomo.Enabled {
			t.Fatal("live mode changed before preflight")
		}
		return errors.New("synthetic DNS failure")
	}
	_, err := prepareManualVPNEnable(context.Background(), previous)
	if err == nil || !strings.Contains(err.Error(), "DNS") {
		t.Fatalf("unexpected preparation result %v", err)
	}
	err = applyWithPreparation(context.Background(), Config{}, nil, nil, prepareManualVPNEnable)
	if err == nil || !strings.Contains(err.Error(), "DNS") || !checked {
		t.Fatalf("unexpected guarded apply result %v", err)
	}
	if after := app.ReadText(app.P("state", "routing.json")); after != before {
		t.Fatal("DNS failure changed persisted routing bytes")
	}
}
func TestManualVPNEnablePreparationIsSideEffectFreeOnSuccess(t *testing.T) {
	oldProbe := manualVPNResolve
	t.Cleanup(func() { manualVPNResolve = oldProbe })
	manualVPNResolve = func(_ context.Context, c Config) error { return nil }
	old := Config{Mixomo: Mixomo{Enabled: true}, VPN: VPNConfig{Enabled: false, Buckets: VPNBuckets{Direct: "fixture.example"}}}
	next, err := prepareManualVPNEnable(context.Background(), old)
	if err != nil || !next.VPN.Enabled || next.Mixomo.Enabled || old.VPN.Enabled || !old.Mixomo.Enabled || next.VPN.Buckets != old.VPN.Buckets {
		t.Fatalf("unexpected config candidate %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = prepareManualVPNEnable(ctx, old); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled preflight rejected incorrectly: %v", err)
	}
}
