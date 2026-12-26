package routing

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

func TestColdBootRecoversAndSwitchPreservesWorkingVPN(t *testing.T) {
	releaseSafetyFixture(t)
	const sub = "vpn-recovery-141"
	c := vpnCfg(VPNSub{ID: sub, Name: "fixture", Enabled: true})
	c.Version, c.TrafficMode = "fixture", TrafficModeVPN
	c.VPN.Buckets.Direct = "game.exe"
	if err := saveCache(sub, []ParsedNode{goodNode("fixture")}); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(vpnCachePath(sub))
	if err := save(c); err != nil {
		t.Fatal(err)
	}
	app.Update(func(s *app.Settings) { s.ZapretEnabled = true })
	osx.ProcStop(procName)
	calls := 0
	p1318Resolver(t, func(context.Context, string) ([]string, error) {
		calls++
		if !EngineRunning() {
			return nil, errors.New("system DNS down")
		}
		return []string{"192.0.2.6"}, nil
	})
	Boot()
	if calls != 2 || !EngineRunning() || !zapret.RoutingPolicyHealthy() || osx.ProcRunning(zapret.ProcName) || !strings.Contains(app.ReadText(zapret.ForeignExcludePath()), "192.0.2.6") {
		t.Fatalf("boot did not recover safely after %d lookups", calls)
	}
	if err := SetTrafficMode(TrafficModeZapret); err == nil || !strings.Contains(err.Error(), "game.exe") {
		t.Fatalf("expected conflict: %v", err)
	}
	if Load().TrafficMode != TrafficModeVPN || !EngineRunning() || !zapret.RoutingPolicyHealthy() {
		t.Fatal("rejected switch disrupted VPN")
	}
	if err := zapret.SetEnabled(true); err == nil {
		t.Fatal("empty scope allowed a manual start")
	}
	if err := SetTrafficMode(TrafficModeDirect); err != nil || EngineRunning() {
		t.Fatalf("direct mode failed: %v", err)
	}
}

func TestColdBootPersistentDNSFailureStaysClosed(t *testing.T) {
	releaseSafetyFixture(t)
	const sub = "vpn-recovery-offline"
	c := vpnCfg(VPNSub{ID: sub, Name: "fixture", Enabled: true})
	c.Version, c.TrafficMode = "fixture", TrafficModeVPN
	if err := saveCache(sub, []ParsedNode{goodNode("fixture")}); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(vpnCachePath(sub))
	if err := save(c); err != nil {
		t.Fatal(err)
	}
	osx.ProcStop(procName)
	calls := 0
	p1318Resolver(t, func(context.Context, string) ([]string, error) { calls++; return nil, errors.New("offline") })
	Boot()
	if calls != 2 || zapret.RoutingPolicyHealthy() || osx.ProcRunning(zapret.ProcName) {
		t.Fatalf("expected one retry and closed gate, calls=%d", calls)
	}
}

func TestTransientDNSFailureRejectsModeChangeBeforeSave(t *testing.T) {
	releaseSafetyFixture(t)
	const sub = "vpn-mode-dns"
	c := vpnCfg(VPNSub{ID: sub, Name: "fixture", Enabled: true})
	c.Version, c.TrafficMode = "fixture", TrafficModeZapret
	if err := saveCache(sub, []ParsedNode{goodNode("fixture")}); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(vpnCachePath(sub))
	if err := save(c); err != nil {
		t.Fatal(err)
	}
	calls := 0
	p1318Resolver(t, func(context.Context, string) ([]string, error) {
		calls++
		if calls == 1 {
			return []string{"192.0.2.6"}, nil
		}
		return nil, errors.New("temporary DNS failure")
	})
	if err := Restart(); err != nil {
		t.Fatal(err)
	}
	before := app.ReadText(genConf())
	resolveMu.Lock()
	resolveCache = map[string]resolveCacheEntry{}
	resolveMu.Unlock()
	err := SetTrafficMode(TrafficModeVPN)
	if err == nil || !strings.Contains(err.Error(), "не сохранено") || calls != 2 {
		t.Fatalf("expected refusal after DNS check, got %v (%d lookups)", err, calls)
	}
	if Load().TrafficMode != TrafficModeZapret || !EngineRunning() || !zapret.RoutingPolicyHealthy() || app.ReadText(genConf()) != before {
		t.Fatal("preflight changed active routing")
	}
}

