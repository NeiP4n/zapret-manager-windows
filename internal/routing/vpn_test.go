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
	// No subscription nodes: the VPN group does not exist and Generate
	// emits no rule for the VPN bucket — the mirror must say exactly
	// that (Р-7), not promise "VPN".
	if r := ExplainRoute("youtube.com"); r.Route != "напрямую" || !strings.Contains(r.Reason, "серверов нет") {
		t.Errorf("youtube.com без серверов → %q (%s), want напрямую + «серверов нет»", r.Route, r.Reason)
	}
	// With a live node the same bucket line routes to VPN.
	c.VPN.Subs = []VPNSub{{ID: "vx", Name: "X", Enabled: true}}
	mu.Lock()
	_ = save(c)
	mu.Unlock()
	if err := saveCache("vx", []ParsedNode{goodNode("NL")}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(vpnCachePath("vx")) }()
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

// The user's live case (1.3.1): the subscription downloaded fine — its
// card counts 75 servers — but the master VPN switch was never turned
// on, and the Servers section answered «Серверов пока нет». The list is
// built by the same collector that feeds config generation, and that
// collector returned nothing while VPN was off. The servers must be
// listed and selectable from the subscription data regardless of the
// switch; the generated config must stay free of them while off.
func TestVPNStatusShowsNodesWhileOff(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет кэши подписок и конфиг")
	}
	var nodes []ParsedNode
	for i := 0; i < 30; i++ {
		nodes = append(nodes, goodNode(fmt.Sprintf("🇩🇪 Франкфурт %02d", i)))
	}
	for i := 0; i < 20; i++ {
		nodes = append(nodes, goodNode(fmt.Sprintf("🇳🇱 Амстердам %02d", i)))
	}
	for i := 0; i < 24; i++ {
		nodes = append(nodes, goodNode(fmt.Sprintf("🇫🇮 Хельсинки %02d", i)))
	}
	nodes = append(nodes, ParsedNode{Name: "⚠ битая", Bad: "неподдерживаемый протокол"})
	if len(nodes) != 75 {
		t.Fatalf("fixture = %d nodes, want 75", len(nodes))
	}
	mu.Lock()
	c := Load()
	c.VPN = VPNConfig{Enabled: false, Subs: []VPNSub{
		{ID: "u1", Name: "Провайдер", Enabled: true, Nodes: 74, Skipped: 1},
	}}
	_ = save(c)
	mu.Unlock()
	defer func() {
		mu.Lock()
		_ = save(Config{})
		mu.Unlock()
	}()
	if err := saveCache("u1", nodes); err != nil {
		t.Fatal(err)
	}

	st := VPNStatus()
	if len(st.Nodes) != 75 {
		t.Fatalf("VPN выключен: статус отдал %d серверов, подписка содержит 75", len(st.Nodes))
	}
	good := 0
	var someCfg string
	for _, n := range st.Nodes {
		if n.Bad == "" {
			good++
			if someCfg == "" {
				someCfg = n.Cfg
			}
		}
	}
	if good != 74 || someCfg == "" {
		t.Fatalf("рабочих серверов %d, cfg-имя %q", good, someCfg)
	}

	// the choice is accepted and stored while the switch is off
	if err := VPNSelect(someCfg); err != nil {
		t.Fatalf("выбор сервера при выключенном VPN: %v", err)
	}
	got := Load()
	if got.VPN.ActiveSub != "u1" || got.VPN.ActiveName == "" {
		t.Fatalf("выбор не сохранился: %+v", got.VPN)
	}
	st = VPNStatus()
	activeSeen := false
	for _, n := range st.Nodes {
		if n.Active {
			activeSeen = true
		}
	}
	if !activeSeen {
		t.Fatal("выбранный сервер не помечен активным в статусе")
	}

	// generation stays clean while off: no VPN proxies, no VPN group
	m, err := Generate(Load())
	if err != nil {
		t.Fatal(err)
	}
	if px, _ := m["proxies"].([]M); len(px) != 0 {
		t.Fatalf("при выключенном VPN в конфиг попало %d прокси", len(px))
	}
	groups, _ := m["proxy-groups"].([]M)
	for _, g := range groups {
		if g["name"] == "VPN" || g["name"] == "VPN · авто" {
			t.Fatalf("при выключенном VPN в конфиге группа %v", g["name"])
		}
	}

	// regression: with the switch on the same data reaches the config
	mu.Lock()
	c = Load()
	c.VPN.Enabled = true
	_ = save(c)
	mu.Unlock()
	m, err = Generate(Load())
	if err != nil {
		t.Fatal(err)
	}
	if px, _ := m["proxies"].([]M); len(px) != 74 {
		t.Fatalf("при включённом VPN в конфиге %d прокси, want 74", len(px))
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

// Bughunt 1.3.9/1: a subscription the user deletes in the panel WHILE
// the auto-update is downloading it must stay deleted. The old code
// saved the snapshot taken before the downloads and resurrected it.
func TestVPNAutoRunKeepsPanelEdits(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE")
	}
	body := "vless://11111111-2222-3333-4444-555555555555@nl.example.com:443?security=tls#NL-KEEP"
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, body)
	}))
	defer good.Close()
	// The second subscription's download deletes it from the stored
	// config mid-run — exactly what the user's panel click does.
	deleting := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		c := Load()
		kept := c.VPN.Subs[:0]
		for _, s := range c.VPN.Subs {
			if s.ID != "v2" {
				kept = append(kept, s)
			}
		}
		c.VPN.Subs = kept
		_ = save(c)
		mu.Unlock()
		fmt.Fprint(w, body)
	}))
	defer deleting.Close()
	mu.Lock()
	c := Load()
	c.VPN = VPNConfig{Enabled: true, AutoUpdate: "6h", Subs: []VPNSub{
		{ID: "v1", Name: "Первая", URL: good.URL, Enabled: true},
		{ID: "v2", Name: "Удаляемая", URL: deleting.URL, Enabled: true},
	}}
	_ = save(c)
	mu.Unlock()
	defer func() {
		mu.Lock()
		_ = save(Config{})
		mu.Unlock()
	}()
	vpnAutoRun(context.Background(), time.Now())
	got := Load()
	if subByID(got, "v2") != nil {
		t.Fatal("deleted subscription resurrected by the auto-update")
	}
	if s1 := subByID(got, "v1"); s1 == nil || s1.Nodes != 1 {
		t.Fatalf("surviving subscription not updated: %+v", s1)
	}
}

