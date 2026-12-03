package routing

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// URI link parsers for the VPN page: each supported scheme converts to a
// mihomo proxy map. Conversion table (link → mihomo fields):
//
//	vless:  uuid; security=tls|reality → tls (+reality-opts{public-key:pbk,
//	        short-id:sid}); sni/peer → servername; fp → client-fingerprint;
//	        flow; type → network (tcp|ws|grpc; ws-opts{path,headers.Host},
//	        grpc-opts{grpc-service-name}); allowInsecure → skip-cert-verify.
//	vmess:  base64-JSON {add,port,id,aid,scy,net,host,path,tls,sni,alpn,fp}
//	        → server,port,uuid,alterId,cipher,network,tls,servername,… (как vless).
//	trojan: password (userinfo); sni/peer → sni; allowInsecure →
//	        skip-cert-verify; type → network + ws/grpc opts, как у vless.
//	ss:     SIP002 (userinfo = base64(method:password)) и legacy
//	        (base64 целиком); plugin obfs-local → plugin:obfs {mode,host};
//	        v2ray-plugin → plugin:v2ray-plugin {mode,host,path,tls}.
//	hysteria2: auth (userinfo целиком) → password; sni; insecure →
//	        skip-cert-verify; obfs/obfs-password; pinSHA256 → fingerprint;
//	        mport → ports.
//	tuic:   uuid:password (userinfo); congestion_control →
//	        congestion-controller; udp_relay_mode → udp-relay-mode; alpn;
//	        allow_insecure → skip-cert-verify. Токен-форма v4 (без uuid) —
//	        честный отказ: mihomo-форма требует uuid+пароль.
//
// Неподдерживаемая схема или битая ссылка — не фатальна: запись помечается
// причиной (ParsedNode.Bad) и видна пользователю с ⚠, в конфиг не попадает.

// b64d decodes base64 in any common flavour (std/url, padded or not).
func b64d(s string) ([]byte, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, false
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, true
		}
	}
	// padded variants of the raw encodings
	if m := len(s) % 4; m != 0 {
		return b64d(s + strings.Repeat("=", 4-m))
	}
	return nil, false
}

// rawUserinfo extracts the decoded userinfo (before the last @ of the
// authority) verbatim: trojan/hysteria2 passwords are single strings that
// may contain ':' — url.User would split or re-escape them.
func rawUserinfo(raw string) string {
	i := strings.Index(raw, "://")
	if i < 0 {
		return ""
	}
	rest := raw[i+3:]
	end := len(rest)
	for _, sep := range []string{"/", "?", "#"} {
		if k := strings.Index(rest, sep); k >= 0 && k < end {
			end = k
		}
	}
	auth := rest[:end]
	at := strings.LastIndex(auth, "@")
	if at < 0 {
		return ""
	}
	ui := auth[:at]
	if dec, err := url.PathUnescape(ui); err == nil {
		return dec
	}
	return ui
}

func linkName(u *url.URL, fallback string) string {
	if u.Fragment != "" {
		return strings.TrimSpace(u.Fragment)
	}
	return fallback
}

func hostPort(u *url.URL) (string, int, error) {
	host := u.Hostname()
	port, err := strconv.Atoi(u.Port())
	if host == "" || err != nil || port < 1 || port > 65535 {
		return "", 0, fmt.Errorf("не указан сервер или порт")
	}
	return host, port, nil
}

func truthy(v string) bool { return v == "1" || strings.EqualFold(v, "true") }