func TestTrafficSwitchPreflight(t *testing.T) {
	p1312Base(t)
	path := app.P("state", "strategy.txt")
	body, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	defer func() {
		if os.IsNotExist(err) {
			os.Remove(path)
		} else {
			app.WriteFileAtomic(path, body)
		}
	}()
	if e := app.WriteText(path, "--filter-tcp=443 --hostlist=site.txt\n"); e != nil {
		t.Fatal(e)
	}
	old := app.S()
	defer app.Update(func(s *app.Settings) { *s = old })
	app.Update(func(s *app.Settings) { s.DirectAll = false; s.ZapretEnabled = true; s.Zapret2Enabled = false })
	c := Config{TrafficMode: TrafficModeDirect, DNSMode: "fake-ip"}
	c.VPN.Buckets.Direct = "game.exe"
	if err := checkTrafficMode(c, TrafficModeZapret); err == nil || !strings.Contains(err.Error(), "game.exe") || !strings.Contains(err.Error(), "не изменён") || strings.Contains(err.Error(), "остановлен") {
		t.Fatalf("unhelpful conflict: %v", err)
	}
	c.VPN.BucketsOff.Direct = "game.exe"
	if err := checkTrafficMode(c, TrafficModeZapret); err != nil {
		t.Fatalf("disabled entry blocked switch: %v", err)
	}
	c.VPN.BucketsOff.Direct = ""
	if err := checkTrafficMode(c, TrafficModeDirect); err != nil {
		t.Fatal(err)
	}
	c.TrafficMode = TrafficModeVPN
	if err := checkNewProcessRules(Config{}, c); err != nil {
		t.Fatalf("empty scope runs no packet filter: %v", err)
	}
	next := c
	next.VPN.Buckets.Zapret = "site.example.org"
	if err := checkNewProcessRules(c, next); err == nil || !strings.Contains(err.Error(), "game.exe") {
		t.Fatalf("activating scope must detect existing conflict: %v", err)
	}
	next.VPN.BucketsOff.Direct = "game.exe"
	if err := checkNewProcessRules(c, next); err != nil {
		t.Fatal(err)
	}
	app.Update(func(s *app.Settings) { s.DirectAll = true })
	if err := checkTrafficMode(next, TrafficModeZapret); err == nil {
		t.Fatal("global override ignored")
	}
	got := explainRouteConfig(next, ForeignSnapshot{}, "site.example.org", "")
	if got.Route != "напрямую" || got.Winner != "" || !strings.Contains(got.Reason, "Всё напрямую") {
		t.Fatalf("incorrect route under global override: %+v", got)
	}
}

func TestEndpointCacheKeyAndRecovery(t *testing.T) {
	p1312Base(t)
	calls := 0
	p1318Resolver(t, func(context.Context, string) ([]string, error) {
		calls++
		if calls == 1 {
			return nil, errors.New("offline")
		}
		return []string{"192.0.2.6"}, nil
	})
	node := "VPN.Example.org.:443"
	if len(resolveEndpointIPs(node)) != 0 {
		t.Fatal("first lookup should fail")
	}
	if len(resolveEndpointIPs("vpn.example.org")) != 0 || calls != 1 {
		t.Fatal("negative result not shared")
	}
	forgetFailedLookups([]string{node})
	if len(resolveEndpointIPs("vpn.example.org")) != 1 || ownResolutionStale([]string{node}, time.Now()) {
		t.Fatal("controller recovery didn't refresh cache")
	}
	forgetFailedLookups([]string{node})
	if len(resolveEndpointIPs(node)) != 1 || calls != 2 {
		t.Fatal("positive lookup should survive")
	}
}

func TestSlowControllerLeavesSystemDNSBudget(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	slow := func(child context.Context, _ string) ([]string, error) { <-child.Done(); return nil, child.Err() }
	system := func(child context.Context, _ string) ([]string, error) { return []string{"192.0.2.2"}, child.Err() }
	ips, err := lookupRealEndpoint(ctx, "vpn.example.org", true, slow, system)
	if err != nil || len(ips) != 1 {
		t.Fatalf("no time for system lookup: %v", err)
	}
}

func TestSwitchRejectsUnsupportedStrategyBeforeStop(t *testing.T) {
	releaseSafetyFixture(t)
	const sub = "switch-strategy"
	c := vpnCfg(VPNSub{ID: sub, Name: "fixture", Enabled: true})
	c.Version, c.TrafficMode = "fixture", TrafficModeZapret
	c.VPN.Buckets.Zapret = "site.example.org"
	node := goodNode("fixture")
	node.Proxy["server"] = "192.0.2.3"
	if err := saveCache(sub, []ParsedNode{node}); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(vpnCachePath(sub))
	if err := save(c); err != nil {
		t.Fatal(err)
	}
	for _, two := range []bool{false, true} {
		proc, file := zapret.ProcName, "strategy.txt"
		if two {
			proc, file = zapret.Proc2Name, "strategy2.txt"
		}
		path := app.P("state", file)
		old, readErr := os.ReadFile(path)
		defer func() {
			if os.IsNotExist(readErr) {
				os.Remove(path)
			} else {
				app.WriteFileAtomic(path, old)
			}
		}()
		defer osx.ProcStop(proc)
		app.Update(func(s *app.Settings) {
			s.ZapretEnabled, s.Zapret2Enabled, s.Expert = !two, two, false
			s.PortsTCP = "443"
		})
		if err := app.WriteText(path, "--filter-tcp=443 --dpi-desync=fake\n"); err != nil {
			t.Fatal(err)
		}
		if err := Restart(); err != nil || !osx.ProcRunning(proc) {
			t.Fatalf("initial %s: %v", proc, err)
		}
		if err := SetTrafficMode(TrafficModeVPN); err == nil || !strings.Contains(err.Error(), "нет секций") {
			t.Fatalf("expected strategy refusal for %s: %v", proc, err)
		}
		if Load().TrafficMode != TrafficModeZapret || !osx.ProcRunning(proc) || !EngineRunning() || !zapret.RoutingPolicyHealthy() {
			t.Fatalf("rejected switch interrupted %s", proc)
		}
		if err := app.WriteText(path, "--filter-tcp=443 --hostlist=old.txt --dpi-desync=fake\n"); err != nil {
			t.Fatal(err)
		}
		if err := SetTrafficMode(TrafficModeVPN); err != nil || !osx.ProcRunning(proc) {
			t.Fatalf("valid switch to VPN with %s: %v", proc, err)
		}
		if err := SetTrafficMode(TrafficModeZapret); err != nil || !osx.ProcRunning(proc) {
			t.Fatalf("return to %s: %v", proc, err)
		}
	}
}