// Bughunt 1.3.9/2: when EVERY download fails, the next attempt is in
// ~15 minutes, not after the full 6/12/24 h interval.
func TestVPNAutoRunLastAutoOnTotalFailure(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE")
	}
	drop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			return
		}
		if conn, _, err := hj.Hijack(); err == nil {
			conn.Close()
		}
	}))
	defer drop.Close()
	mu.Lock()
	c := Load()
	c.VPN = VPNConfig{Enabled: true, AutoUpdate: "6h", Subs: []VPNSub{
		{ID: "v1", Name: "Мёртвая", URL: drop.URL, Enabled: true},
	}}
	_ = save(c)
	mu.Unlock()
	defer func() {
		mu.Lock()
		_ = save(Config{})
		mu.Unlock()
	}()
	now := time.Now()
	vpnAutoRun(context.Background(), now)
	got := Load()
	want := now.Add(15*time.Minute - 6*time.Hour).Unix()
	if diff := got.VPN.LastAuto - want; diff < -120 || diff > 120 {
		t.Fatalf("LastAuto = %d, want ≈%d (retry in 15 min, not in 6 h)", got.VPN.LastAuto, want)
	}
}

// Traffic mode (1.3.9): "vpn" turns the fallthrough into MATCH,VPN —
// but only while the VPN group really exists; without servers the
// mode degrades to DIRECT instead of dangling.
func TestGenerateTrafficMode(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет кэши подписок")
	}
	c := vpnCfg(VPNSub{ID: "v139", Name: "Тест", Enabled: true})
	c.TrafficMode = TrafficModeVPN
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	rules, _ := m["rules"].([]string)
	if rules[len(rules)-1] != "MATCH,DIRECT" {
		t.Fatalf("no servers: last rule = %q, want MATCH,DIRECT", rules[len(rules)-1])
	}
	if err := saveCache("v139", []ParsedNode{goodNode("🇳🇱 NL")}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(vpnCachePath("v139")) }()
	m, err = Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	rules, _ = m["rules"].([]string)
	if rules[len(rules)-1] != "MATCH,VPN" {
		t.Fatalf("with servers: last rule = %q, want MATCH,VPN", rules[len(rules)-1])
	}
	c.TrafficMode = TrafficModeZapret
	m, err = Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	rules, _ = m["rules"].([]string)
	if rules[len(rules)-1] != "MATCH,DIRECT" {
		t.Fatalf("zapret mode: last rule = %q, want MATCH,DIRECT (winws works outside mihomo)", rules[len(rules)-1])
	}
}

// Traffic mode (1.3.9): the explainer mirrors the mode, and the
// "vpn" mode refuses to arm without a working VPN behind it.
func TestExplainTrafficMode(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE")
	}
	c := vpnCfg(VPNSub{ID: "v139", Name: "Тест", Enabled: true})
	c.TrafficMode = TrafficModeVPN
	mu.Lock()
	_ = save(c)
	mu.Unlock()
	defer func() {
		mu.Lock()
		_ = save(Config{})
		mu.Unlock()
	}()
	if err := saveCache("v139", []ParsedNode{goodNode("🇳🇱 NL")}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(vpnCachePath("v139")) }()
	if r := ExplainRoute("unknown-site.example"); r.Route != "VPN" {
		t.Errorf("mode vpn: %q (%s), want VPN", r.Route, r.Reason)
	}
	c.TrafficMode = TrafficModeZapret
	mu.Lock()
	_ = save(c)
	mu.Unlock()
	if r := ExplainRoute("unknown-site.example"); r.Route != "Zapret" {
		t.Errorf("mode zapret: %q (%s), want Zapret", r.Route, r.Reason)
	}
	// Zapret-only setup: routing itself is off, the mode still shows.
	mu.Lock()
	_ = save(Config{TrafficMode: TrafficModeZapret})
	mu.Unlock()
	if r := ExplainRoute("unknown-site.example"); r.Route != "Zapret" {
		t.Errorf("mode zapret, routing off: %q (%s), want Zapret", r.Route, r.Reason)
	}
	if err := CheckTrafficMode(TrafficModeVPN); err == nil {
		t.Error("CheckTrafficMode(vpn) with VPN off must fail")
	}
	if err := CheckTrafficMode("bogus"); err == nil {
		t.Error("CheckTrafficMode(bogus) must fail")
	}
}