func alpnList(v string) []string {
	if v == "" {
		return nil
	}
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// transportOpts fills ws/grpc options shared by vless/trojan from query params.
func transportOpts(px M, q url.Values) error {
	switch q.Get("type") {
	case "", "tcp":
		px["network"] = "tcp"
	case "ws":
		px["network"] = "ws"
		wo := M{}
		if p := q.Get("path"); p != "" {
			wo["path"] = p
		}
		if h := q.Get("host"); h != "" {
			wo["headers"] = M{"Host": h}
		}
		if len(wo) > 0 {
			px["ws-opts"] = wo
		}
	case "grpc":
		px["network"] = "grpc"
		if sn := q.Get("serviceName"); sn != "" {
			px["grpc-opts"] = M{"grpc-service-name": sn}
		}
	default:
		return fmt.Errorf("транспорт %s не поддерживается", q.Get("type"))
	}
	return nil
}

func parseVLESS(raw string) (M, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "", fmt.Errorf("битая ссылка")
	}
	host, port, err := hostPort(u)
	if err != nil {
		return nil, "", err
	}
	uuid := ""
	if u.User != nil {
		uuid = u.User.Username()
	}
	if uuid == "" {
		return nil, "", fmt.Errorf("нет uuid")
	}
	q := u.Query()
	if enc := q.Get("encryption"); enc != "" && enc != "none" {
		return nil, "", fmt.Errorf("шифрование %s не поддерживается", enc)
	}
	px := M{"type": "vless", "server": host, "port": port, "uuid": uuid, "udp": true}
	sec := q.Get("security")
	if sec == "tls" || sec == "reality" {
		px["tls"] = true
	}
	if sec == "reality" {
		ro := M{}
		if v := q.Get("pbk"); v != "" {
			ro["public-key"] = v
		}
		if v := q.Get("sid"); v != "" {
			ro["short-id"] = v
		}
		if len(ro) == 0 {
			return nil, "", fmt.Errorf("reality без публичного ключа (pbk)")
		}
		px["reality-opts"] = ro
	}
	if sni := q.Get("sni"); sni != "" {
		px["servername"] = sni
	} else if peer := q.Get("peer"); peer != "" {
		px["servername"] = peer
	}
	if f := q.Get("flow"); f != "" {
		px["flow"] = f
	}
	if fp := q.Get("fp"); fp != "" {
		px["client-fingerprint"] = fp
	}
	if a := alpnList(q.Get("alpn")); a != nil {
		px["alpn"] = a
	}
	if truthy(q.Get("allowInsecure")) {
		px["skip-cert-verify"] = true
	}
	if err := transportOpts(px, q); err != nil {
		return nil, "", err
	}
	px["name"] = linkName(u, net.JoinHostPort(host, strconv.Itoa(port)))
	return px, px["name"].(string), nil
}

type vmessJSON struct {
	Ps   string `json:"ps"`
	Add  string `json:"add"`
	Port any    `json:"port"`
	ID   string `json:"id"`
	Aid  any    `json:"aid"`
	Scy  string `json:"scy"`
	Net  string `json:"net"`
	Type string `json:"type"`
	Host string `json:"host"`
	Path string `json:"path"`
	TLS  string `json:"tls"`
	SNI  string `json:"sni"`
	Alpn string `json:"alpn"`
	Fp   string `json:"fp"`
}

func anyInt(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		return int(x), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil
	}
	return 0, false
}

func parseVMess(raw string) (M, string, error) {
	payload := strings.TrimPrefix(raw, "vmess://")
	b, ok := b64d(payload)
	if !ok {
		return nil, "", fmt.Errorf("битая ссылка (не base64)")
	}
	var v vmessJSON
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, "", fmt.Errorf("битая ссылка (не JSON)")
	}
	port, ok := anyInt(v.Port)
	if v.Add == "" || !ok || port < 1 || port > 65535 {
		return nil, "", fmt.Errorf("не указан сервер или порт")
	}
	if v.ID == "" {
		return nil, "", fmt.Errorf("нет uuid")
	}
	aid, _ := anyInt(v.Aid)
	cipher := v.Scy
	if cipher == "" {
		cipher = "auto"
	}
	px := M{"type": "vmess", "server": v.Add, "port": port, "uuid": v.ID,
		"alterId": aid, "cipher": cipher, "udp": true}
	netw := v.Net
	if netw == "" {
		netw = "tcp"
	}
	px["network"] = netw
	switch netw {
	case "ws":
		wo := M{}
		if v.Path != "" {
			wo["path"] = v.Path
		}
		if v.Host != "" {
			wo["headers"] = M{"Host": v.Host}
		}
		if len(wo) > 0 {
			px["ws-opts"] = wo
		}
	case "grpc":
		if v.Path != "" {
			px["grpc-opts"] = M{"grpc-service-name": v.Path}
		}
	case "tcp", "http", "h2":
	default:
		return nil, "", fmt.Errorf("сеть %s не поддерживается", netw)
	}
	if v.TLS == "tls" {
		px["tls"] = true
	}
	if v.SNI != "" {
		px["servername"] = v.SNI
	}
	if a := alpnList(v.Alpn); a != nil {
		px["alpn"] = a
	}
	if v.Fp != "" {
		px["client-fingerprint"] = v.Fp
	}
	name := strings.TrimSpace(v.Ps)
	if name == "" {
		name = net.JoinHostPort(v.Add, strconv.Itoa(port))
	}
	px["name"] = name
	return px, name, nil
}

