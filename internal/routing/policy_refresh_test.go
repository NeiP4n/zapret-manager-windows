package routing

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

func TestDNSFailureBlocksPolicyPublication(t *testing.T) {
	p1312Base(t)
	p1318Resolver(t, func(context.Context, string) ([]string, error) {
		return nil, fmt.Errorf("injected DNS failure")
	})
	c := vpnCfg(VPNSub{ID: "policy-dns", Name: "fixture", Enabled: true})
	if err := saveCache("policy-dns", []ParsedNode{goodNode("fixture")}); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(vpnCachePath("policy-dns"))
	if _, err := resolvedOwnEndpoints(c); err == nil || !strings.Contains(err.Error(), "h.example.com") {
		t.Fatalf("unresolved node must be a policy error: %v", err)
	}
	if _, err := writeTunnelExcludeChecked(c, ForeignSnapshot{}); err == nil {
		t.Fatal("partial exclusion publication must fail")
	}
	c.VPN.Enabled = false
	if _, err := resolvedOwnEndpoints(c); err != nil {
		t.Fatalf("disabled subscription must not block policy: %v", err)
	}
}

func TestForeignRefreshUsesAppliedState(t *testing.T) {
	p1312Base(t)
	old, oldAt, oldNodes := foreignApplied, foreignAppliedAt, foreignAppliedNodes
	defer func() { foreignApplied, foreignAppliedAt, foreignAppliedNodes = old, oldAt, oldNodes }()
	now := time.Now()
	foreignApplied = ForeignSnapshot{Endpoints: []string{"192.0.2.1"}}
	foreignAppliedAt = now
	foreignAppliedNodes = []string{"node.example.com"}
	newSnap := ForeignSnapshot{Endpoints: []string{"192.0.2.2"}}
	SaveForeignSnapshot(newSnap)
	defer os.Remove(foreignSnapshotPath())
	if !foreignPolicyNeedsApply(newSnap, foreignAppliedNodes, now, true) {
		t.Fatal("UI observation swallowed an unapplied endpoint change")
	}
	if !foreignPolicyNeedsApply(foreignApplied, []string{"other.example.com"}, now, true) {
		t.Fatal("changed node set must trigger refresh")
	}
	if !foreignPolicyNeedsApply(foreignApplied, foreignAppliedNodes, now.Add(resolveCacheTTL), true) {
		t.Fatal("expired DNS exclusions must be refreshed")
	}
	if !foreignPolicyNeedsApply(foreignApplied, foreignAppliedNodes, now, false) {
		t.Fatal("failed apply must be retried")
	}
	if foreignPolicyNeedsApply(foreignApplied, foreignAppliedNodes, now, true) {
		t.Fatal("unchanged, healthy and fresh policy must not restart")
	}
}

func TestIdenticalPolicyDoesNotRepublish(t *testing.T) {
	p1312Base(t)
	// Simulate process starts even on Windows; use the isolated ZM_BASE.
	oldDev := app.Dev
	app.Dev = true
	defer func() { app.Dev = oldDev }()
	oldConfig, oldSettings := Load(), app.S()
	oldSeal := sealRoutingPolicy
	oldApplied, oldAt, oldNodes := foreignApplied, foreignAppliedAt, foreignAppliedNodes
	defer func() {
		sealRoutingPolicy = oldSeal
		foreignApplied, foreignAppliedAt, foreignAppliedNodes = oldApplied, oldAt, oldNodes
		_ = save(oldConfig)
		app.Update(func(s *app.Settings) { *s = oldSettings })
	}()
	app.Update(func(s *app.Settings) {
		s.DirectAll, s.ZapretEnabled, s.Zapret2Enabled = false, false, false
	})
	if err := save(Config{}); err != nil {
		t.Fatal(err)
	}
	if err := app.WriteText(zapret.ForeignExcludePath(), "invalid fixture\n"); err != nil {
		t.Fatal(err)
	}
	calls := 0
	sealRoutingPolicy = func(p zapret.RoutingPolicyFiles) error {
		calls++
		return oldSeal(p)
	}
	for i := 0; i < 2; i++ {
		if err := restartWithSnapshot(ForeignSnapshot{}, false, false); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("identical policy published %d times, want 1", calls)
	}
}

