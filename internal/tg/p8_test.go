package tg

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// P8: «параметры после порта», SOCKS5 у Rust-прокси, сценарий «Из интернета».

func TestVerGE(t *testing.T) {
	cases := []struct {
		v, min string
		want   bool
	}{
		{"2.4.2", "2.4.2", true},
		{"v2.6.1", "2.6.0", true},
		{"2.4.1", "2.4.2", false},
		{"2.10.0", "2.6.0", true},
		{"", "2.4.2", false},
		{"2.4", "2.4.2", false},
	}
	for _, c := range cases {
		if got := verGE(c.v, c.min); got != c.want {
			t.Errorf("verGE(%q,%q) = %v, want %v", c.v, c.min, got, c.want)
		}
	}
}

func TestValidateExtra(t *testing.T) {
	got, err := validateExtra("rs", "  --cf-proxy   --cf-balance\t")
	if err != nil || got != "--cf-proxy --cf-balance" {
		t.Errorf("normalize: %q, %v", got, err)
	}
	for _, bad := range []string{"--port 1443", "--port=1443", "--host=0.0.0.0", "--secret abc", "--listen-faketls-domain x.com"} {
		if _, err := validateExtra("go", bad); err == nil {
			t.Errorf("validateExtra(go, %q): want error", bad)
		}
	}
	if _, err := validateExtra("rs", "--socks-port 1080"); err == nil {
		t.Error("rs --socks-port in extra: want error")
	}
	if _, err := validateExtra("go", "--socks-port 1080"); err != nil {
		t.Errorf("go --socks-port in extra must pass (not managed there): %v", err)
	}
	if _, err := validateExtra("go", "--foo;rm"); err == nil {
		t.Error("bad charset token: want error")
	}
	if _, err := validateExtra("go", strings.Repeat("--cf-proxy ", 60)); err == nil {
		t.Error("over 512 chars: want error")
	}
}

func hasArg(a []string, s string) bool {
	for _, x := range a {
		if x == s {
			return true
		}
	}
	return false
}

func TestArgsP8(t *testing.T) {
	rs := &Config{Port: 1443, Secret: "s", Version: "2.6.1", SocksOn: true, SocksPort: 1080, Extra: "--cf-balance"}
	a := args(Variants[1], rs)
	if !hasArg(a, "--socks-enabled") || !hasArg(a, "--socks-port") {
		t.Errorf("rs socks args missing: %v", a)
	}
	if a[len(a)-1] != "--cf-balance" {
		t.Errorf("extra args must come last: %v", a)
	}
	old := &Config{Port: 1443, Secret: "s", Version: "2.5.0", SocksOn: true, SocksPort: 1080}
	if hasArg(args(Variants[1], old), "--socks-enabled") {
		t.Error("rs 2.5.0 must not get --socks-enabled")
	}
	tlsOld := &Config{Port: 1443, Secret: "s", Version: "2.4.0", Extra: "--cf-disable-tls --cf-balance"}
	a = args(Variants[1], tlsOld)
	if hasArg(a, "--cf-disable-tls") || !hasArg(a, "--cf-balance") {
		t.Errorf("rs 2.4.0: --cf-disable-tls must be stripped, rest kept: %v", a)
	}
	tlsNew := &Config{Port: 1443, Secret: "s", Version: "2.4.2", Extra: "--cf-disable-tls"}
	if !hasArg(args(Variants[1], tlsNew), "--cf-disable-tls") {
		t.Error("rs 2.4.2 must keep --cf-disable-tls")
	}
	goC := &Config{Mode: "socks5", Port: 1080, User: "u", Pass: "p", Extra: "--cf-proxy"}
	a = args(Variants[0], goC)
	if a[len(a)-1] != "--cf-proxy" || hasArg(a, "--socks-enabled") {
		t.Errorf("go args: %v", a)
	}
	ext := &Config{Mode: "mtproto", Port: 1443, Secret: "s", ExtOpen: true, ExtHost: "x.ddns.net"}
	a = args(Variants[0], ext)
	if a[1] != "0.0.0.0" {
		t.Errorf("ext open must listen on 0.0.0.0: %v", a)
	}
}

