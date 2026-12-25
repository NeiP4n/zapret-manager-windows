package routing

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/zapret"
)

func TestProtectedScopeOverlap(t *testing.T) {
	bk := VPNBuckets{
		VPN:    "vpn.example.com\n203.0.113.0/25",
		Direct: "direct.example.com\n192.0.2.0/25\n2001:db8:1::/48",
		Zapret: "example.com\nvpn.example.com\ndirect.example.com\n203.0.113.0/24\n203.0.113.5\n192.0.2.0/24\n192.0.2.4\n2001:db8::/32\n2001:db8:1::1",
	}
	d, n := scopeDestinations(bk, true)
	if strings.Join(d, ",") != "example.com" || strings.Join(n, ",") != "192.0.2.0/24,2001:db8::/32,203.0.113.0/24" {
		t.Fatalf("positive scope: %v %v", d, n)
	}
	hd, hn := protectedDestSets(bk, true)
	if strings.Join(hd, ",") != "direct.example.com,vpn.example.com" || len(hn) != 3 {
		t.Fatalf("partial overlaps must also be excluded: %v %v", hd, hn)
	}
	// An explicit Zapret assignment wins even with no VPN servers,
	// while Direct destinations must still be excluded from winws.
	c := Config{TrafficMode: TrafficModeVPN, VPN: VPNConfig{Buckets: bk}}
	d, n = zapretScopeContent(c)
	if !slices.Contains(d, "vpn.example.com") || !slices.Contains(n, "203.0.113.5/32") ||
		!slices.Contains(d, "example.com") || slices.Contains(d, "direct.example.com") ||
		slices.Contains(n, "192.0.2.4/32") || slices.Contains(n, "2001:db8:1::1/128") {
		t.Fatalf("incorrect priority scope: %v %v", d, n)
	}
}

func TestPolicyPriorityAndDefault(t *testing.T) {
	p1312Base(t)
	c := vpnCfg(VPNSub{ID: "policy1321", Name: "Test", Enabled: true})
	if err := saveCache("policy1321", []ParsedNode{goodNode("NL")}); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(vpnCachePath("policy1321"))
	defer save(Config{})
	c.VPN.Buckets = VPNBuckets{VPN: "vpn.example.com\n203.0.113.0/25", Direct: "direct.example.com\n192.0.2.0/25", Zapret: "zap.example.com\ndirect.example.com\nvpn.example.com\n192.0.2.0/24\n203.0.113.0/24"}
	for _, dns := range []string{"fake-ip", "redir-host"} {
		c.DNSMode = dns
		for _, mode := range []string{TrafficModeVPN, TrafficModeDirect, TrafficModeZapret} {
			c.TrafficMode = mode
			if err := save(c); err != nil {
				t.Fatal(err)
			}
			m, err := Generate(c)
			if err != nil {
				t.Fatal(err)
			}
			rules := m["rules"].([]string)
			if mode == TrafficModeDirect {
				if len(rules) != 1 || rules[0] != "MATCH,DIRECT" {
					t.Fatalf("Direct mode must override all buckets: %v", rules)
				}
				if c.mode() != "off" {
					t.Fatal("Direct mode must suppress mihomo")
				}
				if d, n := zapretScopeContent(c); len(d)+len(n) != 0 {
					t.Fatalf("Direct mode has nonempty Zapret scope: %v %v", d, n)
				}
				for _, host := range []string{"vpn.example.com", "direct.example.com", "zap.example.com", "other.example.com", "203.0.113.5", "192.0.2.5", "192.0.2.200"} {
					if r := ExplainRoute(host); r.Route != "напрямую" {
						t.Fatalf("Direct override: %s: %+v", host, r)
					}
				}
				continue
			}
			v, d, z := indexOf(rules, "DOMAIN-SUFFIX,vpn.example.com,VPN"), indexOf(rules, "DOMAIN-SUFFIX,direct.example.com,DIRECT"), indexOf(rules, "DOMAIN-SUFFIX,zap.example.com,DIRECT")
			if v < 0 || d < 0 || z < 0 {
				t.Fatalf("missing bucket rule: %v", rules)
			}
			if dns == "fake-ip" {
				if !(d < v && z < v) {
					t.Fatalf("Zapret destinations must precede VPN: %v", rules)
				}
			} else if !(v < d && d < z) {
				t.Fatalf("unsupported redir-host must retain protected priority: %v", rules)
			}
			want, defaultRoute := "MATCH,DIRECT", "напрямую"
			if mode == TrafficModeVPN {
				want, defaultRoute = "MATCH,VPN", "VPN"
			} else if mode == TrafficModeZapret {
				defaultRoute = "Zapret"
			}
			if rules[len(rules)-1] != want {
				t.Fatalf("mode %s: %v", mode, rules)
			}
			expectedRoutes := map[string]string{
				"vpn.example.com": "VPN", "direct.example.com": "напрямую",
				"zap.example.com": "Zapret", "other.example.com": defaultRoute,
				"203.0.113.5": "VPN", "192.0.2.5": "напрямую", "192.0.2.200": "Zapret",
			}
			if dns == "fake-ip" {
				expectedRoutes["vpn.example.com"] = "Zapret"
				expectedRoutes["203.0.113.5"] = "Zapret"
			}
			for host, expected := range expectedRoutes {
				if r := ExplainRoute(host); r.Route != expected {
					t.Fatalf("%s/%s/%s: %v, want %s", dns, mode, host, r, expected)
				}
			}
		}
	}
}