func TestForeignRefreshWithStoppedMihomo(t *testing.T) {
	p1312Base(t)
	if !app.Dev {
		t.Skip("simulation only")
	}
	old := app.S()
	oldConfig := Load()
	oldDetect := detectForeign
	oldApplied, oldAt, oldNodes := foreignApplied, foreignAppliedAt, foreignAppliedNodes
	defer func() {
		detectForeign = oldDetect
		foreignApplied, foreignAppliedAt, foreignAppliedNodes = oldApplied, oldAt, oldNodes
		_ = save(oldConfig)
		app.Update(func(s *app.Settings) { *s = old })
		zapret.SetRoutingPolicyError(nil)
		osx.ProcStop(zapret.ProcName)
	}()
	app.Update(func(s *app.Settings) {
		s.DirectAll, s.Expert = false, false
		s.ZapretEnabled, s.Zapret2Enabled = true, false
	})
	if err := save(Config{}); err != nil {
		t.Fatal(err)
	}
	osx.ProcStop(procName)
	detectForeign = func() ForeignSnapshot {
		return ForeignSnapshot{Endpoints: []string{"203.0.113.42"}}
	}
	// The engine may be uninstalled or fail to build; publication must
	// still include the new foreign endpoint and leave mihomo stopped.
	_ = refreshForeignPolicy(false)
	if osx.ProcRunning(procName) {
		t.Fatal("refresh resurrected mihomo")
	}
	if !strings.Contains(app.ReadText(zapret.ForeignExcludePath()), "203.0.113.42\n") {
		t.Fatal("foreign endpoint not applied with mihomo stopped")
	}
	if !ForeignEqual(foreignApplied, detectForeign()) {
		t.Fatal("applied snapshot not advanced")
	}
}

func TestDNSFailureKeepsSharedGateClosed(t *testing.T) {
	p1312Base(t)
	if !app.Dev {
		t.Skip("simulation only")
	}
	oldConfig, oldSettings := Load(), app.S()
	oldDetect := detectForeign
	oldApplied, oldAt, oldNodes := foreignApplied, foreignAppliedAt, foreignAppliedNodes
	defer func() {
		detectForeign = oldDetect
		foreignApplied, foreignAppliedAt, foreignAppliedNodes = oldApplied, oldAt, oldNodes
		_ = save(oldConfig)
		app.Update(func(s *app.Settings) { *s = oldSettings })
		zapret.SetRoutingPolicyError(nil)
	}()
	detectForeign = func() ForeignSnapshot { return ForeignSnapshot{} }
	app.Update(func(s *app.Settings) {
		s.DirectAll, s.Expert = false, false
		s.ZapretEnabled, s.Zapret2Enabled = true, false
	})
	c := vpnCfg(VPNSub{ID: "policy-dns-gate", Name: "fixture", Enabled: true})
	if err := saveCache("policy-dns-gate", []ParsedNode{goodNode("fixture")}); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(vpnCachePath("policy-dns-gate"))
	if err := save(c); err != nil {
		t.Fatal(err)
	}
	p1318Resolver(t, func(context.Context, string) ([]string, error) {
		return nil, fmt.Errorf("injected DNS failure")
	})
	osx.ProcStop(procName)
	if err := refreshForeignPolicyForced(false, true); err == nil || !strings.Contains(err.Error(), "не удалось разрешить адрес VPN-узла") {
		t.Fatalf("apply must expose DNS failure: %v", err)
	}
	if zapret.RoutingPolicyHealthy() {
		t.Fatal("failed DNS apply must not become healthy")
	}
	if _, err := zapret.BuildArgs(); err == nil || !strings.Contains(err.Error(), "не удалось разрешить адрес VPN-узла") {
		t.Fatalf("builder bypassed DNS failure: %v", err)
	}
	if osx.ProcRunning(zapret.ProcName) || osx.ProcRunning(zapret.Proc2Name) {
		t.Fatal("Zapret must remain stopped after DNS failure")
	}
}

func TestSameEndpointIPs(t *testing.T) {
	if !sameEndpointIPs([]string{"1.1.1.1"}, []string{"1.1.1.1"}) {
		t.Fatal("equal endpoints")
	}
	if sameEndpointIPs([]string{"1.1.1.1"}, []string{"8.8.8.8"}) {
		t.Fatal("changed endpoints")
	}
	if !sameEndpointIPs(nil, []string{}) {
		t.Fatal("empty endpoints")
	}
}

func TestInvalidEndpointDoesNotQueryDNS(t *testing.T) {
	p1312Base(t)
	p1318Resolver(t, func(context.Context, string) ([]string, error) {
		t.Fatal("invalid endpoint reached DNS")
		return nil, nil
	})
	c := vpnCfg(VPNSub{ID: "invalid-endpoint", Name: "fixture", Enabled: true})
	n := goodNode("fixture")
	n.Proxy["server"] = "120"
	if err := saveCache("invalid-endpoint", []ParsedNode{n}); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(vpnCachePath("invalid-endpoint"))
	// The cache loader rejects malformed entries before generating outbounds.
	if got := ownNodeEndpoints(c); len(got) != 0 {
		t.Fatalf("invalid endpoints: %v", got)
	}
	if validServerAddress("120") {
		t.Fatal("numeric label accepted")
	}
}