func TestMigrateP8(t *testing.T) {
	goC := &Config{CFDefault: true}
	migrate(goC, Variants[0])
	if goC.Extra != ArgsDefGo || !goC.ExtraInit {
		t.Errorf("go CFDefault migration: %q", goC.Extra)
	}
	rsOld := &Config{CFDefault: true, Version: "2.4.0"}
	migrate(rsOld, Variants[1])
	if rsOld.Extra != ArgsOldRS {
		t.Errorf("rs 2.4.0 default must stay the old set: %q", rsOld.Extra)
	}
	rsNew := &Config{CFDefault: true, Version: "2.6.0"}
	migrate(rsNew, Variants[1])
	if rsNew.Extra != ArgsDefRS {
		t.Errorf("rs 2.6.0 default must be the new set: %q", rsNew.Extra)
	}
	up := &Config{Extra: ArgsOldRS, ExtraInit: true, Version: "2.5.0"}
	migrate(up, Variants[1])
	if up.Extra != ArgsDefRS {
		t.Errorf("old default set must gain --cf-disable-tls on 2.5.0: %q", up.Extra)
	}
	stay := &Config{Extra: ArgsOldRS, ExtraInit: true, Version: "2.4.0"}
	migrate(stay, Variants[1])
	if stay.Extra != ArgsOldRS {
		t.Errorf("old binary must keep the old set: %q", stay.Extra)
	}
	cleared := &Config{ExtraInit: true, CFDefault: true}
	migrate(cleared, Variants[0])
	if cleared.Extra != "" {
		t.Errorf("deliberately cleared extra must not be re-derived: %q", cleared.Extra)
	}
	if cleared.SocksPort != 1080 {
		t.Errorf("socks port default: %d", cleared.SocksPort)
	}
}

func TestIsGreyIP(t *testing.T) {
	grey := []string{"10.0.0.1", "127.0.0.1", "169.254.1.1", "192.168.1.1", "172.16.0.1", "172.31.255.1", "100.64.0.1", "100.127.0.1"}
	white := []string{"8.8.4.4", "100.128.0.1", "172.15.0.1", "172.32.0.1", "1.2.3.4", "", "abc"}
	for _, s := range grey {
		if !isGreyIP(s) {
			t.Errorf("%s must be grey", s)
		}
	}
	for _, s := range white {
		if isGreyIP(s) {
			t.Errorf("%s must not be grey", s)
		}
	}
}

func TestLinksP8(t *testing.T) {
	rs := &Config{Port: 1443, Secret: "0123456789abcdef0123456789abcdef", FakeTLS: "www.google.com", ExtHost: "myhome.ddns.net", SocksOn: true, SocksPort: 1081}
	l := ExtLink("rs", rs)
	if !strings.HasPrefix(l, "tg://proxy?server=myhome.ddns.net&port=1443&secret=ee") {
		t.Errorf("rs ext link must be ee with the external host: %s", l)
	}
	if sl := SocksLink("rs", rs); sl != "tg://socks?server=127.0.0.1&port=1081" {
		t.Errorf("rs socks link: %s", sl)
	}
	goS := &Config{Mode: "socks5", Port: 1080, ExtHost: "myhome.ddns.net"}
	if ExtLink("go", goS) != "" {
		t.Error("go in socks5 mode has no ext link")
	}
	goM := &Config{Mode: "mtproto", Port: 1443, Secret: "0123456789abcdef0123456789abcdef", ExtHost: "1.2.3.4"}
	if l := ExtLink("go", goM); !strings.Contains(l, "secret=dd") || !strings.Contains(l, "server=1.2.3.4") {
		t.Errorf("go mtproto ext link must be dd with the external host: %s", l)
	}
}

func needBase(t *testing.T) {
	t.Helper()
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("set ZM_BASE")
	}
	app.EnsureDirs()
}

