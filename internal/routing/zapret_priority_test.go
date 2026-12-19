package routing

import (
	"net/netip"
	"slices"
	"strings"
	"testing"
)

func TestZapretExplicitPriorityAcrossManagedModes(t *testing.T) {
	p1312Base(t)
	old := Load()
	t.Cleanup(func() { _ = save(old) })
	for _, mode := range []string{TrafficModeVPN, TrafficModeZapret, ""} {
		c := Config{TrafficMode: mode, DNSMode: "fake-ip"}
		c.VPN.Buckets = VPNBuckets{
			VPN:    "example.com\n203.0.113.0/24\n2001:db8::/32\nvpn-only.example.net\nshared.example.net\npaused.example.net",
			Direct: "skip.zap.example.com\n203.0.113.16/28\nshared.example.net",
			Zapret: "zap.example.com\n203.0.113.0/26\n2001:db8:1::/48\napp.exe\npaused.example.net\nskip.zap.example.com",
		}
		c.VPN.BucketsOff.Zapret = "paused.example.net"
		if err := save(c); err != nil {
			t.Fatal(err)
		}
		d, n := zapretScopeContent(c)
		if !slices.Equal(d, []string{"zap.example.com"}) || !slices.Equal(n, []string{"2001:db8:1::/48", "203.0.113.0/26"}) {
			t.Fatalf("%s scope: %v %v", mode, d, n)
		}
		m, err := Generate(c)
		if err != nil {
			t.Fatal(err)
		}
		rules := m["rules"].([]string)
		for _, pair := range [][2]string{
			{"DOMAIN-SUFFIX,zap.example.com,DIRECT", "DOMAIN-SUFFIX,example.com,REJECT"},
			{"IP-CIDR,203.0.113.0/26,DIRECT,no-resolve", "IP-CIDR,203.0.113.0/24,REJECT,no-resolve"},
			{"IP-CIDR6,2001:db8:1::/48,DIRECT,no-resolve", "IP-CIDR6,2001:db8::/32,REJECT,no-resolve"},
			{"DOMAIN-SUFFIX,shared.example.net,REJECT", "DOMAIN-SUFFIX,shared.example.net,DIRECT"},
			{"DOMAIN-SUFFIX,vpn-only.example.net,REJECT", "PROCESS-NAME,app.exe,DIRECT"},
		} {
			a, b := indexOf(rules, pair[0]), indexOf(rules, pair[1])
			if a < 0 || b < 0 || a >= b {
				t.Fatalf("%s order %v: %v", mode, pair, rules)
			}
		}
		if indexOf(rules, "DOMAIN-SUFFIX,paused.example.net,DIRECT") >= 0 {
			t.Fatalf("disabled entry was promoted: %v", rules)
		}
		wantDefault := "MATCH,DIRECT"
		if mode == TrafficModeVPN {
			wantDefault = "MATCH,REJECT"
		}
		if rules[len(rules)-1] != wantDefault {
			t.Fatalf("%s default: %v", mode, rules)
		}
		for host, expected := range map[string]string{
			"www.zap.example.com": "Zapret", "skip.zap.example.com": "напрямую",
			"sibling.example.com": "BLOCK", "203.0.113.7": "Zapret",
			"203.0.113.20": "напрямую", "203.0.113.150": "BLOCK",
			"2001:db8:1::1": "Zapret", "2001:db8:2::1": "BLOCK",
			"paused.example.net": "BLOCK", "vpn-only.example.net": "BLOCK",
			"shared.example.net": "BLOCK",
		} {
			if got := ExplainRoute(host); got.Route != expected {
				t.Fatalf("%s %s: %+v, want %s", mode, host, got, expected)
			}
		}
		if got := ExplainRouteProg("vpn-only.example.net", "app.exe"); got.Route != "BLOCK" {
			t.Fatalf("process selector must not be promoted: %+v", got)
		}
		hostExclude := bucketHostExcludeContent(c)
		if want := "paused.example.net\nshared.example.net\nskip.zap.example.com\nvpn-only.example.net\n"; hostExclude != want {
			t.Fatalf("host exclusions: %q, want %q", hostExclude, want)
		}
		ipExclude := tunnelPolicyContent(c, ForeignSnapshot{Endpoints: []string{"192.0.2.7"}}, []string{"192.0.2.8"})
		for _, entry := range []string{fakeIPRange, "192.0.2.7", "192.0.2.8", "203.0.113.16/28", "203.0.113.64/26", "203.0.113.128/25"} {
			if !strings.Contains(ipExclude, entry+"\n") {
				t.Fatalf("missing protected exclusion %s in %q", entry, ipExclude)
			}
		}
		for _, entry := range strings.Fields(ipExclude) {
			if p, err := netip.ParsePrefix(entry); err == nil {
				for _, ip := range []string{"203.0.113.7", "2001:db8:1::1"} {
					if p.Contains(netip.MustParseAddr(ip)) {
						t.Fatalf("VPN exclusion still vetoes Zapret %s: %s", ip, p)
					}
				}
			}
		}
	}
}

