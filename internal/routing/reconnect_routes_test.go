package routing

import (
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestRouteProgramWithoutInstalledFile(t *testing.T) {
	const path = `"C:\Игры\My Game\Client.exe"`
	if rule, ok := bucketEntry(path, "VPN"); !ok || rule != "PROCESS-NAME,Client.exe,VPN" || !matchBucket(path, "", nil, "client.exe") {
		t.Fatalf("path and process must produce the same rule: %q", rule)
	}
	for _, invalid := range []string{".exe", "bad,name.exe", "https://example.org/setup.exe", "a?.exe"} {
		if _, ok := bucketEntry(invalid, "VPN"); ok {
			t.Errorf("invalid process %q", invalid)
		}
	}
}

func TestRouteEditKeepsNewSelectionAndRejectsUnsupportedExclusion(t *testing.T) {
	p1312Base(t)
	old := app.S()
	defer app.Update(func(s *app.Settings) { *s = old })
	app.Update(func(s *app.Settings) { s.DirectAll, s.ZapretEnabled = false, true })
	c := Config{DNSMode: "fake-ip", TrafficMode: TrafficModeZapret}
	c.VPN.ActiveName = "new server"
	edit := VPNConfig{ActiveName: "old server", Buckets: VPNBuckets{VPN: "client.exe"}}
	next := withRouteLists(c, edit)
	if next.VPN.ActiveName != c.VPN.ActiveName || next.VPN.Buckets != edit.Buckets {
		t.Fatal("route edit changed server or lost rules")
	}
	if err := checkNewProcessRules(c, next); err != nil {
		t.Fatal(err)
	}
	edit.Buckets.Direct = "other.exe"
	conflict := withRouteLists(c, edit)
	if checkNewProcessRules(next, conflict) == nil {
		t.Fatal("direct process exclusion would break active Zapret")
	}
	if err := checkNewProcessRules(conflict, next); err != nil {
		t.Fatal("must allow removing conflicts", err)
	}
}
