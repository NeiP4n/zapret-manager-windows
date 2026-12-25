package routing

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestProcessSelectorRejectDelimiter(t *testing.T) {
	for _, raw := range []string{"game,extra.exe", `C:\Games\game,extra.exe`, `"C:\Games\game,extra.exe"`, "game\tname.exe", "game\rname.exe", "game\x00name.exe", "game:stream.exe", "game*.exe", ".exe"} {
		t.Run(raw, func(t *testing.T) {
			if rule, ok := bucketEntry(raw, "VPN"); ok {
				t.Fatalf("invalid PROCESS-NAME accepted: %q", rule)
			}
			clean, warnings := validateBuckets(VPNBuckets{VPN: raw})
			if clean.VPN != "" || len(warnings) != 1 {
				t.Fatalf("clean=%q warnings=%v", clean.VPN, warnings)
			}
			c := Config{TrafficMode: TrafficModeVPN, DNSMode: "fake-ip", ForeignVPNOff: true}
			c.VPN.Buckets.VPN = raw
			if m, err := Generate(c); err == nil {
				t.Fatalf("invalid protected selector generated: %v", m["rules"])
			}
		})
	}
}

func TestProcessSelectorValidNamesAndPath(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`C:\Games, Inc\Game Name.EXE`, "Game Name.EXE"}, {`"C:\Games, Inc\Game Name.EXE"`, "Game Name.EXE"}, {`C:/Игры/Игра.exe`, "Игра.exe"}, {"game (x64).exe", "game (x64).exe"}, {"game.exe", "game.exe"},
	} {
		if rule, ok := bucketEntry(tc.raw, "VPN"); !ok || rule != "PROCESS-NAME,"+tc.want+",VPN" || len(strings.Split(rule, ",")) != 3 {
			t.Fatalf("%q generated %q ok=%v", tc.raw, rule, ok)
		}
	}
}

func TestProcessSelectorRejectWithoutSaving(t *testing.T) {
	p1312Base(t)
	before := Load()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cancel()
	// Even a direct non-API caller gets the validation error before apply.
	err := VPNSetBuckets(ctx, VPNBuckets{VPN: "foo,bar.exe"}, VPNBuckets{})
	if err == nil || !strings.Contains(err.Error(), "PROCESS-NAME") {
		t.Fatalf("unexpected result %v", err)
	}
	if !reflect.DeepEqual(Load(), before) {
		t.Fatal("rejected selector changed saved config")
	}
}

func TestProcessSelectorRawCRLF(t *testing.T) {
	c := Config{TrafficMode: TrafficModeVPN, DNSMode: "fake-ip", ForeignVPNOff: true}
	c.VPN.Buckets.VPN = "game.exe\r\nother.exe\r\n"
	if _, err := Generate(c); err != nil {
		t.Fatal(err)
	}
	c.VPN.Buckets.VPN = "game\rname.exe"
	if _, err := Generate(c); err == nil {
		t.Fatal("embedded CR bypassed validation")
	}
	if rules, _ := bucketRules(c.VPN.Buckets.VPN, "VPN"); len(rules) != 0 {
		t.Fatalf("embedded CR produced rules: %v", rules)
	}
	if err := zapretPolicyConstraint(c); err == nil {
		t.Fatal("invalid protected selector bypassed packet gate")
	}
}

func TestIntegrationASTRARejectMalformedProtectedProcess(t *testing.T) {
	c := Config{TrafficMode: TrafficModeVPN, Astra: AstraSettings{Scope: "all", Solo: true, UDP: true}, ForeignVPNOff: true}
	c.VPN.Buckets.VPN = "foo,bar.exe"
	if _, err := Generate(c); err == nil || !strings.Contains(err.Error(), "PROCESS-NAME") {
		t.Fatalf("ASTRA projected invalid protected rule: %v", err)
	}
	if r := explainRouteConfig(c, ForeignSnapshot{}, "example.net", "foo.exe"); r.Route != "ошибка" {
		t.Fatalf("malformed policy explained as %q", r.Route)
	}
	draft := &VPNRuleExpectation{Buckets: c.VPN.Buckets}
	if _, _, err := ExplainRoutePreview("example.net", "foo.exe", draft); err == nil || !strings.Contains(err.Error(), "PROCESS-NAME") {
		t.Fatalf("invalid draft not rejected: %v", err)
	}
}
