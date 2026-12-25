package awg

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestIntegrationManualAWGRespectsTunnelLock(t *testing.T) {
	oldBase, oldDev := app.Base, app.Dev
	app.Base, app.Dev = t.TempDir(), true
	app.ReloadSettings()
	t.Cleanup(func() { app.Base, app.Dev = oldBase, oldDev; app.ReloadSettings() })
	const name = "qa_integration_lock"
	const conf = "[Interface]\nPrivateKey = synthetic\nAddress = 192.0.2.2\n[Peer]\nPublicKey = synthetic\nEndpoint = 192.0.2.1:1234\nAllowedIPs = 192.0.2.0/24\n"
	if err := SaveConf(name, conf); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { devUp.Delete(name) })
	unlock := lockTunnel(name)
	locked := true
	defer func() {
		if locked {
			unlock()
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- SetRunning(ctx, name, true) }()
	select {
	case err := <-done:
		t.Fatalf("manual request bypassed tunnel lock: %v", err)
	case <-time.After(25 * time.Millisecond):
	}
	cancel()
	unlock()
	locked = false
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("unexpected result %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("manual worker stuck")
	}
	if devTunnelRunning(name) {
		t.Fatal("cancelled manual request changed service state")
	}
}
