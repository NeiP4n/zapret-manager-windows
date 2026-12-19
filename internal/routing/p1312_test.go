package routing

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// Package 1.3.12 regression tests: the panel ping died at the 2 s
// controller budget while mihomo was healthy (the group delay test
// needs seconds: mihomo probes ~75 nodes itself), the dishonest
// «mihomo не отвечает» wording for that case, and the stray-mihomo
// sweep (two instances from one host, the elder holding the ports).

func p1312Base(t *testing.T) {
	t.Helper()
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE")
	}
}

func p1312Port(t *testing.T, srv *httptest.Server) int {
	t.Helper()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	var port int
	if _, err := fmt.Sscanf(u.Port(), "%d", &port); err != nil {
		t.Fatal(err)
	}
	return port
}

const p1312Proxies = `{"proxies":{
	"VPN":{"name":"VPN","type":"Selector","now":"VPN · авто","all":["VPN · авто"],"alive":true,"history":[]},
	"VPN · авто":{"name":"VPN · авто","type":"URLTest","now":"node1","all":["node1"],"alive":true,"history":[]},
	"node1":{"name":"node1","type":"VLESS","alive":true,"history":[{"delay":50}]}
}}`

// A controller that answers the group delay test in 6 s — three times
// the old 2 s client budget — must still give the panel its result:
// that is the exact live failure of 2026-12-04 (a direct call with a
// generous budget answered 200 in 4046 ms).
func TestVPNPingSlowController(t *testing.T) {
	p1312Base(t)
	oldProc := engineProcRunning
	engineProcRunning = func() bool { return true }
	defer func() { engineProcRunning = oldProc }()
	mux := http.NewServeMux()
	mux.HandleFunc("/proxies", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, p1312Proxies)
	})
	mux.HandleFunc("/group/", func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(6 * time.Second)
		fmt.Fprint(w, `{"node1": 123}`)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if err := save(Config{CtrlPort: p1312Port(t, srv), Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	d, err := VPNPing()
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("пинг при медленном контроллере: %v", err)
	}
	if d["node1"] != 123 {
		t.Fatalf("результат пинга: %v", d)
	}
	if elapsed < 6*time.Second {
		t.Fatalf("пинг не дождался контроллера: %s", elapsed)
	}
}

// An ordinary controller call must still fail fast when the controller
// hangs: the short budget is what readiness polling relies on.
func TestCtrlCallHungControllerFailsFast(t *testing.T) {
	p1312Base(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/version", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(30 * time.Second):
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if err := save(Config{CtrlPort: p1312Port(t, srv), Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	var v struct {
		Version string `json:"version"`
	}
	start := time.Now()
	err := api("GET", "/version", nil, &v)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("зависший контроллер не дал ошибку")
	}
	if !strings.Contains(err.Error(), "mihomo не отвечает") {
		t.Fatalf("текст ошибки: %v", err)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("обычный вызов висел %s вместо короткого бюджета", elapsed)
	}
}

// When the delay test itself times out but the controller answers
// /version, the user must hear «проверка заняла слишком много
// времени», not «mihomo не отвечает».
func TestTestDelayTimeoutHonestError(t *testing.T) {
	p1312Base(t)
	old := delayBudget
	delayBudget = time.Second
	defer func() { delayBudget = old }()
	mux := http.NewServeMux()
	mux.HandleFunc("/version", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"version":"v1.19.34"}`)
	})
	mux.HandleFunc("/group/", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(30 * time.Second):
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if err := save(Config{CtrlPort: p1312Port(t, srv), Secret: "x"}); err != nil {
		t.Fatal(err)
	}
	_, err := TestDelay(vpnAutoGroup)
	if err == nil {
		t.Fatal("таймаут delay-теста не дал ошибку")
	}
	if !strings.Contains(err.Error(), "проверка серверов заняла слишком много времени") {
		t.Fatalf("нечестный текст ошибки: %v", err)
	}
}

// The sweep must kill every untracked mihomo and skip junk pids; the
// supervised process is excluded by the caller-side PID check.
func TestSweepStraysKillsUntracked(t *testing.T) {
	p1312Base(t)
	oldList, oldKill := strayPids, killPid
	defer func() { strayPids, killPid = oldList, oldKill }()
	strayPids = func() []int { return []int{111, 222, 0, -5} }
	var killed []int
	killPid = func(pid int) { killed = append(killed, pid) }
	sweepStrays()
	if len(killed) != 2 || killed[0] != 111 || killed[1] != 222 {
		t.Fatalf("sweep убил не тех: %v", killed)
	}
}
