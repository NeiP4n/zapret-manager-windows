package routing

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/awg"
	"github.com/zapretmanager/zmwin/internal/osx"
)

// ---------------- snapshot builder (pure, Р-2/Р-3/Р-8) ----------------

func TestBuildSnapshotCatalog(t *testing.T) {
	in := detectInputs{
		Procs: map[string]osx.AppProc{
			"clash-verge.exe": {Path: `C:\Program Files\Clash Verge\clash-verge.exe`, PIDs: []int{10}},
			"notepad.exe":     {Path: `C:\Windows\notepad.exe`, PIDs: []int{11}},
		},
		EndpointsOf: func(pids []int) []string {
			if len(pids) == 1 && pids[0] == 10 {
				return []string{"203.0.113.5", "10.0.0.1", "198.18.0.7", "192.168.1.1"}
			}
			return nil
		},
	}
	s := buildSnapshot(in, time.Unix(100, 0))
	if len(s.Exes) != 1 || s.Exes[0] != "clash-verge.exe" {
		t.Fatalf("exes = %v", s.Exes)
	}
	if len(s.Names) != 1 || s.Names[0] != "Clash Verge" {
		t.Fatalf("names = %v", s.Names)
	}
	// private + fake-ip ranges are dropped; only the public server stays
	if len(s.Endpoints) != 1 || s.Endpoints[0] != "203.0.113.5" {
		t.Fatalf("endpoints = %v", s.Endpoints)
	}
	if s.ForeignTUN {
		t.Fatal("no tunnel adapter/service in input — ForeignTUN must be false")
	}
}

func TestBuildSnapshotOwnAWGExcluded(t *testing.T) {
	own := awg.Tunnel{Name: "home", Running: true}
	in := detectInputs{
		Procs: map[string]osx.AppProc{
			"amneziawg.exe": {PIDs: []int{20}}, // own tunnel's engine
			"wireguard.exe": {PIDs: []int{21}}, // own tunnel present → not foreign (Р-2)
		},
		Services:   []string{"AmneziaWGTunnel$home", "WireGuardTunnel$work"},
		SvcRunning: map[string]bool{"AmneziaWGTunnel$home": true, "WireGuardTunnel$work": true},
		OwnTunnels: []awg.Tunnel{own},
		EndpointsOf: func([]int) []string {
			return []string{"198.51.100.9"}
		},
	}
	s := buildSnapshot(in, time.Unix(100, 0))
	if len(s.Exes) != 0 {
		t.Fatalf("own engines counted as foreign: %v", s.Exes)
	}
	// the foreign WireGuard tunnel service is foreign and raises the flag
	if !s.ForeignTUN {
		t.Fatal("WireGuardTunnel$work running — ForeignTUN must be true")
	}
	// both engines are "own" here, so no process endpoints are collected
	// (a foreign tunnel SERVICE has no pid source — Р-2/Р-3 honest limit)
	if len(s.Endpoints) != 0 {
		t.Fatalf("endpoints = %v", s.Endpoints)
	}
	// with NO own tunnel running, the same engines are foreign
	in.OwnTunnels = nil
	in.Services = []string{"AmneziaWGTunnel$home"}
	in.SvcRunning = map[string]bool{"AmneziaWGTunnel$home": false}
	s = buildSnapshot(in, time.Unix(100, 0))
	if len(s.Exes) != 2 {
		t.Fatalf("engines without own tunnels must be foreign: %v", s.Exes)
	}
	if len(s.Endpoints) != 1 || s.Endpoints[0] != "198.51.100.9" {
		t.Fatalf("endpoints = %v", s.Endpoints)
	}
}

func TestBuildSnapshotAdapters(t *testing.T) {
	in := detectInputs{
		Adapters: []osx.AdapterInfo{
			{Name: "Meta", Up: true},                    // Clash Verge TUN
			{Name: tunName, Up: true},                   // ours
			{Name: "home", Desc: "AmneziaWG", Up: true}, // own tunnel adapter (name match)
			{Name: "Ethernet", Up: true},
			{Name: "tun0", Up: false}, // down — ignored
		},
		OwnTunnels: []awg.Tunnel{{Name: "home", Running: true}},
	}
	s := buildSnapshot(in, time.Unix(100, 0))
	if !s.ForeignTUN {
		t.Fatal("Meta adapter up — ForeignTUN must be true")
	}
	in.Adapters = in.Adapters[1:]
	s = buildSnapshot(in, time.Unix(100, 0))
	if s.ForeignTUN {
		t.Fatal("only own adapters left — ForeignTUN must be false")
	}
}

// ---------------- Generate: B2 rules (вариант (в)) ----------------

