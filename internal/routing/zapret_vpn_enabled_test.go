package routing

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// A destination in the «Через Zapret» bucket is direct traffic. Even with
// VPN enabled and a live client group, its DIRECT rule must come before
// the VPN bucket, and the Zapret engine must keep a positive scope for it
// without the VPN tunnel exclusions vetoing it.
func TestZapretBucketStaysDirectWithLiveVPN(t *testing.T) {
	p1312Base(t)
	c := vpnCfg(VPNSub{ID: "zv1", Name: "Тест", Enabled: true})
	c.TrafficMode = TrafficModeVPN
	c.DNSMode = "fake-ip"
	if err := saveCache("zv1", []ParsedNode{goodNode("🇳🇱 NL")}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(vpnCachePath("zv1")) }()
	c.VPN.Buckets = VPNBuckets{
		VPN:    "vpn.example.com\noverlap.example.net\n203.0.114.0/24",
		Direct: "direct.example.com",
		Zapret: "zap.example.org\noverlap.example.net\n203.0.113.0/24",
	}
	if !prioritizeZapretBucket(c) {
		t.Fatal("live fake-IP VPN must use the managed Zapret priority")
	}
	if doms, ips := zapretScopeContent(c); !slices.Contains(doms, "zap.example.org") || !slices.Contains(ips, "203.0.113.0/24") {
		t.Fatalf("Zapret scope lost direct bucket traffic: domains=%v ips=%v", doms, ips)
	}
	hostExclude := bucketHostExcludeContent(c)
	if strings.Contains(hostExclude, "zap.example.org\n") || strings.Contains(hostExclude, "overlap.example.net\n") {
		t.Fatalf("VPN exclusions veto the Zapret destinations: %q", hostExclude)
	}
	if !strings.Contains(hostExclude, "vpn.example.com\n") {
		t.Fatalf("VPN-only destination lost its exclusion: %q", hostExclude)
	}
	ipExclude := tunnelPolicyContent(c, ForeignSnapshot{}, nil)
	if strings.Contains(ipExclude, "203.0.113.0/24\n") {
		t.Fatalf("VPN exclusion overlaps the Zapret CIDR: %q", ipExclude)
	}
	if !strings.Contains(ipExclude, "203.0.114.0/24\n") {
		t.Fatalf("VPN-only CIDR lost its tunnel exclusion: %q", ipExclude)
	}
	for _, mode := range []string{TrafficModeVPN, TrafficModeZapret, ""} {
		cfg := c
		cfg.TrafficMode = mode
		m, err := Generate(cfg)
		if err != nil {
			t.Fatal(err)
		}
		rules := m["rules"].([]string)
		vpnRule := indexOf(rules, "DOMAIN-SUFFIX,vpn.example.com,VPN")
		if vpnRule < 0 {
			t.Fatalf("%s: live VPN bucket rule missing: %v", mode, rules)
		}
		for _, want := range []string{
			"DOMAIN-SUFFIX,zap.example.org,DIRECT",
			"DOMAIN-SUFFIX,overlap.example.net,DIRECT",
			"IP-CIDR,203.0.113.0/24,DIRECT,no-resolve",
		} {
			if pos := indexOf(rules, want); pos < 0 || pos >= vpnRule {
				t.Fatalf("%s: %q must precede the VPN bucket rule: %v", mode, want, rules)
			}
		}
		wantDefault := "MATCH,DIRECT"
		if mode == TrafficModeVPN {
			wantDefault = "MATCH,VPN"
		}
		if rules[len(rules)-1] != wantDefault {
			t.Fatalf("%s: default rule %q, want %q", mode, rules[len(rules)-1], wantDefault)
		}
	}
}
