package zapret

import (
	"strconv"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// ---------------- П4: port interval algebra (zp_parse / zp_norm / zp_diff) ----------------

func TestNormPorts(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"443,80", "80,443"},
		{"80,443,443", "80,443"},
		{"100-200,150-300", "100-300"},
		{"100-200,201-300", "100-300"}, // adjacent intervals merge, like zp_parse
		{"100-200,202-300", "100-200,202-300"},
		{"", ""},
		{"abc,443", "443"}, // invalid tokens are skipped by zp_parse
		{"0,65536,443", "443"},
		{"50000-50100,88", "88,50000-50100"},
		{" 80 , 443 ", "80,443"},
		{"2099,2802,2302", "2099,2302,2802"},
	} {
		if got := normPorts(c.in); got != c.want {
			t.Errorf("normPorts(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestUnionDiffPorts(t *testing.T) {
	if got := unionPorts("443", "80"); got != "80,443" {
		t.Errorf("union: %q", got)
	}
	if got := unionPorts("", "443"); got != "443" {
		t.Errorf("union empty: %q", got)
	}
	if got := unionPorts("80,443", ""); got != "80,443" {
		t.Errorf("union empty b: %q", got)
	}
	for _, c := range []struct{ a, b, want string }{
		{"80,443", "443", "80"},
		{"100-200", "150-160", "100-149,161-200"}, // subtraction splits a range
		{"443", "80,443", ""},
		{"19294-19344,50000-50100", "50000-50100", "19294-19344"},
		{"", "443", ""},
		{"80,443", "", "80,443"},
		{"100-200", "100-200", ""},
	} {
		if got := diffPorts(c.a, c.b); got != c.want {
			t.Errorf("diffPorts(%q, %q) = %q, want %q", c.a, c.b, got, c.want)
		}
	}
}

// ---------------- П4: user input validation (_zp_clean) ----------------

func TestCleanPorts(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"80, 443", "80,443"},
		{"80;443 8443", "80,443,8443"},
		{"443,443", "443"},
		{"443-443", "443"},
		{"050", "50"},
		{"", ""},
		{"50000-50100,80", "50000-50100,80"}, // entry order preserved, no merging
		{"100-200,150-300", "100-200,150-300"},
	} {
		got, err := cleanPorts(c.in)
		if err != nil {
			t.Errorf("cleanPorts(%q): %v", c.in, err)
		} else if got != c.want {
			t.Errorf("cleanPorts(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	for _, c := range []struct{ in, wantSub string }{
		{"abc", "это не порт"},
		{"1-2-3", "это не порт"},
		{"0", "от 1 до 65535"},
		{"65536", "от 1 до 65535"},
		{"0-100", "от 1 до 65535"},
		{"100-50", "первое число должно быть меньше"},
	} {
		_, err := cleanPorts(c.in)
		if err == nil || !strings.Contains(err.Error(), c.wantSub) {
			t.Errorf("cleanPorts(%q) err = %v, want substring %q", c.in, err, c.wantSub)
		}
	}
	var many []string
	for i := 1; i <= 301; i++ {
		many = append(many, strconv.Itoa(i))
	}
	if _, err := cleanPorts(strings.Join(many, ",")); err == nil || !strings.Contains(err.Error(), "слишком много портов") {
		t.Errorf("cleanPorts(301 ports) err = %v", err)
	}
}

// ---------------- П4: strategy scan (_zp_scan) ----------------

func TestScanBodyPorts(t *testing.T) {
	tcp, udp, wt, wu := scanBodyPorts([]string{
		"#v7", "--filter-tcp=80,443", "--dpi-desync=fake", "--new",
		"--filter-udp=443", "--dpi-desync=fake",
	})
	if tcp != "80,443" || udp != "443" || wt || wu {
		t.Errorf("basic: %q %q %v %v", tcp, udp, wt, wu)
	}

	// first-appearance order, duplicates collapse across profiles
	tcp, _, _, _ = scanBodyPorts([]string{
		"--filter-tcp=443,80", "--new", "--filter-tcp=80,8443",
	})
	if tcp != "443,80,8443" {
		t.Errorf("order/dedupe: %q", tcp)
	}

	// split form and several tokens on one line
	tcp, _, _, _ = scanBodyPorts([]string{"--filter-tcp", "443", "--dpi-desync=fake"})
	if tcp != "443" {
		t.Errorf("split form: %q", tcp)
	}
	tcp, _, _, _ = scanBodyPorts([]string{"--filter-tcp=443 --dpi-desync=fake"})
	if tcp != "443" {
		t.Errorf("one line: %q", tcp)
	}

	// comment lines never contribute
	tcp, _, _, _ = scanBodyPorts([]string{"#--filter-tcp=9999", "--filter-tcp=443"})
	if tcp != "443" {
		t.Errorf("comment: %q", tcp)
	}

	// a desync profile without any filter wildcards both protocols
	tcp, _, wt, wu = scanBodyPorts([]string{
		"--filter-tcp=443", "--dpi-desync=fake", "--new",
		"--hostlist=lists/x.txt", "--dpi-desync=fake",
	})
	if tcp != "443" || !wt || !wu {
		t.Errorf("wild profile: %q %v %v", tcp, wt, wu)
	}

	// pattern / empty filter values wildcard only their own protocol
	_, udp, wt, wu = scanBodyPorts([]string{"--filter-udp=*", "--dpi-desync=fake"})
	if udp != "" || wt || !wu {
		t.Errorf("wild value: %q %v %v", udp, wt, wu)
	}
	tcp, _, wt, _ = scanBodyPorts([]string{"--filter-tcp=", "--dpi-desync=fake"})
	if tcp != "" || !wt {
		t.Errorf("empty value: %q %v", tcp, wt)
	}

	// a filter without desync is collected and does not wildcard
	tcp, _, wt, wu = scanBodyPorts([]string{"--filter-tcp=443"})
	if tcp != "443" || wt || wu {
		t.Errorf("no desync: %q %v %v", tcp, wt, wu)
	}
}

// ---------------- П4: sync, own capture, modes (_zp_sync / zapret_ports_*) ----------------

const p4Body = "--filter-tcp=443,8443\n--dpi-desync=fake\n--new\n--filter-udp=443\n--dpi-desync=fake"

func TestSyncPorts(t *testing.T) {
	p1aState(t)
	if err := SaveBody(Lines(p4Body)); err != nil {
		t.Fatal(err)
	}
	// defaults: TCP 80,443 / UDP 443. Strategy names 443,8443 + 443.
	if !SyncPorts() {
		t.Fatal("first sync must report a change")
	}
	s := app.S()
	if s.PortsTCP != "80,443,8443" {
		t.Errorf("PortsTCP = %q, want strategy ∪ own", s.PortsTCP)
	}
	if s.PortsUDP != "443" {
		t.Errorf("PortsUDP = %q", s.PortsUDP)
	}
	if !s.PortsOwnSet || s.PortsOwnTCP != "80" || s.PortsOwnUDP != "" {
		t.Errorf("own capture = %v %q %q, want set, tcp 80, udp empty", s.PortsOwnSet, s.PortsOwnTCP, s.PortsOwnUDP)
	}
	if SyncPorts() {
		t.Error("second sync must be a no-op")
	}
	// strategy drops 8443: it was the strategy's port, so it goes; own 80 stays
	if err := SaveBody([]string{"--filter-tcp=443", "--dpi-desync=fake"}); err != nil {
		t.Fatal(err)
	}
	if !SyncPorts() {
		t.Fatal("sync after strategy change must report a change")
	}
	s = app.S()
	if s.PortsTCP != "80,443" {
		t.Errorf("PortsTCP after change = %q, want 80,443", s.PortsTCP)
	}
	if s.PortsUDP != "443" { // strategy names no UDP now; empty target never erases
		t.Errorf("PortsUDP after change = %q", s.PortsUDP)
	}
}

func TestSyncPortsManualAndGuards(t *testing.T) {
	p1aState(t)
	if err := SaveBody(Lines(p4Body)); err != nil {
		t.Fatal(err)
	}
	app.Update(func(s *app.Settings) { s.PortsManual = true })
	if SyncPorts() {
		t.Error("manual mode must not sync")
	}
	if s := app.S(); s.PortsTCP != "80,443" || s.PortsOwnSet {
		t.Errorf("manual sync touched state: %q ownSet=%v", s.PortsTCP, s.PortsOwnSet)
	}
	app.Update(func(s *app.Settings) { s.PortsManual = false })
	if err := app.WriteText(app.P("state", "strategy_test.backup"), "x"); err != nil {
		t.Fatal(err)
	}
	if SyncPorts() {
		t.Error("sync must stand down while a test runs")
	}
	if s := app.S(); s.PortsOwnSet {
		t.Error("sync during a test must not even capture own ports")
	}
}

func TestSyncPortsWildcard(t *testing.T) {
	p1aState(t)
	body := []string{
		"--filter-tcp=8443", "--dpi-desync=fake", "--new",
		"--hostlist=lists/x.txt", "--dpi-desync=fake", // filterless desync profile
	}
	if err := SaveBody(body); err != nil {
		t.Fatal(err)
	}
	if SyncPorts() {
		t.Error("wildcard strategy must not rewrite ports")
	}
	s := app.S()
	if s.PortsTCP != "80,443" {
		t.Errorf("PortsTCP = %q, want untouched defaults", s.PortsTCP)
	}
	if !s.PortsOwnSet {
		t.Error("own capture still happens before the wildcard check, like on the router")
	}
}

func TestGetPorts(t *testing.T) {
	p1aState(t)
	if err := SaveBody(Lines(p4Body)); err != nil {
		t.Fatal(err)
	}
	pi := GetPorts()
	if !pi.Sync || !pi.Opt || pi.Testing {
		t.Errorf("flags: %+v", pi)
	}
	if pi.TCP != "80,443" || pi.STCP != "443,8443" || pi.SUDP != "443" {
		t.Errorf("tcp/s_tcp/s_udp: %q %q %q", pi.TCP, pi.STCP, pi.SUDP)
	}
	if pi.OwnTCP != "80" || pi.OwnUDP != "" {
		t.Errorf("own: %q %q", pi.OwnTCP, pi.OwnUDP)
	}
	if pi.MissTCP != "8443" || pi.ExtraTCP != "80" || pi.MissUDP != "" || pi.ExtraUDP != "" {
		t.Errorf("miss/extra: %q %q %q %q", pi.MissTCP, pi.ExtraTCP, pi.MissUDP, pi.ExtraUDP)
	}
	if pi.TTCP != "80,443,8443" || !pi.Pending {
		t.Errorf("target/pending: %q %v", pi.TTCP, pi.Pending)
	}
}

func TestSetPorts(t *testing.T) {
	p1aState(t)
	if err := SaveBody(Lines(p4Body)); err != nil {
		t.Fatal(err)
	}
	if _, err := SetPorts("bogus", "80", ""); err == nil {
		t.Error("unknown mode must fail")
	}
	if _, err := SetPorts("manual", "abc", ""); err == nil || !strings.Contains(err.Error(), "TCP:") {
		t.Errorf("bad token err = %v", err)
	}
	if _, err := SetPorts("manual", "", ""); err == nil || !strings.Contains(err.Error(), "хотя бы один порт") {
		t.Errorf("empty manual err = %v", err)
	}
	pi, err := SetPorts("manual", "80, 443; 8443", "443")
	if err != nil {
		t.Fatal(err)
	}
	s := app.S()
	if pi.Sync || !s.PortsManual || s.PortsTCP != "80,443,8443" || s.PortsUDP != "443" {
		t.Errorf("manual set: sync=%v manual=%v tcp=%q udp=%q", pi.Sync, s.PortsManual, s.PortsTCP, s.PortsUDP)
	}
	// back to sync with an own port: effective = strategy ∪ own
	pi, err = SetPorts("sync", "8080", "")
	if err != nil {
		t.Fatal(err)
	}
	s = app.S()
	if !pi.Sync || s.PortsManual || s.PortsOwnTCP != "8080" || s.PortsTCP != "443,8080,8443" {
		t.Errorf("sync set: sync=%v manual=%v own=%q tcp=%q", pi.Sync, s.PortsManual, s.PortsOwnTCP, s.PortsTCP)
	}
	// clearing own ports leaves exactly the strategy's set
	if _, err := SetPorts("sync", "", ""); err != nil {
		t.Fatal(err)
	}
	if s := app.S(); s.PortsTCP != "443,8443" || s.PortsUDP != "443" {
		t.Errorf("cleared own: tcp=%q udp=%q", s.PortsTCP, s.PortsUDP)
	}
}