func seedState() {
	save(state{
		"go": {Port: 1080, Mode: "socks5"},
		"rs": {Port: 1443, Mode: "socks5", Version: "2.6.1"},
	})
}

func TestConfigureP8(t *testing.T) {
	needBase(t)
	seedState()
	if err := Configure("rs", Config{SocksOn: true, SocksPort: 0}); err != nil {
		t.Fatalf("socks autoport: %v", err)
	}
	if p := load()["rs"].SocksPort; p != 1081 {
		t.Errorf("autoport must skip both main ports (1080, 1443): got %d", p)
	}
	seedState()
	if err := Configure("rs", Config{SocksOn: true, SocksPort: 1443}); err == nil {
		t.Error("socks port == own MTProto port: want error")
	}
	seedState()
	save(state{"go": {Port: 1080, Mode: "socks5"}, "rs": {Port: 1443, Version: "2.5.0"}})
	if err := Configure("rs", Config{SocksOn: true, SocksPort: 1085}); err == nil {
		t.Error("rs 2.5.0 socks: want the 2.6.0 error")
	}
	seedState()
	if err := Configure("go", Config{Mode: "socks5", ExtOpen: true, ExtHost: "x.ddns.net"}); err == nil {
		t.Error("go socks5 ext: want error")
	}
	seedState()
	if err := Configure("rs", Config{ExtOpen: true}); err == nil {
		t.Error("ext open without host: want error")
	}
	seedState()
	if err := Configure("rs", Config{ExtraInit: true, Extra: "--port 5"}); err == nil {
		t.Error("managed flag in extra: want error")
	}
	seedState()
	if err := Configure("rs", Config{ExtraInit: true, Extra: " --cf-balance  --cf-priority "}); err != nil {
		t.Fatalf("valid extra: %v", err)
	}
	if ex := load()["rs"].Extra; ex != "--cf-balance --cf-priority" {
		t.Errorf("stored extra must be normalized: %q", ex)
	}
	seedState()
	if err := Configure("rs", Config{ExtOpen: true, ExtHost: "MyHome.DDNS.net"}); err != nil {
		t.Fatalf("valid ext: %v", err)
	}
	if c := load()["rs"]; !c.ExtOpen || c.ExtHost != "myhome.ddns.net" {
		t.Errorf("ext stored: %+v", c)
	}
}

// P12 gate fixes: the SOCKS autopick must skip the other proxy's SOCKS port
// too, and CheckExt must not blame the address format for a DNS failure.

func TestAutoSocksPortSkipsSocks(t *testing.T) {
	s := state{
		"go": {Port: 1443, SocksOn: true, SocksPort: 1080},
		"rs": {Port: 2443, SocksOn: true, SocksPort: 1081},
	}
	if p := autoSocksPort(s, 2443); p != 1082 {
		t.Errorf("autoport must skip both SOCKS ports (1080, 1081): got %d, want 1082", p)
	}
}

func TestCheckExtErrors(t *testing.T) {
	needBase(t)
	save(state{"go": {Port: 1080}, "rs": {Port: 1443, Installed: true}})
	// On Windows installed() needs the real binary file (app.Dev is false
	// there and the Installed flag alone does not count); drop a dummy exe
	// so CheckExt gets past the gate to the address validation under test.
	v, err := variant("rs")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exePath(v), []byte("test dummy"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckExt(context.Background(), "rs", "bad_host"); err == nil || !strings.Contains(err.Error(), "не похож на домен") {
		t.Errorf("invalid format must keep the format message: got %v", err)
	}
	// A failing resolver, deterministically: the dev sandbox's own resolver
	// is a wildcard and would "resolve" any name.
	old := net.DefaultResolver
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, fmt.Errorf("тестовый DNS недоступен")
	}}
	defer func() { net.DefaultResolver = old }()
	if _, err := CheckExt(context.Background(), "rs", "no-such-host-zzz.invalid"); err == nil || !strings.Contains(err.Error(), "Не удалось разрешить") {
		t.Errorf("unresolvable domain must say so honestly: got %v", err)
	}
}
