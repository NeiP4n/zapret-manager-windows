package routing

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestASTRASelection(t *testing.T) {
	for _, a := range []AstraSettings{{Scope: "apps"}, {Scope: "all", Apps: []string{"chrome.exe"}}, {Scope: "bad"}, {Scope: "apps", Apps: []string{"a.exe,REJECT"}}, {Scope: "apps", Apps: []string{"mihomo.exe"}}, {Scope: "apps", Apps: []string{"C:/app.exe"}}, {Scope: "apps", Apps: []string{"a),(.exe"}}} {
		if _, err := a.normalized(); err == nil {
			t.Fatalf("invalid scope %+v", a)
		}
	}
	a, err := (AstraSettings{Scope: "apps", Apps: []string{"Chrome.EXE", "chrome.exe", "браузер.exe"}, TCPOnly: true}).normalized()
	if err != nil || len(a.Apps) != 2 {
		t.Fatal(err, a)
	}
	c := Config{Astra: a}
	if c.mode() != "generated" {
		t.Fatal(c.mode())
	}
	finish, err := prepareDesktop(&c)
	if err != nil {
		t.Fatal(err)
	}
	defer finish(false)
	c.VPN.Buckets.VPN = "protected.example"
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	rules := m["rules"].([]string)
	ix := slices.Index(rules, "AND,((PROCESS-NAME,chrome.exe),(NETWORK,TCP)),ASTRA-Desktop")
	protected := slices.Index(rules, "DOMAIN-SUFFIX,protected.example,REJECT")
	if ix < 0 || protected < 0 || ix <= protected || rules[len(rules)-1] != "MATCH,DIRECT" || m["find-process-mode"] != "always" {
		t.Fatal(rules)
	}
	if r := explainRouteConfig(c, ForeignSnapshot{}, "example.com", "Chrome.exe"); r.Winner != "astra" {
		t.Fatal(r)
	}
	if r := explainRouteConfig(c, ForeignSnapshot{}, "protected.example", "Chrome.exe"); r.Winner != "vpn" {
		t.Fatal(r)
	}
	if r := explainRouteConfig(c, ForeignSnapshot{}, "example.com", "other.exe"); r.Winner == "astra" {
		t.Fatal(r)
	}
	c.TrafficMode = TrafficModeVPN
	m, err = Generate(c)
	if err != nil || m["listeners"] != nil || !slices.Contains(m["rules"].([]string), "MATCH,REJECT") {
		t.Fatal("unprotected VPN")
	}
	c.TrafficMode = TrafficModeDirect
	m, err = Generate(c)
	if err != nil || m["listeners"] != nil || len(m["rules"].([]string)) != 1 {
		t.Fatal("direct")
	}
	c.TrafficMode = ""
	c.Mixomo.Enabled = true
	if c.astraEnabled() {
		t.Fatal("mixomo")
	}
	c.Mixomo.Enabled = false
	c.Astra = AstraSettings{}
	if c.astraEnabled() {
		t.Fatal("off")
	}
}

