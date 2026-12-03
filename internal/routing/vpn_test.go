package routing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func goodNode(name string) ParsedNode {
	return ParsedNode{Name: name, Country: CountryOf(name), Proxy: M{
		"name": name, "type": "vless", "server": "h.example.com", "port": 443,
		"uuid": "11111111-2222-3333-4444-555555555555", "tls": true,
	}}
}

func vpnCfg(subs ...VPNSub) Config {
	return Config{VPN: VPNConfig{Enabled: true, Subs: subs}}
}

// Name collisions: duplicate names inside one sub and across subs, a node
// literally named DIRECT, and a Forkozz section named «VPN» — all config
// names must stay unique and the section must not steal the VPN group.
func TestCollectCollisions(t *testing.T) {
	c := vpnCfg(
		VPNSub{ID: "v1", Name: "A", Enabled: true},
		VPNSub{ID: "v2", Name: "B", Enabled: true},
	)
	c.Sections = []Section{{ID: "s1", Name: "VPN", Enabled: true, Mode: "links"}}
	caches := map[string][]ParsedNode{
		"v1": {goodNode("🇳🇱 NL"), goodNode("🇳🇱 NL"), goodNode("DIRECT")},
		"v2": {goodNode("🇳🇱 NL")},
	}
	refs := collectFrom(c, caches)
	seen := map[string]bool{}
	for _, r := range refs {
		if r.Cfg == "" {
			t.Fatalf("good node without cfg name: %+v", r)
		}
		if seen[r.Cfg] {
			t.Fatalf("duplicate cfg name %q", r.Cfg)
		}
		seen[r.Cfg] = true
	}
	if !seen["🇳🇱 NL"] || !seen["🇳🇱 NL (2)"] || !seen["🇳🇱 NL (3)"] || !seen["DIRECT (2)"] {
		t.Fatalf("suffixing wrong: %v", seen)
	}
	names, _ := groupNames(c)
	if names["s1"] == "VPN" {
		t.Fatal("section named VPN must be suffixed, not collide with the VPN group")
	}
	// selection identity survives an update that adds an earlier same-name node
	c.VPN.ActiveSub, c.VPN.ActiveName = "v2", "🇳🇱 NL"
	if activeCfg(c, refs) == "" {
		t.Fatal("active selection lost")
	}
}

// The generated config carries the VPN proxies/groups, bucket rules sit
// between the private ranges and the section rules, and .exe entries
// switch find-process-mode on.
func TestGenerateVPN(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет кэши подписок")
	}
	c := vpnCfg(VPNSub{ID: "v1", Name: "Тест", Enabled: true})
	c.VPN.Buckets = VPNBuckets{
		VPN:    "youtube.com",
		Direct: "example.org",
		Zapret: "rutracker.org\nspotify.exe",
	}
	c.Sections = []Section{{ID: "s1", Name: "Fork", Enabled: true, Mode: "links",
		Links: "vless://11111111-2222-3333-4444-555555555555@example.com:443#X", Domains: "x.com"}}
	if err := saveCache("v1", []ParsedNode{goodNode("🇳🇱 NL"), goodNode("🇩🇪 DE")}); err != nil {
		t.Fatal(err)
	}
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	proxies, _ := m["proxies"].([]M)
	if len(proxies) != 2 { // the 2 VPN nodes; the section uses a file provider
		t.Fatalf("proxies = %d (%v)", len(proxies), proxies)
	}
	groups, _ := m["proxy-groups"].([]M)
	var gnames []string
	for _, g := range groups {
		gnames = append(gnames, g["name"].(string))
	}
	if !strings.Contains(strings.Join(gnames, ","), "VPN · авто") || !contains(gnames, "VPN") {
		t.Fatalf("groups: %v", gnames)
	}
	rules, _ := m["rules"].([]string)
	iv := indexOf(rules, "DOMAIN-SUFFIX,youtube.com,VPN")
	id := indexOf(rules, "DOMAIN-SUFFIX,example.org,DIRECT")
	iz := indexOf(rules, "DOMAIN-SUFFIX,rutracker.org,DIRECT")
	ip := indexOf(rules, "PROCESS-NAME,spotify.exe,DIRECT")
	is := indexOf(rules, "DOMAIN-SUFFIX,x.com,Fork")
	if iv < 0 || id < 0 || iz < 0 || ip < 0 || is < 0 {
		t.Fatalf("bucket rules missing: %v", rules)
	}
	if !(iv < iz && iz < id && id < is) {
		t.Fatalf("bucket order must be VPN > Zapret > Direct > sections: %v", rules)
	}
	if m["find-process-mode"] != "always" {
		t.Fatalf("find-process-mode = %v", m["find-process-mode"])
	}
	if bin := os.Getenv("ZM_MIHOMO"); bin != "" {
		p := filepath.Join(Dir(), "test-vpn.json")
		out, _ := json.MarshalIndent(m, "", " ")
		_ = os.WriteFile(p, out, 0o644)
		res, err := exec.Command(bin, "-t", "-d", Dir(), "-f", p).CombinedOutput()
		if err != nil {
			t.Fatalf("mihomo -t: %v\n%s", err, res)
		}
	}
}