func TestPolicyWriteFailure(t *testing.T) {
	p := filepath.Join(t.TempDir(), "scope")
	if err := os.Mkdir(p, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := writeScopeFile(p, "example.com\n"); err == nil {
		t.Fatal("directory must not masquerade as an unchanged scope file")
	}
	// A regular file where the parent directory should be also
	// fails the atomic write (unique temp names made the old
	// fixed .zmtmp block ineffective).
	p = filepath.Join(t.TempDir(), "blocker", "scope")
	if err := os.WriteFile(filepath.Dir(p), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := writeScopeFile(p, "example.com\n"); err == nil {
		t.Fatal("write error must propagate")
	}
}

// A genuine atomic write failure must preserve the prior scope bytes and
// report a write error. On POSIX, the directory (not the file mode)
// controls rename; no real policy path is used by this test.
func TestPolicyWriteFailurePreservesExistingBytes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "scope.txt")
	const stale = "old.example.com\n"
	if err := os.WriteFile(path, []byte(stale), 0644); err != nil {
		t.Fatal(err)
	}
	blocked, mode, restore := path, os.FileMode(0444), os.FileMode(0644)
	if runtime.GOOS != "windows" {
		blocked, mode, restore = dir, 0555, 0700
	}
	if err := os.Chmod(blocked, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if e := os.Chmod(blocked, restore); e != nil {
			t.Error(e)
		}
	})
	changed, err := writeScopeFile(path, "new.example.com\n")
	if changed || err == nil || !strings.Contains(err.Error(), "записать файл политики") {
		t.Fatalf("fixture must produce a genuine scope write failure: changed=%v err=%v", changed, err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != stale {
		t.Fatalf("failed scope write changed existing bytes: %q, %v", got, err)
	}
}

func TestProtectedExclusionFiles(t *testing.T) {
	p1312Base(t)
	defer os.Remove(zapret.VPNHostlistExcludePath())
	defer os.Remove(zapret.ForeignExcludePath())
	c := Config{TrafficMode: TrafficModeDirect}
	c.VPN.Buckets.Direct = "child.example.com\n192.0.2.0/25"
	if _, err := writeBucketHostExclude(c); err != nil {
		t.Fatal(err)
	}
	if _, err := writeTunnelExcludeChecked(c, ForeignSnapshot{}); err != nil {
		t.Fatal(err)
	}
	h, err := os.ReadFile(zapret.VPNHostlistExcludePath())
	if err != nil || string(h) != "child.example.com\n" {
		t.Fatalf("host exclude: %q %v", h, err)
	}
	i, err := os.ReadFile(zapret.ForeignExcludePath())
	if err != nil || !strings.Contains(string(i), "192.0.2.0/25\n") || !strings.Contains(string(i), fakeIPRange+"\n") {
		t.Fatalf("ip exclude: %q %v", i, err)
	}
}

func TestProcessAndRedirHostPolicyRefusal(t *testing.T) {
	c := Config{TrafficMode: TrafficModeVPN}
	c.VPN.Buckets.Direct = "app.exe"
	if err := zapretPolicyConstraint(c); err == nil || !strings.Contains(err.Error(), "PROCESS-NAME") {
		t.Fatalf("process exclusion must fail closed: %v", err)
	}
	c.VPN.Buckets.Direct = ""
	c.Sections = []Section{{Enabled: true}}
	c.DNSMode = "redir-host"
	if err := zapretPolicyConstraint(c); err == nil || !strings.Contains(err.Error(), "redir-host") {
		t.Fatalf("redir-host with TUN must fail closed: %v", err)
	}
	c.DNSMode = "fake-ip"
	if err := zapretPolicyConstraint(c); err != nil {
		t.Fatal(err)
	}
}

func TestProtectedProcessDescription(t *testing.T) {
	c := Config{TrafficMode: TrafficModeVPN}
	c.VPN.Buckets.Direct = "example.com\napp.exe"
	c.VPN.Buckets.VPN = "game.exe"
	err := zapretPolicyConstraint(c)
	if err == nil || !strings.Contains(err.Error(), "app.exe") || !strings.Contains(err.Error(), "game.exe") || !strings.Contains(err.Error(), "Напрямую") || !strings.Contains(err.Error(), "Через VPN") {
		t.Fatalf("expected actionable process names and lists, got %v", err)
	}
}

func TestManagedVPNProcessKeepsZapretPolicy(t *testing.T) {
	c := Config{TrafficMode: TrafficModeVPN, DNSMode: "fake-ip"}
	c.VPN.Enabled = true
	c.VPN.Buckets = VPNBuckets{VPN: "game.exe", Zapret: "example.com"}
	if err := zapretPolicyConstraint(c); err != nil {
		t.Fatalf("managed VPN process rule should be accepted: %v", err)
	}
	domains, _ := zapretScopeContent(c)
	if !slices.Contains(domains, "example.com") {
		t.Fatalf("missing Zapret scope: %v", domains)
	}
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	if m["find-process-mode"] != "always" {
		t.Fatalf("process lookup disabled: %v", m["find-process-mode"])
	}
	rules := m["rules"].([]string)
	if !slices.Contains(rules, "PROCESS-NAME,game.exe,REJECT") && !slices.Contains(rules, "PROCESS-NAME,game.exe,"+vpnGroup) {
		t.Fatalf("missing protected process rule: %v", rules)
	}
	c.DNSMode = "redir-host"
	if zapretPolicyConstraint(c) == nil {
		t.Fatal("redir-host must remain guarded")
	}
	c.DNSMode = "fake-ip"
	c.VPN.Buckets.Direct = "other.exe"
	if zapretPolicyConstraint(c) == nil {
		t.Fatal("direct process cannot be protected by address-only winws")
	}
}

func TestUnavailableVPNSelectorsRejectOutsideZapretScope(t *testing.T) {
	p1312Base(t)
	old := Load()
	t.Cleanup(func() { _ = save(old) })
	const id = "policy-protected-vpn"
	t.Cleanup(func() { _ = os.Remove(vpnCachePath(id)) })
	for _, enabled := range []bool{false, true} {
		for _, haveNode := range []bool{false, true} {
			c := vpnCfg(VPNSub{ID: id, Name: "fixture", Enabled: true})
			c.VPN.Enabled = enabled
			c.TrafficMode = TrafficModeVPN
			c.VPN.Buckets = VPNBuckets{
				VPN:    "protected.example.com\nvpn-only.example.net\n203.0.113.0/25",
				Direct: "direct.example.com\nprotected.example.com",
				Zapret: "zap.example.com\nprotected.example.com\n203.0.113.7",
			}
			var nodes []ParsedNode
			if haveNode {
				nodes = []ParsedNode{goodNode("DIRECT")}
			}
			if err := saveCache(id, nodes); err != nil {
				t.Fatal(err)
			}
			if err := save(c); err != nil {
				t.Fatal(err)
			}
			m, err := Generate(c)
			if err != nil {
				t.Fatal(err)
			}
			target, route := "REJECT", "BLOCK"
			if enabled && haveNode {
				target, route = "VPN", "VPN"
			}
			rules := m["rules"].([]string)
			if rules[len(rules)-1] != "MATCH,"+target {
				t.Fatalf("enabled=%v nodes=%v default: %v", enabled, haveNode, rules)
			}
			v := indexOf(rules, "DOMAIN-SUFFIX,protected.example.com,"+target)
			d := indexOf(rules, "DOMAIN-SUFFIX,direct.example.com,DIRECT")
			z := indexOf(rules, "DOMAIN-SUFFIX,zap.example.com,DIRECT")
			ip := indexOf(rules, "IP-CIDR,203.0.113.0/25,"+target+",no-resolve")
			if v < 0 || ip < 0 || d < 0 || z < 0 || !(z < v && v < d) {
				t.Fatalf("wrong priority: %v", rules)
			}
			early := indexOf(rules, "IP-CIDR,203.0.113.7/32,DIRECT,no-resolve")
			if early < 0 || early >= ip {
				t.Fatalf("explicit Zapret address did not precede VPN: %v", rules)
			}
			if groups, ok := m["proxy-groups"].([]M); ok {
				for _, g := range groups {
					if g["name"] == vpnGroup || g["name"] == vpnAutoGroup {
						if contains(g["proxies"].([]string), "DIRECT") {
							t.Fatalf("protected selector admits DIRECT: %v", g)
						}
					}
				}
			}
			for host, want := range map[string]string{
				"protected.example.com": "напрямую", "203.0.113.7": "Zapret",
				"vpn-only.example.net": route, "203.0.113.8": route,
				"default.example.com": route, "direct.example.com": "напрямую", "zap.example.com": "Zapret",
			} {
				if r := ExplainRoute(host); r.Route != want {
					t.Fatalf("enabled=%v nodes=%v host=%s: %+v, want %s", enabled, haveNode, host, r, want)
				}
			}
			domains, ips := zapretScopeContent(c)
			if strings.Join(domains, ",") != "zap.example.com" || strings.Join(ips, ",") != "203.0.113.7/32" {
				t.Fatalf("incorrect explicit priority scope: %v %v", domains, ips)
			}
			if c.mode() != "generated" {
				t.Fatal("unavailable VPN must not remove the REJECT policy from generation")
			}
		}
	}
}

func TestProtectedSelectorRefusesDirectControlRequest(t *testing.T) {
	// No network request is necessary or allowed for this negative case.
	for _, node := range []string{"DIRECT", "direct"} {
		if err := Select(vpnGroup, node); err == nil || !strings.Contains(err.Error(), "запрещён") {
			t.Fatalf("unsafe selector request was not refused: %v", err)
		}
	}
}