func parseTrojan(raw string) (M, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "", fmt.Errorf("битая ссылка")
	}
	host, port, err := hostPort(u)
	if err != nil {
		return nil, "", err
	}
	pass := rawUserinfo(raw)
	if pass == "" {
		return nil, "", fmt.Errorf("нет пароля")
	}
	q := u.Query()
	px := M{"type": "trojan", "server": host, "port": port, "password": pass, "udp": true}
	if sni := q.Get("sni"); sni != "" {
		px["sni"] = sni
	} else if peer := q.Get("peer"); peer != "" {
		px["sni"] = peer
	}
	if truthy(q.Get("allowInsecure")) || truthy(q.Get("allow_insecure")) {
		px["skip-cert-verify"] = true
	}
	if a := alpnList(q.Get("alpn")); a != nil {
		px["alpn"] = a
	}
	if err := transportOpts(px, q); err != nil {
		return nil, "", err
	}
	px["name"] = linkName(u, net.JoinHostPort(host, strconv.Itoa(port)))
	return px, px["name"].(string), nil
}

func parseSS(raw string) (M, string, error) {
	body := strings.TrimPrefix(raw, "ss://")
	name := ""
	if i := strings.Index(body, "#"); i >= 0 {
		if dec, err := url.PathUnescape(body[i+1:]); err == nil {
			name = strings.TrimSpace(dec)
		}
		body = body[:i]
	}
	query := ""
	if i := strings.Index(body, "?"); i >= 0 {
		query = body[i+1:]
		body = body[:i]
	}
	body = strings.TrimSuffix(body, "/")
	var method, password, hostport string
	if at := strings.LastIndex(body, "@"); at >= 0 {
		ui, hp := body[:at], body[at+1:]
		if b, ok := b64d(ui); ok && strings.Contains(string(b), ":") {
			mp := strings.SplitN(string(b), ":", 2)
			method, password = mp[0], mp[1]
		} else if dec, err := url.PathUnescape(ui); err == nil && strings.Contains(dec, ":") {
			mp := strings.SplitN(dec, ":", 2)
			method, password = mp[0], mp[1]
		} else {
			return nil, "", fmt.Errorf("не разобрать метод и пароль")
		}
		hostport = hp
	} else {
		b, ok := b64d(body)
		if !ok {
			return nil, "", fmt.Errorf("битая ссылка (не base64)")
		}
		s := string(b)
		at := strings.LastIndex(s, "@")
		if at < 0 {
			return nil, "", fmt.Errorf("не разобрать ссылку")
		}
		mp := strings.SplitN(s[:at], ":", 2)
		if len(mp) != 2 {
			return nil, "", fmt.Errorf("не разобрать метод и пароль")
		}
		method, password, hostport = mp[0], mp[1], s[at+1:]
	}
	host, ps, err := net.SplitHostPort(hostport)
	if err != nil {
		return nil, "", fmt.Errorf("не указан сервер или порт")
	}
	port, err := strconv.Atoi(ps)
	if err != nil || port < 1 || port > 65535 {
		return nil, "", fmt.Errorf("не указан сервер или порт")
	}
	if method == "" {
		return nil, "", fmt.Errorf("нет метода шифрования")
	}
	px := M{"type": "ss", "server": host, "port": port, "cipher": method, "password": password, "udp": true}
	if query != "" {
		if qv, err := url.ParseQuery(query); err == nil {
			if pl := qv.Get("plugin"); pl != "" {
				parts := strings.Split(pl, ";")
				opts := M{}
				for _, kv := range parts[1:] {
					if k, v, ok := strings.Cut(kv, "="); ok {
						opts[k] = v
					}
				}
				switch parts[0] {
				case "obfs-local", "obfs":
					px["plugin"] = "obfs"
					po := M{}
					if v, ok := opts["obfs"]; ok {
						po["mode"] = v
					}
					if v, ok := opts["obfs-host"]; ok {
						po["host"] = v
					}
					px["plugin-opts"] = po
				case "v2ray-plugin":
					px["plugin"] = "v2ray-plugin"
					po := M{"mode": "websocket"}
					for k, v := range opts {
						po[k] = v
					}
					if _, ok := opts["tls"]; ok {
						po["tls"] = true
					}
					px["plugin-opts"] = po
				default:
					return nil, "", fmt.Errorf("плагин %s не поддерживается", parts[0])
				}
			}
		}
	}
	if name == "" {
		name = net.JoinHostPort(host, ps)
	}
	px["name"] = name
	return px, name, nil
}

