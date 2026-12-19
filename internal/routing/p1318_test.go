package routing

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/zapret"
)

// Package 1.3.18 regression tests (the ChatGPT Think review of
// 1.3.17 + the R33 audit of the whole area): bucket priority inside
// the Zapret scope, hostname resolution for the exclusions, own
// endpoints in the generated TUN route exclusions, DNS
// respect-rules, the VPN hostlist-exclusion file lifecycle, and a
// ping readiness poll that retries only what can heal.

// The scope subtracts the «Через VPN» bucket: a domain claimed
// there (exactly or as a subdomain) and an address inside a claimed
// prefix must not reach winws; a parent domain of a claimed suffix
// is only partly claimed and stays.
func TestScopeSubtractsVPNBucket(t *testing.T) {
	c := Config{}
	c.VPN.Buckets.VPN = "youtube.com\nsub.example.com\n203.0.113.0/24"
	c.VPN.Buckets.Zapret = "youtube.com\nwww.youtube.com\nexample.com\n203.0.113.55\n203.0.114.1\n"
	domains, ips := scopeDestinations(c.activeBuckets(), true)
	if len(domains) != 1 || domains[0] != "example.com" {
		t.Fatalf("domains: %v", domains)
	}
	if len(ips) != 1 || ips[0] != "203.0.114.1/32" {
		t.Fatalf("ips: %v", ips)
	}
}

// The switched-off part of the VPN bucket claims nothing: the
// 1.3.13 off-lists feed the subtraction too (via activeBuckets).
func TestScopeSubtractRespectsOffList(t *testing.T) {
	c := Config{}
	c.VPN.Buckets.VPN = "youtube.com"
	c.VPN.BucketsOff.VPN = "youtube.com"
	c.VPN.Buckets.Zapret = "youtube.com"
	domains, _ := scopeDestinations(c.activeBuckets(), true)
	if len(domains) != 1 || domains[0] != "youtube.com" {
		t.Fatalf("domains: %v", domains)
	}
}

// WriteScope reports content changes, so Restart can re-apply a
// running engine onto fresh files (1.3.18, audit A1).
func TestWriteScopeChanged(t *testing.T) {
	p1312Base(t)
	t.Cleanup(func() {
		_ = os.Remove(zapret.ScopeHostlistPath())
		_ = os.Remove(zapret.ScopeIpsetPath())
	})
	c := Config{TrafficMode: TrafficModeVPN}
	c.VPN.Buckets.Zapret = "youtube.com"
	if !WriteScope(c) {
		t.Fatal("первая запись — изменение")
	}
	if WriteScope(c) {
		t.Fatal("та же запись — не изменение")
	}
	c.VPN.Buckets.Zapret = "example.com"
	if !WriteScope(c) {
		t.Fatal("новая корзина — изменение")
	}
	c.TrafficMode = TrafficModeZapret
	if !WriteScope(c) {
		t.Fatal("снятие scope — изменение")
	}
	if WriteScope(c) {
		t.Fatal("повторное снятие — не изменение")
	}
}

func p1318Resolver(t *testing.T, fn func(context.Context, string) ([]string, error)) {
	t.Helper()
	old := resolveHost
	resolveHost = fn
	resolveMu.Lock()
	resolveCache = map[string]resolveCacheEntry{}
	resolveMu.Unlock()
	t.Cleanup(func() {
		resolveHost = old
		resolveMu.Lock()
		resolveCache = map[string]resolveCacheEntry{}
		resolveMu.Unlock()
	})
}

// Hostnames resolve to IPs for the exclusions; an IP passes through
// untouched; a failed lookup yields nothing — never the name.
func TestResolveEndpointIPs(t *testing.T) {
	p1318Resolver(t, func(ctx context.Context, host string) ([]string, error) {
		if host == "node.example.com" {
			return []string{"203.0.113.8", "203.0.113.7"}, nil
		}
		return nil, fmt.Errorf("no such host")
	})
	if got := resolveEndpointIPs("node.example.com"); strings.Join(got, ",") != "203.0.113.7,203.0.113.8" {
		t.Fatalf("hostname: %v", got)
	}
	if got := resolveEndpointIPs("node.example.com:443"); strings.Join(got, ",") != "203.0.113.7,203.0.113.8" {
		t.Fatalf("hostname with port: %v", got)
	}
	if got := resolveEndpointIPs("203.0.113.9"); len(got) != 1 || got[0] != "203.0.113.9" {
		t.Fatalf("plain IP: %v", got)
	}
	if got := resolveEndpointIPs("bad.example.com"); got != nil {
		t.Fatalf("failed lookup must yield nil, got %v", got)
	}
}

