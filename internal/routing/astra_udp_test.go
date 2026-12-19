package routing

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestASTRAStandalone(t *testing.T) {
	c := Config{TrafficMode: TrafficModeVPN, Astra: AstraSettings{Scope: "all", Solo: true, UDP: true}}
	c.VPN.Enabled = true
	c.VPN.Buckets.VPN = "private.example"
	c.VPN.Buckets.Zapret = "public.example"
	c.VPN.Buckets.Direct = "direct.example"
	view := c.effectiveDesktop()
	if view.TrafficMode != "astra" || view.VPN.Enabled || view.VPN.Buckets.Zapret != "" || !c.VPN.Enabled || c.TrafficMode != "vpn" || c.VPN.Buckets.Zapret == "" {
		t.Fatal("preference changed")
	}
	finish, err := prepareDesktop(&view)
	if err != nil {
		t.Fatal(err)
	}
	defer finish(false)
	m, err := Generate(view)
	if err != nil {
		t.Fatal(err)
	}
	rules := m["rules"].([]string)
	for _, want := range []string{"DOMAIN-SUFFIX,private.example,REJECT", "DOMAIN-SUFFIX,direct.example,DIRECT", "NETWORK,UDP,ASTRA-UDP", "NETWORK,TCP,ASTRA-Desktop", "MATCH,DIRECT"} {
		if !slices.Contains(rules, want) {
			t.Fatal(want, rules)
		}
	}
	for _, dst := range m["listeners"].([]M) {
		if dst["proxy"] != "DIRECT" || dst["listen"] != "127.0.0.1" {
			t.Fatal("outbound")
		}
	}
	if slices.Contains(rules, "DOMAIN-SUFFIX,public.example,DIRECT") {
		t.Fatal("Zapret bucket bypassed ASTRA")
	}
	if r := explainRouteConfig(c, ForeignSnapshot{}, "public.example", "chrome.exe"); r.Winner != "astra" {
		t.Fatal(r)
	}
	if r := explainRouteConfig(c, ForeignSnapshot{}, "private.example", "chrome.exe"); r.Route != "BLOCK" {
		t.Fatal(r)
	}
	if r := explainRouteConfig(c, ForeignSnapshot{}, "direct.example", "chrome.exe"); r.Winner != "direct" {
		t.Fatal(r)
	}
	if _, err := (AstraSettings{Scope: "apps", Solo: true, Apps: []string{"chrome.exe"}}).normalized(); err == nil {
		t.Fatal("solo with partial selection")
	}
	c.TrafficMode = TrafficModeDirect
	if c.Standalone() || c.mode() != "off" {
		t.Fatal("direct must win")
	}
}

func startDatagramFixture(t *testing.T, dest string) (*net.UDPAddr, Config) {
	t.Helper()
	bin := os.Getenv("ZM_ASTRA_MIHOMO")
	if bin == "" {
		t.Skip("requires local Mihomo")
	}
	dir := t.TempDir()
	c := Config{Astra: AstraSettings{Scope: "all", Solo: true, UDP: true}}
	finish, err := prepareDesktop(&c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { finish(false) })
	m, err := Generate(c)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "fixture.json")
	save := func() {
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(file, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	save()
	if b, err := exec.CommandContext(t.Context(), bin, "-t", "-d", dir, "-f", file).CombinedOutput(); err != nil {
		t.Fatalf("invalid config %v %.800s", err, b)
	}
	// A local UDP tunnel replaces the Windows TUN on the test stand.
	delete(m, "tun")
	delete(m, "dns")
	delete(m, "sniffer")
	port := freeTCP(t)
	m["listeners"] = append(m["listeners"].([]M), M{"name": "test-in", "type": "tunnel", "listen": "127.0.0.1", "port": port, "network": []string{"udp"}, "target": dest, "proxy": datagramName})
	m["rules"] = []string{"MATCH,REJECT"}
	save()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	cmd := exec.CommandContext(ctx, bin, "-d", dir, "-f", file)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); cmd.Wait() })
	for i := 0; i < 60; i++ {
		if c.desktop.ExitReady(ctx) {
			time.Sleep(150 * time.Millisecond)
			return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}, c
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("no local listener")
	return nil, c
}

func TestASTRADatagrams(t *testing.T) {
	echo, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer echo.Close()
	go func() {
		buf := make([]byte, 65536)
		for {
			n, src, err := echo.ReadFrom(buf)
			if err != nil {
				return
			}
			echo.WriteTo(buf[:n], src)
		}
	}()
	dst, c := startDatagramFixture(t, echo.LocalAddr().String())
	for j := 0; j < 3; j++ {
		cl, err := net.DialUDP("udp4", nil, dst)
		if err != nil {
			t.Fatal(err)
		}
		defer cl.Close()
		for i, n := range []int{1, 1232, 1350, 4000} {
			send := bytes.Repeat([]byte{byte(j*10 + i)}, n)
			cl.SetDeadline(time.Now().Add(2 * time.Second))
			if _, err := cl.Write(send); err != nil {
				t.Fatal(err)
			}
			reply := make([]byte, 65536)
			got, err := cl.Read(reply)
			if err != nil || !bytes.Equal(send, reply[:got]) {
				t.Fatal(fmt.Sprintf("packet %d %v stats %+v", n, err, c.desktop.Metrics()))
			}
		}
	}
	st := c.desktop.Metrics()
	if st.UDPSent != 12 || st.UDPReceived != 12 || st.UDPFailed != 0 {
		t.Fatal(st)
	}
	t.Logf("verified %+v", st)
	c.desktop.Close()
	if c.desktop.Metrics().UDPActive != 0 {
		t.Fatal("leaked UDP association")
	}
}
