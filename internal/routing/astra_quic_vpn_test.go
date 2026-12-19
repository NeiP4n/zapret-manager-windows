package routing

import (
	"slices"
	"testing"
)

func TestASTRAQUICVPN(t *testing.T) {
	a := AstraSettings{Scope: "all", Solo: true, UDP: true, QUICVPN: true}
	for _, bad := range []AstraSettings{
		{QUICVPN: true}, {Scope: "all", UDP: true, QUICVPN: true},
		{Scope: "all", Solo: true, QUICVPN: true},
		{Scope: "all", Solo: true, UDP: true, TCPOnly: true, QUICVPN: true},
		{Scope: "apps", Solo: true, UDP: true, QUICVPN: true, Apps: []string{"test.exe"}},
	} {
		if _, err := bad.normalized(); err == nil {
			t.Fatal("invalid combination accepted", bad)
		}
	}
	saved := Config{TrafficMode: TrafficModeVPN, Astra: a}
	saved.VPN.Enabled = true
	c := saved.effectiveDesktop()
	if !c.Standalone() || !c.VPN.Enabled || !requiresVPNPolicy(c) || c.TrafficMode != soloMode || saved.TrafficMode != TrafficModeVPN {
		t.Fatal("invalid projection")
	}
	finish, err := prepareDesktop(&c)
	if err != nil {
		t.Fatal(err)
	}
	defer finish(false)
	const rule = "AND,((NETWORK,UDP),(DST-PORT,443)),"
	m := M{}
	var proxies []M
	var rules []string
	if err = addDesktop(c, m, &proxies, &rules, "DIRECT", true); err != nil {
		t.Fatal(err)
	}
	listeners := m["listeners"].([]M)
	if len(proxies) != 2 || len(listeners) != 2 || listeners[0]["proxy"] != "DIRECT" || listeners[1]["proxy"] != "VPN" {
		t.Fatal("unexpected exits")
	}
	if !slices.Contains(rules, rule+datagramName) || !slices.Contains(rules, "NETWORK,TCP,"+astraName) || slices.Contains(rules, "NETWORK,UDP,"+datagramName) {
		t.Fatal(rules)
	}
	c.VPN.Enabled = false
	c.VPN.Buckets.VPN = "protected.example"
	c.VPN.Buckets.Direct = "direct.example"
	m, err = Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	rules = m["rules"].([]string)
	if !slices.Contains(rules, rule+"REJECT") || slices.Contains(rules, rule+datagramName) || len(m["listeners"].([]M)) != 1 || rules[len(rules)-1] != "MATCH,DIRECT" {
		t.Fatal("missing VPN", rules)
	}
	for _, want := range []string{"DOMAIN-SUFFIX,protected.example,REJECT", "DOMAIN-SUFFIX,direct.example,DIRECT"} {
		idx := slices.Index(rules, want)
		if idx < 0 || idx >= slices.Index(rules, rule+"REJECT") {
			t.Fatal("lost priority", rules)
		}
	}
}
