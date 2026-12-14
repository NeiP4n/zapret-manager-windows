package routing

import (
	"slices"
	"strings"
	"testing"
)

func TestVPNZapretScopePriorityRules(t *testing.T) {
	p1312Base(t)
	old := Load()
	t.Cleanup(func() { _ = save(old) })
	c := Config{TrafficMode: TrafficModeVPN, DNSMode: "fake-ip"}
	c.VPN.Buckets = VPNBuckets{
		VPN: "example.com\n203.0.113.0/24\n2001:db8::/32\nvpn-only.example.net\n203.0.114.0/24\nboth-only.example.net",
		Direct: "skip.example.com\n203.0.113.128/25\nboth-only.example.net",
		Zapret: "example.com\n203.0.113.0/24\n2001:db8::/32\napp.exe\npaused.example.net\nskip.example.com",
	}
	c.VPN.BucketsOff.Zapret = "paused.example.net"
	if err := save(c); err != nil {
		t.Fatal(err)
	}
	d, n := zapretScopeContent(c)
	if !slices.Equal(d, []string{"example.com"}) || !slices.Equal(n, []string{"2001:db8::/32", "203.0.113.0/24"}) {
		t.Fatalf("scope: %v %v", d, n)
	}
	want := "AND,((OR,((DOMAIN-SUFFIX,example.com),(IP-CIDR6,2001:db8::/32,no-resolve),(IP-CIDR,203.0.113.0/24,no-resolve)))" +
		",(NOT,((OR,((DOMAIN-SUFFIX,skip.example.com),(IP-CIDR,203.0.113.128/25,no-resolve),(DOMAIN-SUFFIX,both-only.example.net)))))),DIRECT"
	wantDirect := "AND,((OR,((DOMAIN-SUFFIX,example.com),(DOMAIN-SUFFIX,skip.example.com),(IP-CIDR6,2001:db8::/32,no-resolve),(IP-CIDR,203.0.113.0/24,no-resolve)))" +
		",(OR,((DOMAIN-SUFFIX,skip.example.com),(IP-CIDR,203.0.113.128/25,no-resolve),(DOMAIN-SUFFIX,both-only.example.net)))),DIRECT"
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	rules := m["rules"].([]string)
	early := indexOf(rules, want)
	direct := indexOf(rules, wantDirect)
	vpn := indexOf(rules, "DOMAIN-SUFFIX,example.com,REJECT")
	if direct < 0 || early <= direct || vpn <= early || rules[len(rules)-1] != "MATCH,REJECT" {
		t.Fatalf("priority/default: %v", rules)
	}
	for host, expected := range map[string]string{
		"www.example.com": "Zapret", "skip.example.com": "напрямую",
		"203.0.113.7": "Zapret", "203.0.113.150": "напрямую",
		"both-only.example.net": "BLOCK",
		"2001:db8::1": "Zapret", "paused.example.net": "BLOCK",
		"vpn-only.example.net": "BLOCK", "203.0.114.1": "BLOCK",
		"default.example.net": "BLOCK",
	} {
		if got := ExplainRoute(host); got.Route != expected {
			t.Fatalf("%s: %+v, want %s", host, got, expected)
		}
	}
	if got := ExplainRouteProg("vpn-only.example.net", "app.exe"); got.Route != "BLOCK" {
		t.Fatalf("process selector must not be promoted: %+v", got)
	}
	if got := bucketHostExcludeContent(c); got != "both-only.example.net\nskip.example.com\n" {
		t.Fatalf("host exclusions: %q", got)
	}
	got := tunnelPolicyContent(c, ForeignSnapshot{Endpoints: []string{"192.0.2.7"}}, []string{"192.0.2.8"})
	for _, entry := range []string{"203.0.113.128/25", fakeIPRange, "192.0.2.7", "192.0.2.8"} {
		if !strings.Contains(got, entry+"\n") {
			t.Fatalf("missing protected exclusion %s in %q", entry, got)
		}
	}
	if strings.Contains(got, "203.0.113.0/24\n") || strings.Contains(got, "2001:db8::/32\n") {
		t.Fatalf("VPN exclusions veto the promoted scope: %q", got)
	}
}

func TestVPNZapretScopePriorityConstraints(t *testing.T) {
	c := Config{TrafficMode: TrafficModeVPN}
	c.VPN.Buckets = VPNBuckets{VPN: "example.com", Zapret: "example.com"}
	if got := zapretPriorityRules(c); !slices.Equal(got, []string{"DOMAIN-SUFFIX,example.com,DIRECT"}) {
		t.Fatalf("simple priority: %v", got)
	}
	for name, modify := range map[string]func(*Config){
		"redir-host": func(c *Config) { c.DNSMode = "redir-host" },
		"mixomo": func(c *Config) { c.Mixomo.Enabled = true },
		"direct process": func(c *Config) { c.VPN.Buckets.Direct = "app.exe" },
		"vpn process": func(c *Config) { c.VPN.Buckets.VPN += "\napp.exe" },
		"zapret mode": func(c *Config) { c.TrafficMode = TrafficModeZapret },
		"direct mode": func(c *Config) { c.TrafficMode = TrafficModeDirect },
		"off row": func(c *Config) { c.VPN.BucketsOff.Zapret = "example.com" },
		"empty bucket": func(c *Config) { c.VPN.Buckets.Zapret = "" },
		"process only": func(c *Config) { c.VPN.Buckets.Zapret = "app.exe" },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := c
			modify(&cfg)
			if got := zapretPriorityRules(cfg); len(got) != 0 {
				t.Fatalf("unexpected priority rules: %v", got)
			}
			if d, n := zapretScopeContent(cfg); len(d)+len(n) != 0 {
				t.Fatalf("unexpected scope: %v %v", d, n)
			}
			if !strings.Contains(bucketHostExcludeContent(cfg), "example.com\n") {
				t.Fatal("inactive or unsupported scope removed VPN exclusion")
			}
			if name == "direct process" || name == "vpn process" || name == "redir-host" || name == "mixomo" {
				if err := zapretPolicyConstraint(cfg); err == nil {
					t.Fatal("unsupported policy must still refuse Zapret")
				}
			}
		})
	}
}

func TestVPNZapretScopeFullyExcludedByDirect(t *testing.T) {
	p1312Base(t)
	old := Load()
	t.Cleanup(func() { _ = save(old) })
	c := Config{TrafficMode: TrafficModeVPN, DNSMode: "fake-ip"}
	c.VPN.Buckets = VPNBuckets{VPN: "example.com", Direct: "example.com", Zapret: "example.com"}
	if err := save(c); err != nil {
		t.Fatal(err)
	}
	d, n := zapretScopeContent(c)
	if len(d)+len(n) != 0 {
		t.Fatalf("Direct must remove the whole positive scope: %v %v", d, n)
	}
	want := []string{"AND,((DOMAIN-SUFFIX,example.com),(DOMAIN-SUFFIX,example.com)),DIRECT"}
	if got := zapretPriorityRules(c); !slices.Equal(got, want) {
		t.Fatalf("Direct intersection only: %v", got)
	}
	if got := ExplainRoute("example.com"); got.Route != "напрямую" {
		t.Fatalf("Direct wins the triple overlap: %+v", got)
	}
	if got := bucketHostExcludeContent(c); got != "example.com\n" {
		t.Fatalf("Direct exclusion missing: %q", got)
	}
}