func TestZapretPriorityRespectsUnsupportedPolicies(t *testing.T) {
	c := Config{TrafficMode: TrafficModeVPN}
	c.VPN.Buckets = VPNBuckets{VPN: "example.com", Zapret: "example.com"}
	if !prioritizeZapretBucket(c) || bucketHostExcludeContent(c) != "" {
		t.Fatal("supported overlap should be promoted and removed from VPN exclusions")
	}
	for name, modify := range map[string]func(*Config){
		"redir-host":     func(c *Config) { c.DNSMode = "redir-host" },
		"mixomo":         func(c *Config) { c.Mixomo.Enabled = true },
		"direct process": func(c *Config) { c.VPN.Buckets.Direct = "app.exe" },
		"vpn process":    func(c *Config) { c.VPN.Buckets.VPN += "\napp.exe" },
		"direct mode":    func(c *Config) { c.TrafficMode = TrafficModeDirect },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := c
			modify(&cfg)
			if prioritizeZapretBucket(cfg) || bucketHostExcludeContent(cfg) != "example.com\n" {
				t.Fatalf("unsupported policy dropped VPN exclusion")
			}
			if d, n := zapretScopeContent(cfg); len(d)+len(n) != 0 {
				t.Fatalf("unexpected scope: %v %v", d, n)
			}
		})
	}
}

func TestVPNZapretScopePriorityRules(t *testing.T) {
	p1312Base(t)
	old := Load()
	t.Cleanup(func() { _ = save(old) })
	c := Config{TrafficMode: TrafficModeVPN, DNSMode: "fake-ip"}
	c.VPN.Buckets = VPNBuckets{
		VPN:    "example.com\n203.0.113.0/24\n2001:db8::/32\nvpn-only.example.net\n203.0.114.0/24\nboth-only.example.net",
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
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	rules := m["rules"].([]string)
	vpn := indexOf(rules, "DOMAIN-SUFFIX,example.com,REJECT")
	for _, rule := range []string{"DOMAIN-SUFFIX,example.com,DIRECT", "DOMAIN-SUFFIX,skip.example.com,DIRECT", "IP-CIDR,203.0.113.0/24,DIRECT,no-resolve", "IP-CIDR6,2001:db8::/32,DIRECT,no-resolve"} {
		if early := indexOf(rules, rule); early < 0 || vpn < 0 || early >= vpn {
			t.Fatalf("priority rule %s: %v", rule, rules)
		}
	}
	if rules[len(rules)-1] != "MATCH,REJECT" {
		t.Fatalf("default: %v", rules)
	}
	for host, expected := range map[string]string{
		"www.example.com": "Zapret", "skip.example.com": "напрямую",
		"203.0.113.7": "Zapret", "203.0.113.150": "напрямую",
		"both-only.example.net": "BLOCK",
		"2001:db8::1":           "Zapret", "paused.example.net": "BLOCK",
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
	if got := bucketHostExcludeContent(c); got != "both-only.example.net\nskip.example.com\nvpn-only.example.net\n" {
		t.Fatalf("host exclusions: %q", got)
	}
	got := tunnelPolicyContent(c, ForeignSnapshot{Endpoints: []string{"192.0.2.7"}}, []string{"192.0.2.8"})
	for _, entry := range []string{"203.0.113.128/25", "203.0.114.0/24", fakeIPRange, "192.0.2.7", "192.0.2.8"} {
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
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	rules := m["rules"].([]string)
	if d, v := indexOf(rules, "DOMAIN-SUFFIX,example.com,DIRECT"), indexOf(rules, "DOMAIN-SUFFIX,example.com,REJECT"); d < 0 || v < 0 || d >= v {
		t.Fatalf("simple priority: %v", rules)
	}
	for name, modify := range map[string]func(*Config){
		"redir-host":     func(c *Config) { c.DNSMode = "redir-host" },
		"mixomo":         func(c *Config) { c.Mixomo.Enabled = true },
		"direct process": func(c *Config) { c.VPN.Buckets.Direct = "app.exe" },
		"vpn process":    func(c *Config) { c.VPN.Buckets.VPN += "\napp.exe" },
		"direct mode":    func(c *Config) { c.TrafficMode = TrafficModeDirect },
		"off row":        func(c *Config) { c.VPN.BucketsOff.Zapret = "example.com" },
		"empty bucket":   func(c *Config) { c.VPN.Buckets.Zapret = "" },
		"process only":   func(c *Config) { c.VPN.Buckets.Zapret = "app.exe" },
	} {
		t.Run(name, func(t *testing.T) {
			cfg := c
			modify(&cfg)
			m, err := Generate(cfg)
			if err != nil {
				t.Fatal(err)
			}
			rules := m["rules"].([]string)
			d, v := indexOf(rules, "DOMAIN-SUFFIX,example.com,DIRECT"), indexOf(rules, "DOMAIN-SUFFIX,example.com,REJECT")
			if d >= 0 && v >= 0 && d < v {
				t.Fatalf("unexpected priority rules: %v", rules)
			}
			if d, n := zapretScopeContent(cfg); len(d)+len(n) != 0 {
				t.Fatalf("unexpected scope: %v %v", d, n)
			}
			if !strings.Contains(bucketHostExcludeContent(cfg), "example.com\n") {
				t.Fatal("inactive or unsupported scope removed VPN exclusion")
			}
			if name == "direct process" || name == "redir-host" || name == "mixomo" {
				if err := zapretPolicyConstraint(cfg); err == nil {
					t.Fatal("unsupported policy must still refuse Zapret")
				}
			}
			if name == "vpn process" {
				if err := zapretPolicyConstraint(cfg); err != nil {
					t.Fatal(err)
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
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	rules := m["rules"].([]string)
	if d, v := indexOf(rules, "DOMAIN-SUFFIX,example.com,DIRECT"), indexOf(rules, "DOMAIN-SUFFIX,example.com,REJECT"); d < 0 || v < 0 || d >= v {
		t.Fatalf("Direct intersection only: %v", rules)
	}
	if got := ExplainRoute("example.com"); got.Route != "напрямую" {
		t.Fatalf("Direct wins the triple overlap: %+v", got)
	}
	if got := bucketHostExcludeContent(c); got != "example.com\n" {
		t.Fatalf("Direct exclusion missing: %q", got)
	}
}
