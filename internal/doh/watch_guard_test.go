package doh

import (
	"os"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestWatchRechecksConfigurationBeforeReapplying(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен изолированный ZM_BASE")
	}
	previous, oldApply, oldProxy := load(), reapplySystem, proxy
	proxy = &Proxy{}
	defer func() { save(previous); reapplySystem = oldApply; proxy = oldProxy }()
	calls := 0
	reapplySystem = func(_ *Config, _ []string) error { calls++; return nil }
	for _, c := range []Config{
		{Mode: "proxy", Enabled: false},
		{Mode: "windows", Enabled: true},
	} {
		save(c)
		reapplyAdapters()
		if calls != 0 {
			t.Fatalf("reapplied DNS after configuration changed: %+v", c)
		}
	}
	if !app.S().DirectAll {
		for i, c := range []Config{
			{Mode: "proxy", Enabled: true},
			{Mode: "proxy", Enabled: true, Failover: true},
			{Mode: "proxy", Enabled: true, Direct: true},
		} {
			save(c)
			clearState()
			reapplyAdapters()
			if calls != i+1 {
				t.Fatalf("active proxy configuration %+v: got %d calls", c, calls)
			}
		}
		if calls != 3 {
			t.Fatalf("active proxy and failover: got %d calls", calls)
		}
		for _, c := range []Config{
			{Mode: "proxy", Enabled: true, Failover: true},
			{Mode: "proxy", Enabled: true, Direct: true},
		} {
			save(c)
			saveState(foState{Mode: "direct"})
			reapplyAdapters()
			if calls != 3 {
				t.Fatalf("reapplied DNS during direct fallback: %+v calls=%d", c, calls)
			}
		}
	}
}
