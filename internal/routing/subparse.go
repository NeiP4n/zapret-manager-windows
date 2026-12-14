package routing

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// ParsedNode is one subscription entry after conversion: either a ready
// mihomo proxy map (Proxy != nil) or a visible problem (Bad != "") — bad
// entries never reach the generated config but are shown to the user with
// the reason, never dropped silently.
type ParsedNode struct {
	Name    string  `json:"name"`
	Country Country `json:"country"`
	Proxy   M       `json:"proxy,omitempty"`
	Bad     string  `json:"bad,omitempty"`
}

type ParseResult struct {
	Kind  string       `json:"kind"` // clash | links
	Nodes []ParsedNode `json:"nodes"`
	Good  int          `json:"good"`
}

// validServerAddress rejects malformed single-label values such as "120".
// Public VPN endpoints must be IP addresses or fully qualified DNS names;
// accepting a bare label postpones the error until Zapret policy apply.
func validServerAddress(value string) bool {
	host := strings.TrimSpace(serverHost(value))
	if net.ParseIP(host) != nil {
		return true
	}
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if !strings.Contains(host, ".") || strings.ContainsAny(host, "_/ ") {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

const maxNodesPerSub = 500

// junkName marks provider service lines disguised as nodes ("Осталось:
// 10 ГБ", "Подписка истекает"…): they are not servers, must not pollute
// the auto group, and are shown as problems with this reason.
var junkPatterns = []string{
	"осталось", "истека", "истёк", "истек", "трафик", "срок действия",
	"обновить подписку", "обнови подписку", "официальный сайт", "наш сайт",
	"expire", "expiring", "traffic left",
}

func junkName(name string) bool {
	low := strings.ToLower(name)
	for _, p := range junkPatterns {
		if strings.Contains(low, p) {
			return true
		}
	}
	return false
}

var clashProxiesRx = regexp.MustCompile(`(?m)^proxies\s*:`)

// ParseSubscription detects the format (Clash YAML / base64 / plain links,
// including base64-wrapped YAML) and converts everything it can.
func ParseSubscription(body string) (ParseResult, error) {
	return parseSub(body, 0)
}

func parseSub(body string, depth int) (ParseResult, error) {
	t := strings.TrimSpace(body)
	if t == "" {
		return ParseResult{}, fmt.Errorf("пустая подписка")
	}
	if clashProxiesRx.MatchString(t) {
		return parseClash(t)
	}
	if strings.Contains(t, "://") {
		return parseLinks(t)
	}
	if depth == 0 {
		compact := strings.Join(strings.Fields(t), "")
		if b, ok := b64d(compact); ok {
			return parseSub(string(b), depth+1)
		}
	}
	return ParseResult{}, fmt.Errorf("не удалось распознать подписку: это не Clash-конфигурация и не список ссылок")
}

func finishNodes(kind string, nodes []ParsedNode) ParseResult {
	if len(nodes) > maxNodesPerSub {
		nodes = append(nodes[:maxNodesPerSub], ParsedNode{
			Name: "…", Country: UnknownCountry,
			Bad: fmt.Sprintf("показаны первые %d серверов — остальные пропущены", maxNodesPerSub),
		})
	}
	good := 0
	for _, n := range nodes {
		if n.Bad == "" {
			good++
		}
	}
	return ParseResult{Kind: kind, Nodes: nodes, Good: good}
}

// ---------------- Clash YAML ----------------

// clashTypes are the outbound types mihomo itself understands; anything
// else in a subscription is marked bad per-entry instead of failing the
// whole generated config at mihomo -t.
var clashTypes = map[string]bool{
	"ss": true, "vmess": true, "vless": true, "trojan": true,
	"hysteria": true, "hysteria2": true, "tuic": true, "wireguard": true,
	"socks5": true, "http": true, "snell": true, "anytls": true, "ssh": true,
}

func yamlStr(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func yamlPort(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, x > 0 && x <= 65535
	case int64:
		return int(x), x > 0 && x <= 65535
	case float64:
		return int(x), x > 0 && x <= 65535
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil && n > 0 && n <= 65535
	}
	return 0, false
}

func parseClash(t string) (ParseResult, error) {
	var doc struct {
		Proxies []map[string]any `yaml:"proxies"`
	}
	if err := yaml.Unmarshal([]byte(t), &doc); err != nil {
		return ParseResult{}, fmt.Errorf("не удалось разобрать Clash-конфигурацию: %v", firstLine(err.Error()))
	}
	if len(doc.Proxies) == 0 {
		return ParseResult{}, fmt.Errorf("в Clash-конфигурации нет серверов (пустой список proxies)")
	}
	var nodes []ParsedNode
	for _, raw := range doc.Proxies {
		name := yamlStr(raw["name"])
		typ := yamlStr(raw["type"])
		bad := ""
		switch {
		case name == "":
			bad, name = "нет имени сервера", "без имени"
		case junkName(name):
			bad = "служебная строка провайдера, не сервер"
		case !clashTypes[typ]:
			bad = fmt.Sprintf("тип %s не поддерживается", typ)
		default:
			port, ok := yamlPort(raw["port"])
			if yamlStr(raw["server"]) == "" || !ok {
				bad = "не указан сервер или порт"
			} else if !validServerAddress(yamlStr(raw["server"])) {
				bad = "неверный адрес сервера"
			} else {
				raw["port"] = port // coerce "443" → 443, mihomo is strict
			}
		}
		n := ParsedNode{Name: name, Country: CountryOf(name)}
		if bad != "" {
			n.Bad = bad
		} else {
			n.Proxy = raw
		}
		nodes = append(nodes, n)
	}
	return finishNodes("clash", nodes), nil
}

func firstLine(s string) string {
	if i := strings.Index(s, "\n"); i >= 0 {
		return s[:i]
	}
	return s
}

// ---------------- plain / base64 link lists ----------------

func parseLinks(t string) (ParseResult, error) {
	var nodes []ParsedNode
	for _, line := range strings.Split(t, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || !strings.Contains(line, "://") {
			continue
		}
		px, name, err := parseLink(line)
		n := ParsedNode{Name: name, Country: CountryOf(name)}
		switch {
		case err != nil:
			n.Bad = err.Error()
			if n.Name == "" {
				n.Name = linkDisplayName(line)
				n.Country = CountryOf(n.Name)
			}
		case junkName(name):
			n.Bad = "служебная строка провайдера, не сервер"
		case !validServerAddress(fmt.Sprint(px["server"])):
			n.Bad = "неверный адрес сервера"
		default:
			n.Proxy = px
		}
		nodes = append(nodes, n)
	}
	if len(nodes) == 0 {
		return ParseResult{}, fmt.Errorf("в подписке нет ни одной ссылки на сервер")
	}
	return finishNodes("links", nodes), nil
}

// linkDisplayName names an unparseable line by its fragment or scheme.
func linkDisplayName(line string) string {
	if i := strings.Index(line, "#"); i >= 0 && i+1 < len(line) {
		if dec, err := decodeFragment(line[i+1:]); err == nil && dec != "" {
			return dec
		}
	}
	scheme, _, _ := strings.Cut(line, "://")
	return scheme + "://…"
}

func decodeFragment(s string) (string, error) {
	dec, err := url.PathUnescape(s)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(dec), nil
}
