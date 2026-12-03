package routing

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"
)

const mockClash = `
proxies:
  - name: "🇳🇱 Нидерланды"
    type: vless
    server: nl.example.com
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
    tls: true
  - name: "🇸🇪 Швеция"
    type: ss
    server: ss.example.com
    port: "8388"
    cipher: aes-256-gcm
    password: pass123
  - name: "Осталось: 5 ГБ трафика"
    type: vless
    server: junk.example.com
    port: 443
    uuid: 11111111-2222-3333-4444-555555555555
  - name: "Старый SSR"
    type: ssr
    server: old.example.com
    port: 443
proxy-groups:
  - name: PROXY
    type: select
    proxies: ["🇳🇱 Нидерланды"]
rules:
  - MATCH,PROXY
`

func TestParseClash(t *testing.T) {
	res, err := ParseSubscription(mockClash)
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != "clash" || res.Good != 2 || len(res.Nodes) != 4 {
		t.Fatalf("kind=%s good=%d nodes=%d", res.Kind, res.Good, len(res.Nodes))
	}
	// string port coerced to int
	if res.Nodes[1].Proxy["port"] != 8388 {
		t.Errorf("port coercion: %v (%T)", res.Nodes[1].Proxy["port"], res.Nodes[1].Proxy["port"])
	}
	if res.Nodes[0].Country.Code != "NL" {
		t.Errorf("country: %+v", res.Nodes[0].Country)
	}
	if res.Nodes[2].Bad == "" || !strings.Contains(res.Nodes[2].Bad, "служебная") {
		t.Errorf("junk node must be marked: %+v", res.Nodes[2])
	}
	if res.Nodes[3].Bad == "" {
		t.Errorf("ssr must be marked unsupported: %+v", res.Nodes[3])
	}
}

func TestParseBase64Links(t *testing.T) {
	links := "vless://11111111-2222-3333-4444-555555555555@nl.example.com:443?security=tls#NL-1\n" +
		"trojan://pw@tr.example.com:443#FI-1\n" +
		"wireguard://AAAA@wg.example.com:51820#WG\n" +
		"битая строка без схемы"
	res, err := ParseSubscription(base64.StdEncoding.EncodeToString([]byte(links)))
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != "links" || res.Good != 2 || len(res.Nodes) != 3 {
		t.Fatalf("kind=%s good=%d nodes=%d (%+v)", res.Kind, res.Good, len(res.Nodes), res.Nodes)
	}
	if res.Nodes[2].Bad == "" || !strings.Contains(res.Nodes[2].Bad, "не поддерживается") {
		t.Errorf("wireguard must be visibly unsupported: %+v", res.Nodes[2])
	}
}

func TestParseBase64Clash(t *testing.T) {
	res, err := ParseSubscription(base64.StdEncoding.EncodeToString([]byte(mockClash)))
	if err != nil {
		t.Fatal(err)
	}
	if res.Kind != "clash" || res.Good != 2 {
		t.Fatalf("kind=%s good=%d", res.Kind, res.Good)
	}
}

func TestParseGarbage(t *testing.T) {
	if _, err := ParseSubscription("просто какой-то текст без смысла"); err == nil {
		t.Error("garbage must be an honest error")
	}
	if _, err := ParseSubscription("   "); err == nil {
		t.Error("empty must be an error")
	}
	if _, err := ParseSubscription("proxies: []"); err == nil {
		t.Error("empty clash must be an error")
	}
}

func TestParseNodeCap(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 520; i++ {
		fmt.Fprintf(&sb, "vless://11111111-2222-3333-4444-555555555555@h%d.example.com:443#N%d\n", i, i)
	}
	res, err := ParseSubscription(sb.String())
	if err != nil {
		t.Fatal(err)
	}
	if res.Good != 500 || len(res.Nodes) != 501 {
		t.Fatalf("cap: good=%d nodes=%d", res.Good, len(res.Nodes))
	}
	if !strings.Contains(res.Nodes[500].Bad, "первые 500") {
		t.Errorf("overflow marker: %+v", res.Nodes[500])
	}
}
