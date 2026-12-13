package routing

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/zapret"
)

func TestProtectedScopeOverlap(t *testing.T) {
	bk := VPNBuckets{
		VPN: "vpn.example.com\n203.0.113.0/25",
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
	d, n = scopeDestinations(bk, false)
	if !slices.Contains(d, "vpn.example.com") || !slices.Contains(n, "203.0.113.5/32") {
		t.Fatalf("inactive VPN claims nothing: %v %v", d, n)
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
			v, d, z := indexOf(rules, "DOMAIN-SUFFIX,vpn.example.com,VPN"), indexOf(rules, "DOMAIN-SUFFIX,direct.example.com,DIRECT"), indexOf(rules, "DOMAIN-SUFFIX,zap.example.com,DIRECT")
			if v < 0 || !(v < d && d < z) {
				t.Fatalf("wrong priority: %v", rules)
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
			for host, expected := range map[string]string{
				"vpn.example.com": "VPN", "direct.example.com": "напрямую",
				"zap.example.com": "Zapret", "other.example.com": defaultRoute,
				"203.0.113.5": "VPN", "192.0.2.5": "напрямую", "192.0.2.200": "Zapret",
			} {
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
	p = filepath.Join(t.TempDir(), "scope")
	if err := os.Mkdir(p+".zmtmp", 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := writeScopeFile(p, "example.com\n"); err == nil {
		t.Fatal("write error must propagate")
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
	c := Config{TrafficMode: TrafficModeDirect}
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