func freeTCP(t *testing.T) int {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// Optional real binary fixture. All listeners and the TLS peer are local.
// Neither TUN nor a controller nor DNS is started.
func TestASTRAMihomo(t *testing.T) {
	exe := os.Getenv("ZM_ASTRA_MIHOMO")
	if exe == "" {
		t.Skip("set ZM_ASTRA_MIHOMO to the local executable")
	}
	dir := t.TempDir()
	origin := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "example.com" || r.TLS.Version != tls.VersionTLS13 {
			t.Error("wrong target or TLS")
		}
		fmt.Fprint(w, "desktop-verified")
	}))
	defer origin.Close()
	var hops atomic.Int32
	exit := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != "example.com:443" {
			http.Error(w, "bad target", 400)
			return
		}
		peer, err := net.Dial("tcp", origin.Listener.Addr().String())
		if err != nil {
			t.Error(err)
			return
		}
		defer peer.Close()
		cl, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer cl.Close()
		hops.Add(1)
		fmt.Fprint(cl, "HTTP/1.1 200 OK\r\n\r\n")
		go func() { io.Copy(peer, rw.Reader); peer.Close() }()
		io.Copy(cl, peer)
	}))
	defer exit.Close()
	c := Config{Astra: AstraSettings{Scope: "apps", Apps: []string{"chrome.exe"}, TCPOnly: true}}
	finish, err := prepareDesktop(&c)
	if err != nil {
		t.Fatal(err)
	}
	defer finish(false)
	file := filepath.Join(dir, "fixture.json")
	saveTest := func(m M) {
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(file, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	saveTest(m)
	check := exec.CommandContext(t.Context(), exe, "-t", "-d", dir, "-f", file)
	if b, err := check.CombinedOutput(); err != nil {
		t.Fatalf("generated config %v %s", err, b)
	}
	proxyPort := freeTCP(t)
	m = M{"allow-lan": false, "bind-address": "127.0.0.1", "mixed-port": proxyPort, "mode": "rule", "log-level": "warning", "ipv6": false}
	proxies := []M{{"name": "VPN", "type": "http", "server": "127.0.0.1", "port": exit.Listener.Addr().(*net.TCPAddr).Port}}
	var rules []string
	c.Astra = AstraSettings{Scope: "all", TCPOnly: true}
	if err = addDesktop(c, m, &proxies, &rules, "VPN", true); err != nil {
		t.Fatal(err)
	}
	m["proxies"] = proxies
	m["rules"] = append(rules, "MATCH,REJECT")
	saveTest(m)
	ctx, cancel := context.WithTimeout(t.Context(), 22*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-d", dir, "-f", file)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); cmd.Wait() }()
	addr := "127.0.0.1:" + strconv.Itoa(proxyPort)
	for i := 0; i < 80; i++ {
		cl, e := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if e == nil {
			cl.Close()
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !c.desktop.ExitReady(ctx) {
		t.Fatal("SOCKS negotiation failed")
	}
	// Reject a client without credentials on each internal port.
	cl, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", c.desktop.Port), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	cl.SetDeadline(time.Now().Add(2 * time.Second))
	fmt.Fprint(cl, "CONNECT example.com:443 HTTP/1.1\r\nHost: example.com:443\r\n\r\n")
	line, _ := bufio.NewReader(cl).ReadString('\n')
	cl.Close()
	if !strings.Contains(line, "407") {
		t.Fatal(line)
	}
	cl, err = net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", c.desktop.ExitPort), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	cl.SetDeadline(time.Now().Add(2 * time.Second))
	cl.Write([]byte{5, 1, 0})
	var method [2]byte
	_, err = io.ReadFull(cl, method[:])
	cl.Close()
	if err == nil && method[1] == 0 {
		t.Fatal("egress allows anonymous SOCKS")
	}
	u, _ := url.Parse("http://" + addr)
	roots := x509.NewCertPool()
	roots.AddCert(origin.Certificate())
	tr := &http.Transport{Proxy: http.ProxyURL(u), TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13}, DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 7 * time.Second}
	resp, err := client.Get("https://example.com/")
	if err != nil {
		t.Fatalf("%v metrics %+v", err, c.desktop.Metrics())
	}
	b, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	stats := c.desktop.Metrics()
	if err != nil || string(b) != "desktop-verified" || hops.Load() != 1 || stats.Fragmented != 1 || stats.Opened != 1 || stats.Received == 0 {
		t.Fatal(err, string(b), hops.Load(), stats)
	}
	t.Logf("verified TLS 1.3, exit hops %d, metrics %+v", hops.Load(), stats)
	// Stopping the relay must also terminate hijacked CONNECT streams. Keep
	// TLS open so a normal client disconnect cannot make this check pass.
	raw, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	raw.SetDeadline(time.Now().Add(5 * time.Second))
	fmt.Fprint(raw, "CONNECT example.com:443 HTTP/1.1\r\nHost: example.com:443\r\n\r\n")
	handshake, err := http.ReadResponse(bufio.NewReader(raw), &http.Request{Method: "CONNECT"})
	if err != nil || handshake.StatusCode != 200 {
		t.Fatal("second CONNECT", err)
	}
	secure := tls.Client(raw, &tls.Config{RootCAs: roots, ServerName: "example.com", MinVersion: tls.VersionTLS13})
	if err = secure.Handshake(); err != nil {
		t.Fatal(err)
	}
	if c.desktop.Metrics().Active < 1 {
		t.Fatal("test tunnel not active")
	}
	c.desktop.Close()
	if n, e := secure.Read(make([]byte, 1)); n != 0 || e == nil || os.IsTimeout(e) {
		t.Fatal("tunnel survived shutdown", n, e)
	}
	for i := 0; i < 100 && c.desktop.Metrics().Active > 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if c.desktop.Metrics().Active != 0 {
		t.Fatal("active counter did not drain")
	}
	if next, e := client.Get("https://example.com/"); e == nil {
		next.Body.Close()
		t.Fatal("unavailable ASTRA allowed a request")
	}
	if hops.Load() != 2 {
		t.Fatal("unexpected fallback or replay", hops.Load())
	}
}