func contains(s []string, v string) bool { return indexOf(s, v) >= 0 }

func indexOf(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

func TestExplainBuckets(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: ExplainRoute читает сохранённый конфиг")
	}
	c := vpnCfg()
	c.Steer.Enabled = true // force mode "generated"
	c.VPN.Buckets = VPNBuckets{VPN: "youtube.com", Zapret: "rutracker.org", Direct: "example.org"}
	mu.Lock()
	_ = save(c)
	mu.Unlock()
	defer func() { // leave no state behind for other tests sharing ZM_BASE
		mu.Lock()
		_ = save(Config{})
		mu.Unlock()
	}()
	if r := ExplainRoute("youtube.com"); r.Route != "VPN" {
		t.Errorf("youtube.com → %q, want VPN (%s)", r.Route, r.Reason)
	}
	if r := ExplainRoute("rutracker.org"); r.Route != "Zapret" {
		t.Errorf("rutracker.org → %q, want Zapret (%s)", r.Route, r.Reason)
	}
	if r := ExplainRoute("example.org"); r.Route != "напрямую" {
		t.Errorf("example.org → %q, want напрямую (%s)", r.Route, r.Reason)
	}
}

func TestValidateBuckets(t *testing.T) {
	clean, warnings := validateBuckets(VPNBuckets{
		VPN: "  youtube.com \nне домен!!\nC:\\Apps\\spotify.exe",
	})
	if len(warnings) != 1 {
		t.Fatalf("warnings = %v", warnings)
	}
	if !strings.Contains(clean.VPN, "youtube.com") || !strings.Contains(clean.VPN, "spotify.exe") {
		t.Fatalf("clean = %q", clean.VPN)
	}
	if strings.Contains(clean.VPN, "не домен") {
		t.Fatalf("invalid line kept: %q", clean.VPN)
	}
}

// Auto-update: a due URL subscription refreshes its cache by itself; a
// broken one keeps the old cache and records the error.
func TestVPNAutoUpdate(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE")
	}
	body := "vless://11111111-2222-3333-4444-555555555555@nl.example.com:443?security=tls#NL-AUTO"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("subscription-userinfo", "upload=10; download=20; total=1000; expire=2000000000")
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "мусор вместо подписки")
	}))
	defer bad.Close()

	mu.Lock()
	c := Load()
	c.VPN = VPNConfig{Enabled: true, AutoUpdate: "6h", Subs: []VPNSub{
		{ID: "v1", Name: "Авто", URL: srv.URL, Enabled: true},
		{ID: "v2", Name: "Битая", URL: bad.URL, Enabled: true},
	}}
	_ = save(c)
	mu.Unlock()
	defer func() {
		mu.Lock()
		_ = save(Config{})
		mu.Unlock()
	}()
	if err := saveCache("v2", []ParsedNode{goodNode("🇩🇪 DE")}); err != nil {
		t.Fatal(err)
	}
	vpnAutoRun(context.Background(), time.Now())
	got := Load()
	s1, s2 := subByID(got, "v1"), subByID(got, "v2")
	if s1 == nil || s1.Nodes != 1 || s1.Total != 1000 {
		t.Fatalf("auto sub after update: %+v", s1)
	}
	if len(loadCache("v1")) != 1 {
		t.Fatal("cache v1 not written")
	}
	if s2 == nil || s2.LastError == "" {
		t.Fatalf("broken sub must carry an error: %+v", s2)
	}
	if len(loadCache("v2")) != 1 {
		t.Fatal("broken sub cache must stay intact")
	}
	if got.VPN.LastAuto == 0 {
		t.Fatal("LastAuto not stamped")
	}
}
