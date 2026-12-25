package routing

import (
	"strings"
	"testing"
)

func TestProcessAliasOffMatchesCompiledSelector(t *testing.T) {
	c := Config{TrafficMode: TrafficModeVPN, DNSMode: "fake-ip"}
	c.VPN.Buckets = VPNBuckets{VPN: `C:\Игры\CS2.EXE` + "\ncs2.exe\nexample.net"}
	c.VPN.BucketsOff = VPNBuckets{VPN: "CS2.exe"}
	// Both spellings compile to the same process selector; disabling it
	// must not leave the path alias alive.
	if got := c.activeBuckets().VPN; !strings.Contains(got, `C:\Игры\CS2.EXE`) {
		t.Fatalf("existing active VPN alias must not silently become DIRECT: %q", got)
	}
	c.VPN.BucketsOff = validateBucketsOff(c.VPN.Buckets, c.VPN.BucketsOff)
	if got := c.activeBuckets().VPN; got != "example.net" {
		t.Fatalf("active after save: %q", got)
	}
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range m["rules"].([]string) {
		if strings.HasPrefix(rule, "PROCESS-NAME,") {
			t.Fatalf("disabled process still generated: %s", rule)
		}
	}
	if m["find-process-mode"] != "off" {
		t.Fatal("disabled selector enabled process lookup")
	}
}

func TestProcessAliasMoveGeneratedRule(t *testing.T) {
	c := Config{TrafficMode: TrafficModeVPN, DNSMode: "fake-ip", ForeignVPNOff: true}
	c.VPN.Buckets = VPNBuckets{VPN: `C:\Игры\CS2.EXE` + "\ncs2.exe"}
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	if !matchBucket(c.VPN.Buckets.VPN, "", nil, "cs2.exe") {
		t.Fatal("basename did not match")
	}
	if indexOf(m["rules"].([]string), "PROCESS-NAME,cs2.exe,REJECT") < 0 {
		t.Fatal("expected protected rule")
	}
	// Payload after the fixed editor moves all aliases to Direct.
	c.VPN.Buckets = VPNBuckets{Direct: "cs2.exe"}
	m, err = Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	rules := m["rules"].([]string)
	if indexOf(rules, "PROCESS-NAME,cs2.exe,REJECT") >= 0 || indexOf(rules, "PROCESS-NAME,cs2.exe,DIRECT") < 0 {
		t.Fatalf("unexpected routes: %v", rules)
	}
	if zapretPolicyConstraint(c) == nil {
		t.Fatal("direct process must retain winws safety guard")
	}
}
