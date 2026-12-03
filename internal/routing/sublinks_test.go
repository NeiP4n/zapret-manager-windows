package routing

import (
	"encoding/base64"
	"testing"
)

// Hand-built mock fixtures from the public protocol specifications —
// never real subscriptions.

func mustParse(t *testing.T, link string) (M, string) {
	t.Helper()
	px, name, err := parseLink(link)
	if err != nil {
		t.Fatalf("parseLink(%s): %v", link, err)
	}
	return px, name
}

func TestParseVLESS(t *testing.T) {
	px, name := mustParse(t, "vless://11111111-2222-3333-4444-555555555555@nl.example.com:443?security=reality&sni=www.microsoft.com&fp=chrome&pbk=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA&sid=01&type=ws&path=%2Fws&host=cdn.example.com#%F0%9F%87%B3%F0%9F%87%B1%20NL")
	if name != "🇳🇱 NL" {
		t.Errorf("name = %q", name)
	}
	if px["type"] != "vless" || px["server"] != "nl.example.com" || px["port"] != 443 {
		t.Errorf("base fields: %v", px)
	}
	if px["tls"] != true || px["servername"] != "www.microsoft.com" || px["client-fingerprint"] != "chrome" {
		t.Errorf("tls fields: %v", px)
	}
	ro, _ := px["reality-opts"].(M)
	if ro["public-key"] != "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" || ro["short-id"] != "01" {
		t.Errorf("reality-opts: %v", px["reality-opts"])
	}
	if px["network"] != "ws" {
		t.Errorf("network: %v", px["network"])
	}
	wo, _ := px["ws-opts"].(M)
	if wo["path"] != "/ws" {
		t.Errorf("ws-opts: %v", px["ws-opts"])
	}
}

func TestParseVMess(t *testing.T) {
	js := `{"v":"2","ps":"🇩🇪 Германия","add":"de.example.com","port":"8443","id":"11111111-2222-3333-4444-555555555555","aid":"0","scy":"auto","net":"ws","type":"none","host":"cdn.example.com","path":"/vm","tls":"tls","sni":"de.example.com"}`
	link := "vmess://" + base64.StdEncoding.EncodeToString([]byte(js))
	px, name := mustParse(t, link)
	if name != "🇩🇪 Германия" || px["port"] != 8443 || px["uuid"] != "11111111-2222-3333-4444-555555555555" {
		t.Errorf("vmess base: %v %q", px, name)
	}
	if px["alterId"] != 0 || px["cipher"] != "auto" || px["tls"] != true || px["network"] != "ws" {
		t.Errorf("vmess fields: %v", px)
	}
}

func TestParseTrojan(t *testing.T) {
	px, _ := mustParse(t, "trojan://p%40ss%3Aw0rd@tr.example.com:443?sni=tr.example.com&allowInsecure=1#FI")
	if px["password"] != "p@ss:w0rd" {
		t.Errorf("password = %q", px["password"])
	}
	if px["sni"] != "tr.example.com" || px["skip-cert-verify"] != true {
		t.Errorf("trojan fields: %v", px)
	}
}

func TestParseSS(t *testing.T) {
	ui := base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:pass123"))
	px, name := mustParse(t, "ss://"+ui+"@ss.example.com:8388#SE")
	if px["cipher"] != "aes-256-gcm" || px["password"] != "pass123" || px["port"] != 8388 {
		t.Errorf("ss: %v", px)
	}
	if name != "SE" {
		t.Errorf("name = %q", name)
	}
	// obfs plugin
	px, _ = mustParse(t, "ss://"+ui+"@ss.example.com:8388/?plugin=obfs-local%3Bobfs%3Dhttp%3Bobfs-host%3Dexample.com#SE2")
	if px["plugin"] != "obfs" {
		t.Errorf("plugin: %v", px)
	}
	po, _ := px["plugin-opts"].(M)
	if po["mode"] != "http" || po["host"] != "example.com" {
		t.Errorf("plugin-opts: %v", px["plugin-opts"])
	}
	// unknown plugin → honest error
	if _, _, err := parseLink("ss://" + ui + "@ss.example.com:8388/?plugin=unknown-thing#X"); err == nil {
		t.Error("unknown ss plugin must fail")
	}
}

func TestParseHysteria2(t *testing.T) {
	px, _ := mustParse(t, "hysteria2://authpass@hy.example.com:443?sni=hy.example.com&insecure=1&obfs=salamander&obfs-password=obfspw#PL")
	if px["password"] != "authpass" || px["obfs"] != "salamander" || px["obfs-password"] != "obfspw" {
		t.Errorf("hy2: %v", px)
	}
	if px["skip-cert-verify"] != true || px["sni"] != "hy.example.com" {
		t.Errorf("hy2 tls: %v", px)
	}
	if _, _, err := parseLink("hy2://a@h.example.com:443?obfs=fancy#X"); err == nil {
		t.Error("unknown obfs must fail")
	}
}

func TestParseTUIC(t *testing.T) {
	px, _ := mustParse(t, "tuic://11111111-2222-3333-4444-555555555555:tuicpass@tu.example.com:443?congestion_control=bbr&udp_relay_mode=native&alpn=h3&allow_insecure=1#CZ")
	if px["uuid"] != "11111111-2222-3333-4444-555555555555" || px["password"] != "tuicpass" {
		t.Errorf("tuic creds: %v", px)
	}
	if px["congestion-controller"] != "bbr" || px["udp-relay-mode"] != "native" || px["skip-cert-verify"] != true {
		t.Errorf("tuic fields: %v", px)
	}
	if _, _, err := parseLink("tuic://tokenonly@tu.example.com:443#X"); err == nil {
		t.Error("token-only tuic must fail honestly")
	}
}

func TestParseLinkErrors(t *testing.T) {
	if _, _, err := parseLink("vless://@host.example.com:443#X"); err == nil {
		t.Error("vless without uuid must fail")
	}
	if _, _, err := parseLink("wireguard://AAAA@wg.example.com:51820#X"); err == nil {
		t.Error("wireguard must be reported as unsupported")
	}
	if _, _, err := parseLink("vless://11111111-2222-3333-4444-555555555555@h.example.com:443?encryption=ss#X"); err == nil {
		t.Error("vless with foreign encryption must fail")
	}
}