func TestGenerateForeign(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет кэши подписок")
	}
	c := vpnCfg(VPNSub{ID: "vf", Name: "Тест", Enabled: true})
	c.VPN.Buckets = VPNBuckets{VPN: "youtube.com"}
	if err := saveCache("vf", []ParsedNode{goodNode("NL")}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(vpnCachePath("vf")) }()
	snap := ForeignSnapshot{Names: []string{"Clash Verge"}, Exes: []string{"clash-verge.exe"},
		Endpoints: []string{"203.0.113.5"}}
	c.Foreign = &snap
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	rules, _ := m["rules"].([]string)
	iPriv := indexOf(rules, "IP-CIDR,192.168.0.0/16,DIRECT,no-resolve")
	iB2 := indexOf(rules, "PROCESS-NAME,clash-verge.exe,DIRECT")
	iBucket := indexOf(rules, "DOMAIN-SUFFIX,youtube.com,VPN")
	if iB2 < 0 || !(iPriv < iB2 && iB2 < iBucket) {
		t.Fatalf("B2 rule position wrong (priv=%d b2=%d bucket=%d): %v", iPriv, iB2, iBucket, rules)
	}
	if m["find-process-mode"] != "always" {
		t.Fatalf("find-process-mode = %v", m["find-process-mode"])
	}
	tun, _ := m["tun"].(M)
	excl, _ := tun["route-exclude-address"].([]string)
	if len(excl) != 1 || excl[0] != "203.0.113.5/32" {
		t.Fatalf("route-exclude-address = %v", tun["route-exclude-address"])
	}

	// peace off: nothing of B2 anywhere
	c.ForeignVPNOff = true
	m, err = Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	rules, _ = m["rules"].([]string)
	if indexOf(rules, "PROCESS-NAME,clash-verge.exe,DIRECT") >= 0 {
		t.Fatal("B2 rule present with ForeignVPNOff")
	}
	tun, _ = m["tun"].(M)
	if _, ok := tun["route-exclude-address"]; ok {
		t.Fatal("route-exclude-address present with ForeignVPNOff")
	}

	// Mixomo template: B2 never leaks into it (Р-8)
	c.ForeignVPNOff = false
	mt := MixomoTemplate(c)
	mrules, _ := mt["rules"].([]string)
	for _, r := range mrules {
		if strings.Contains(r, "clash-verge") {
			t.Fatalf("B2 leaked into Mixomo template: %v", mrules)
		}
	}
	if mt["find-process-mode"] != "off" {
		t.Fatalf("template find-process-mode = %v", mt["find-process-mode"])
	}
}

// ---------------- ExplainRoute parity (Р-7) ----------------

func TestExplainParity(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: ExplainRoute читает сохранённый конфиг и снимок")
	}
	c := vpnCfg(VPNSub{ID: "ve", Name: "Тест", Enabled: true})
	c.Steer.Enabled = true // mode "generated"
	c.VPN.Buckets = VPNBuckets{
		VPN:    "youtube.com\nclash-verge.exe",
		Zapret: "telegram.exe",
		Direct: "example.org",
	}
	mu.Lock()
	_ = save(c)
	mu.Unlock()
	if err := saveCache("ve", []ParsedNode{goodNode("NL")}); err != nil {
		t.Fatal(err)
	}
	snap := ForeignSnapshot{Names: []string{"Clash Verge"}, Exes: []string{"clash-verge.exe"}}
	SaveForeignSnapshot(snap)
	defer func() {
		mu.Lock()
		_ = save(Config{})
		mu.Unlock()
		_ = os.Remove(vpnCachePath("ve"))
		_ = os.Remove(app.P("state", "foreignvpn.json"))
	}()

	// B2 beats the user's own VPN-bucket line for the same exe (м2 note)
	r := ExplainRouteProg("", "clash-verge.exe")
	if r.Route != "напрямую" || !strings.Contains(r.Reason, "стоит раньше списков") {
		t.Errorf("foreign exe → %q (%s)", r.Route, r.Reason)
	}
	// a bucket program explains through its bucket
	if r := ExplainRouteProg("", "telegram.exe"); r.Route != "напрямую" || !strings.Contains(r.Reason, "PROCESS-NAME") {
		t.Errorf("telegram.exe → %q (%s)", r.Route, r.Reason)
	}
	// pair query: the bucket order decides (site in VPN bucket wins)
	if r := ExplainRouteProg("youtube.com", "telegram.exe"); r.Route != "VPN" {
		t.Errorf("pair → %q (%s)", r.Route, r.Reason)
	}
	// program-only query, no list hit: honest "depends on the address"
	r = ExplainRouteProg("", "unknown.exe")
	if r.Route != "напрямую" || !strings.Contains(r.Reason, "адрес назначения") {
		t.Errorf("unknown program → %q (%s)", r.Route, r.Reason)
	}
	// private IP is direct even before any bucket logic
	if r := ExplainRoute("192.168.1.20"); r.Route != "напрямую" || !strings.Contains(r.Reason, "приватный") {
		t.Errorf("private ip → %q (%s)", r.Route, r.Reason)
	}
	// peace off: the foreign exe falls back to the user's bucket
	SetForeignOff(true)
	if r := ExplainRouteProg("", "clash-verge.exe"); r.Route != "VPN" {
		t.Errorf("peace off, foreign exe → %q (%s), want VPN bucket", r.Route, r.Reason)
	}
	SetForeignOff(false)
}