func parseHysteria2(raw string) (M, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "", fmt.Errorf("битая ссылка")
	}
	host, port, err := hostPort(u)
	if err != nil {
		return nil, "", err
	}
	auth := rawUserinfo(raw)
	if auth == "" {
		return nil, "", fmt.Errorf("нет пароля")
	}
	q := u.Query()
	px := M{"type": "hysteria2", "server": host, "port": port, "password": auth, "udp": true}
	if sni := q.Get("sni"); sni != "" {
		px["sni"] = sni
	}
	if truthy(q.Get("insecure")) {
		px["skip-cert-verify"] = true
	}
	if ob := q.Get("obfs"); ob != "" {
		if ob != "salamander" {
			return nil, "", fmt.Errorf("obfs %s не поддерживается", ob)
		}
		px["obfs"] = ob
		if op := q.Get("obfs-password"); op != "" {
			px["obfs-password"] = op
		}
	}
	if pin := q.Get("pinSHA256"); pin != "" {
		px["fingerprint"] = pin
	}
	if mp := q.Get("mport"); mp != "" {
		px["ports"] = mp
	}
	if v := q.Get("up"); v != "" {
		px["up"] = v
	}
	if v := q.Get("down"); v != "" {
		px["down"] = v
	}
	px["name"] = linkName(u, net.JoinHostPort(host, strconv.Itoa(port)))
	return px, px["name"].(string), nil
}

func parseTUIC(raw string) (M, string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, "", fmt.Errorf("битая ссылка")
	}
	host, port, err := hostPort(u)
	if err != nil {
		return nil, "", err
	}
	if u.User == nil {
		return nil, "", fmt.Errorf("нет uuid и пароля")
	}
	uuid := u.User.Username()
	pass, hasPass := u.User.Password()
	if uuid == "" || !hasPass {
		return nil, "", fmt.Errorf("нужны uuid и пароль (форма по токену не поддерживается)")
	}
	q := u.Query()
	px := M{"type": "tuic", "server": host, "port": port, "uuid": uuid, "password": pass, "udp": true}
	if sni := q.Get("sni"); sni != "" {
		px["sni"] = sni
	}
	if cc := q.Get("congestion_control"); cc != "" {
		px["congestion-controller"] = cc
	}
	if um := q.Get("udp_relay_mode"); um != "" {
		px["udp-relay-mode"] = um
	}
	if a := alpnList(q.Get("alpn")); a != nil {
		px["alpn"] = a
	}
	if truthy(q.Get("allow_insecure")) || truthy(q.Get("allowInsecure")) {
		px["skip-cert-verify"] = true
	}
	if truthy(q.Get("disable_sni")) {
		px["disable-sni"] = true
	}
	px["name"] = linkName(u, net.JoinHostPort(host, strconv.Itoa(port)))
	return px, px["name"].(string), nil
}

// parseLink converts one proxy URI into a mihomo proxy map.
func parseLink(line string) (M, string, error) {
	scheme, _, _ := strings.Cut(line, "://")
	switch strings.ToLower(scheme) {
	case "vless":
		return parseVLESS(line)
	case "vmess":
		return parseVMess(line)
	case "trojan":
		return parseTrojan(line)
	case "ss":
		return parseSS(line)
	case "hysteria2", "hy2":
		return parseHysteria2(line)
	case "tuic":
		return parseTUIC(line)
	}
	return nil, "", fmt.Errorf("протокол %s пока не поддерживается страницей VPN", scheme)
}