// The generated config's route-exclude-address carries the foreign
// ends AND the manager's own endpoints; with the peace off, the own
// endpoints remain (they are not part of the peace).
func TestGenerateRouteExcludeOwnEndpoints(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет кэши подписок")
	}
	c := vpnCfg(VPNSub{ID: "v18", Name: "Тест", Enabled: true})
	if err := saveCache("v18", []ParsedNode{goodNode("NL")}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(vpnCachePath("v18")) }()
	c.Foreign = &ForeignSnapshot{Endpoints: []string{"203.0.113.5"}}
	c.OwnEndpoints = []string{"87.242.102.192"}
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	tun, _ := m["tun"].(M)
	excl, _ := tun["route-exclude-address"].([]string)
	if strings.Join(excl, ",") != "203.0.113.5/32,87.242.102.192/32" {
		t.Fatalf("route-exclude-address = %v", excl)
	}
	c.ForeignVPNOff = true
	m, err = Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	tun, _ = m["tun"].(M)
	excl, _ = tun["route-exclude-address"].([]string)
	if strings.Join(excl, ",") != "87.242.102.192/32" {
		t.Fatalf("route-exclude-address with peace off = %v", excl)
	}
}

// mihomo's own DNS follows the routing rules (1.3.18).
func TestGenerateDNSRespectRules(t *testing.T) {
	p1312Base(t)
	m, err := Generate(Config{})
	if err != nil {
		t.Fatal(err)
	}
	dns, _ := m["dns"].(M)
	if dns["respect-rules"] != true {
		t.Fatalf("respect-rules = %v", dns["respect-rules"])
	}
}

// The VPN hostlist-exclusion file exists exactly while the VPN
// bucket can claim traffic, and carries only its domains.
func TestWriteVPNHostlistExclude(t *testing.T) {
	p1312Base(t)
	defer func() { _ = os.Remove(zapret.VPNHostlistExcludePath()) }()
	c := vpnCfg(VPNSub{ID: "v18", Name: "Тест", Enabled: true})
	if err := saveCache("v18", []ParsedNode{goodNode("NL")}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Remove(vpnCachePath("v18")) }()
	c.VPN.Buckets.VPN = "example.org\n203.0.113.0/24\nprog.exe"
	if !WriteVPNHostlistExclude(c) {
		t.Fatal("первая запись должна сообщить об изменении")
	}
	b, err := os.ReadFile(zapret.VPNHostlistExcludePath())
	if err != nil || string(b) != "example.org\n" {
		t.Fatalf("файл: %q, %v", b, err)
	}
	if WriteVPNHostlistExclude(c) {
		t.Fatal("повторная запись того же — не изменение")
	}
	c.VPN.Enabled = false
	if WriteVPNHostlistExclude(c) {
		t.Fatal("недоступность VPN не должна удалять защищённый selector")
	}
	if b, err := os.ReadFile(zapret.VPNHostlistExcludePath()); err != nil || string(b) != "example.org\n" {
		t.Fatalf("исключение защищённого selector потеряно: %q, %v", b, err)
	}
	c.VPN.BucketsOff.VPN = c.VPN.Buckets.VPN
	if !WriteVPNHostlistExclude(c) {
		t.Fatal("явное отключение всех строк должно убрать исключение")
	}
	if _, err := os.Stat(zapret.VPNHostlistExcludePath()); !os.IsNotExist(err) {
		t.Fatalf("файл остался: %v", err)
	}
}

// A 401 from the controller is final: the ping must not burn the
// readiness budget on it.
func TestVPNPingHTTP401Fast(t *testing.T) {
	p1312Base(t)
	p1317Proc(t, true)
	p1317Budget(t, 10*time.Second, 100*time.Millisecond)
	mux := http.NewServeMux()
	mux.HandleFunc("/proxies", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if err := save(Config{CtrlPort: p1312Port(t, srv), Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := VPNPing()
	if err == nil || !strings.Contains(err.Error(), "отклонил запрос") {
		t.Fatalf("ошибка при 401: %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("пинг ждал бюджет при 401: %s", time.Since(start))
	}
}

// An undecodable controller answer is final too.
func TestVPNPingBadJSONFast(t *testing.T) {
	p1312Base(t)
	p1317Proc(t, true)
	p1317Budget(t, 10*time.Second, 100*time.Millisecond)
	mux := http.NewServeMux()
	mux.HandleFunc("/proxies", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "это не json")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if err := save(Config{CtrlPort: p1312Port(t, srv), Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := VPNPing()
	if err == nil || !strings.Contains(err.Error(), "непонятный ответ") {
		t.Fatalf("ошибка при битом ответе: %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("пинг ждал бюджет при битом ответе: %s", time.Since(start))
	}
}

// The controller answers but the VPN group is not among the
// groups: an honest, immediate «группа не запущена».
func TestVPNPingNoGroup(t *testing.T) {
	p1312Base(t)
	p1317Proc(t, true)
	p1317Budget(t, 10*time.Second, 100*time.Millisecond)
	mux := http.NewServeMux()
	mux.HandleFunc("/proxies", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"proxies":{"G1":{"name":"G1","type":"Selector","now":"DIRECT","all":["DIRECT"]},"DIRECT":{"name":"DIRECT","type":"Direct"}}}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if err := save(Config{CtrlPort: p1312Port(t, srv), Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := VPNPing()
	if err == nil || !strings.Contains(err.Error(), "группа VPN не запущена") {
		t.Fatalf("ошибка без группы: %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("пинг ждал при отсутствующей группе: %s", time.Since(start))
	}
}
