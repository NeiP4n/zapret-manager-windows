package routing

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/zapret"
)

// Package 1.3.17 (second report) regression tests: the panel ping
// called any controller failure «движок не запущен» while mihomo was
// alive, the status badge trusted the process alone, and the Zapret
// engines ignored the traffic mode — a manual start in «Только VPN»
// ran the full strategy over all traffic. Ping honesty here; the
// scope content here; the strategy shrink in zapret's scope tests.

func p1317Proc(t *testing.T, alive bool) {
	t.Helper()
	old := engineProcRunning
	engineProcRunning = func() bool { return alive }
	t.Cleanup(func() { engineProcRunning = old })
}

func p1317Budget(t *testing.T, budget, delay time.Duration) {
	t.Helper()
	oldB, oldD := pingReadyBudget, pingRetryDelay
	pingReadyBudget, pingRetryDelay = budget, delay
	t.Cleanup(func() { pingReadyBudget, pingRetryDelay = oldB, oldD })
}

func p1317DeadPort(t *testing.T) int {
	t.Helper()
	srv := httptest.NewServer(http.NewServeMux())
	port := p1312Port(t, srv)
	srv.Close()
	return port
}

// No mihomo process: the ping must say «не запущен» at once, without
// burning the readiness budget.
func TestVPNPingEngineStopped(t *testing.T) {
	p1312Base(t)
	p1317Proc(t, false)
	p1317Budget(t, 10*time.Second, 100*time.Millisecond)
	start := time.Now()
	_, err := VPNPing()
	if err == nil || !strings.Contains(err.Error(), "движок не запущен") {
		t.Fatalf("ошибка при остановленном движке: %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("пинг ждал бюджет при мёртвом процессе: %s", time.Since(start))
	}
}

// Process alive, controller silent: after the budget the error must
// be the honest «контроллер не отвечает», never «не запущен».
func TestVPNPingControllerSilent(t *testing.T) {
	p1312Base(t)
	p1317Proc(t, true)
	p1317Budget(t, 1200*time.Millisecond, 150*time.Millisecond)
	if err := save(Config{CtrlPort: p1317DeadPort(t), Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := VPNPing()
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("молчащий контроллер не дал ошибку")
	}
	if strings.Contains(err.Error(), "движок не запущен") {
		t.Fatalf("нечестный текст ошибки: %v", err)
	}
	if !strings.Contains(err.Error(), "контроллер не отвечает") {
		t.Fatalf("текст ошибки: %v", err)
	}
	if elapsed < 1200*time.Millisecond {
		t.Fatalf("пинг сдался раньше бюджета: %s", elapsed)
	}
}

// Controller warming up: /proxies fails twice, then answers — the
// ping must wait it out and succeed (the live 02:30 case).
func TestVPNPingControllerWarmsUp(t *testing.T) {
	p1312Base(t)
	p1317Proc(t, true)
	p1317Budget(t, 10*time.Second, 100*time.Millisecond)
	var hits int32
	mux := http.NewServeMux()
	mux.HandleFunc("/proxies", func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&hits, 1) < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, p1312Proxies)
	})
	mux.HandleFunc("/group/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"node1": 123}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if err := save(Config{CtrlPort: p1312Port(t, srv), Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	d, err := VPNPing()
	if err != nil {
		t.Fatalf("пинг при прогревающемся контроллере: %v", err)
	}
	if d["node1"] != 123 {
		t.Fatalf("результат пинга: %v", d)
	}
}

func p1317ResetReady(t *testing.T) {
	t.Helper()
	readyMu.Lock()
	readyAt, readyOK = time.Time{}, false
	readyMu.Unlock()
	t.Cleanup(func() {
		readyMu.Lock()
		readyAt, readyOK = time.Time{}, false
		readyMu.Unlock()
	})
}

// Readiness is the controller answering, not the process existing.
func TestCtrlReady(t *testing.T) {
	p1312Base(t)
	p1317ResetReady(t)
	p1317Proc(t, false)
	if ctrlReady() {
		t.Fatal("нет процесса — готовность должна быть false")
	}
	p1317Proc(t, true)
	mux := http.NewServeMux()
	mux.HandleFunc("/version", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"version":"v1.19.34"}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if err := save(Config{CtrlPort: p1312Port(t, srv), Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	p1317ResetReady(t)
	if !ctrlReady() {
		t.Fatal("контроллер отвечает — готовность должна быть true")
	}
	if err := save(Config{CtrlPort: p1317DeadPort(t), Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	p1317ResetReady(t)
	if ctrlReady() {
		t.Fatal("контроллер молчит — готовность должна быть false")
	}
}

// The scope content: domains and addresses of the effective bucket,
// programs and junk left out, switched-off entries excluded.
func TestZapretScopeContent(t *testing.T) {
	c := Config{}
	c.VPN.Buckets.Zapret = "youtube.com\n1.2.3.4\nprog.exe\nмусор строка\n10.0.0.0/8\nyoutube.com"
	c.VPN.BucketsOff.Zapret = "10.0.0.0/8"
	domains, ips := zapretScopeContent(c)
	if len(domains) != 1 || domains[0] != "youtube.com" {
		t.Fatalf("domains: %v", domains)
	}
	if len(ips) != 1 || ips[0] != "1.2.3.4/32" {
		t.Fatalf("ips: %v", ips)
	}
}

// Scope files exist exactly in the scoped modes.
func TestWriteScopeModes(t *testing.T) {
	p1312Base(t)
	t.Cleanup(func() {
		_ = os.Remove(zapret.ScopeHostlistPath())
		_ = os.Remove(zapret.ScopeIpsetPath())
	})
	c := Config{TrafficMode: TrafficModeVPN}
	c.VPN.Buckets.Zapret = "youtube.com"
	WriteScope(c)
	b, err := os.ReadFile(zapret.ScopeHostlistPath())
	if err != nil || !strings.Contains(string(b), "youtube.com") {
		t.Fatalf("scope hostlist в режиме vpn: %q, %v", b, err)
	}
	c.TrafficMode = TrafficModeZapret
	WriteScope(c)
	if _, err := os.Stat(zapret.ScopeHostlistPath()); !os.IsNotExist(err) {
		t.Fatalf("scope hostlist остался в режиме zapret: %v", err)
	}
	c.TrafficMode = ""
	WriteScope(c)
	if _, err := os.Stat(zapret.ScopeIpsetPath()); !os.IsNotExist(err) {
		t.Fatalf("scope ipset остался без режима: %v", err)
	}
	// An empty bucket in a scoped mode still writes the files:
	// presence with no entries is the refusal signal.
	c = Config{TrafficMode: TrafficModeDirect}
	WriteScope(c)
	b, err = os.ReadFile(zapret.ScopeHostlistPath())
	if err != nil || len(b) != 0 {
		t.Fatalf("пустой scope hostlist: %q, %v", b, err)
	}
}
