package doh

import (
	"github.com/zapretmanager/zmwin/internal/app"
	"testing"
)

func isolatedStatusConfig(t *testing.T) {
	t.Helper()
	base, old, oldFO := app.Base, kv, kvFO
	app.Base = t.TempDir()
	kv = app.NewKV("doh")
	kvFO = app.NewKV("doh_fo")
	t.Cleanup(func() { app.Base = base; kv = old; kvFO = oldFO })
}

// Audit 2026-12-18: status polling probed bootstrap DNS while DoH off.
func TestAuditBootCheckSkipsWhenDisabled(t *testing.T) {
	isolatedStatusConfig(t)
	resetDoH(Config{Enabled: false, Mode: "proxy", Provider: "cloudflare", Bootstrap: "127.0.0.1"})
	if info := BootCheck(false); info.Need {
		t.Errorf("disabled DoH must not probe bootstrap: %+v", info)
	}
	if st := Status(false); st.BootCheck.Need {
		t.Errorf("Status must not probe bootstrap while disabled: %+v", st.BootCheck)
	}
}
