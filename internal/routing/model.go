// Package routing is the selective-VPN engine behind the Steer, Forkozz and Mixomo pages.
// The router uses sing-box/mihomo + nftables; on Windows a single mihomo instance in TUN mode
// does the steering: Forkozz sections and Steer WARP tunnels are compiled into one generated
// config, Mixomo replaces it with the user's own config.
package routing

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/astra"
)

const itdRaw = "https://raw.githubusercontent.com/itdoginfo/allow-domains/main"

// Service is one service list: an itdoginfo category or an entry of an
// external lists.json catalog (Tachyon slot / «Мои списки»).
type Service struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Domains string `json:"-"`
	Subnets string `json:"-"`
	Source  string `json:"source,omitempty"` // "itdoginfo" or the catalog title
}

var Services = []Service{
	{"russia_inside", "Россия: заблокированные внутри", itdRaw + "/Russia/inside-raw.lst", "", "itdoginfo"},
	{"russia_outside", "Россия: недоступные снаружи", itdRaw + "/Russia/outside-raw.lst", "", "itdoginfo"},
	{"ukraine_inside", "Украина: заблокированные", itdRaw + "/Ukraine/inside-raw.lst", "", "itdoginfo"},
	{"geoblock", "Геоблок (сервисы, закрывшие РФ)", itdRaw + "/Categories/geoblock.lst", "", "itdoginfo"},
	{"block", "Заблокированные (РКН)", itdRaw + "/Categories/block.lst", "", "itdoginfo"},
	{"porn", "18+", itdRaw + "/Categories/porn.lst", "", "itdoginfo"},
	{"news", "Новости", itdRaw + "/Categories/news.lst", "", "itdoginfo"},
	{"anime", "Аниме", itdRaw + "/Categories/anime.lst", "", "itdoginfo"},
	{"hodca", "HODCA", itdRaw + "/Categories/hodca.lst", "", "itdoginfo"},
	{"youtube", "YouTube", itdRaw + "/Services/youtube.lst", "", "itdoginfo"},
	{"hdrezka", "HDrezka", itdRaw + "/Services/hdrezka.lst", "", "itdoginfo"},
	{"tiktok", "TikTok", itdRaw + "/Services/tiktok.lst", "", "itdoginfo"},
	{"google_ai", "Google AI (Gemini)", itdRaw + "/Services/google_ai.lst", "", "itdoginfo"},
	{"google_play", "Google Play", itdRaw + "/Services/google_play.lst", "", "itdoginfo"},
	{"google_meet", "Google Meet", itdRaw + "/Services/google_meet.lst", itdRaw + "/Subnets/IPv4/google_meet.lst", "itdoginfo"},
	{"discord", "Discord", itdRaw + "/Services/discord.lst", itdRaw + "/Subnets/IPv4/discord.lst", "itdoginfo"},
	{"meta", "Meta (Instagram, Facebook, WhatsApp)", itdRaw + "/Services/meta.lst", itdRaw + "/Subnets/IPv4/meta.lst", "itdoginfo"},
	{"twitter", "X / Twitter", itdRaw + "/Services/twitter.lst", itdRaw + "/Subnets/IPv4/twitter.lst", "itdoginfo"},
	{"telegram", "Telegram", itdRaw + "/Services/telegram.lst", itdRaw + "/Subnets/IPv4/telegram.lst", "itdoginfo"},
	{"roblox", "Roblox", itdRaw + "/Services/roblox.lst", itdRaw + "/Subnets/IPv4/roblox.lst", "itdoginfo"},
	{"cloudflare", "Cloudflare", itdRaw + "/Services/cloudflare.lst", itdRaw + "/Subnets/IPv4/cloudflare.lst", "itdoginfo"},
	{"cloudfront", "CloudFront", itdRaw + "/Services/cloudfront.lst", itdRaw + "/Subnets/IPv4/cloudfront.lst", "itdoginfo"},
	{"digitalocean", "DigitalOcean", itdRaw + "/Services/digitalocean.lst", itdRaw + "/Subnets/IPv4/digitalocean.lst", "itdoginfo"},
	{"hetzner", "Hetzner", itdRaw + "/Services/hetzner.lst", itdRaw + "/Subnets/IPv4/hetzner.lst", "itdoginfo"},
	{"ovh", "OVH", itdRaw + "/Services/ovh.lst", itdRaw + "/Subnets/IPv4/ovh.lst", "itdoginfo"},
}

func serviceByID(id string) (Service, bool) {
	for _, s := range Services {
		if s.ID == id {
			s.Source = "itdoginfo"
			return s, true
		}
	}
	for _, it := range loadCatalogItems() {
		if it.ID == id {
			return Service{ID: it.ID, Title: it.Title, Source: catalogTitle(it.Source), Domains: it.Domains, Subnets: it.Subnets}, true
		}
	}
	return Service{}, false
}

// allServices is the built-in itdoginfo catalog plus every cached catalog entry.
func allServices() []Service {
	out := make([]Service, 0, len(Services)+16)
	for _, s := range Services {
		s.Source = "itdoginfo"
		out = append(out, s)
	}
	for _, it := range loadCatalogItems() {
		out = append(out, Service{ID: it.ID, Title: it.Title, Source: catalogTitle(it.Source), Domains: it.Domains, Subnets: it.Subnets})
	}
	return out
}

// Section is a Forkozz routing section: what goes where.
type Section struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Enabled  bool     `json:"enabled"`
	Mode     string   `json:"mode"` // links | subscription | warp | interface
	Links    string   `json:"links"`
	SubURLs  string   `json:"sub_urls"`
	SubIv    string   `json:"sub_interval"`
	Filter   string   `json:"filter"`
	ExFilter string   `json:"exclude_filter"`
	Pinned   string   `json:"pinned"` // "" = auto (url-test)
	Iface    string   `json:"iface"`
	Services []string `json:"services"`
	Domains  string   `json:"domains"`
	Subnets  string   `json:"subnets"`
	ListURLs string   `json:"list_urls"`
	// Chain is the exit chain (router: «Через что выходить»): "" — direct,
	// "warp" — through the WARP group, otherwise the ID of another section
	// whose group this section's proxies dial through (mihomo dialer-proxy).
	Chain string `json:"chain"`
	// AutoExclude lists node names kept out of the auto (url-test) group
	// (router/Happ: «Убрать из Авто»); they stay selectable by hand.
	AutoExclude string `json:"auto_exclude"`
}

// Catalog is one external lists.json source of service lists: the built-in
// Tachyon slot or a user catalog («Мои списки»).
type Catalog struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
}

// ListItem is one parsed entry of a lists.json catalog, cached on disk.
type ListItem struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Domains string `json:"domains"`
	Subnets string `json:"subnets,omitempty"`
	Source  string `json:"source"` // catalog ID
}

// Steer: automatic free WARP tunnels for chosen services.
type Steer struct {
	Enabled  bool     `json:"enabled"`
	Tunnels  int      `json:"tunnels"`
	Services []string `json:"services"`
	Domains  string   `json:"domains"`
	Endpoint string   `json:"endpoint"`
	I1       string   `json:"i1"`
}

// Mixomo: the user's own mihomo config (or one generated from a subscription).
type Mixomo struct {
	Enabled     bool   `json:"enabled"`
	SubURL      string `json:"sub_url"`
	Filter      string `json:"filter"`
	ListPreset  string `json:"list_preset"`
	UI          bool   `json:"ui"`
	AutoRestart string `json:"auto_restart"` // "" | HH:MM
	WarpProxy   bool   `json:"warp_proxy"`
	LastRestart string `json:"last_restart"`
}

type Config struct {
	Astra      AstraSettings `json:"astra,omitzero"`
	desktop    *astra.Desktop
	Sections   []Section `json:"sections"`
	Steer      Steer     `json:"steer"`
	Mixomo     Mixomo    `json:"mixomo"`
	VPN        VPNConfig `json:"vpn"`
	Catalogs   []Catalog `json:"catalogs"`
	Exclude    string    `json:"exclude"`
	DNSMode    string    `json:"dns_mode"` // fake-ip | redir-host
	ListsIv    string    `json:"lists_interval"`
	Secret     string    `json:"secret"`
	CtrlPort   int       `json:"controller_port"`
	Version    string    `json:"version"`
	ListsAt    int64     `json:"lists_at"`
	ListsTryAt int64     `json:"lists_try_at"`
	// ListSrc records, per downloaded list file (base name without extension,
	// e.g. "sec1_ext0" or a service list id), the URL the file on disk was
	// fetched from. The cache check is "file exists AND its recorded source
	// is the current URL" — a changed URL in a section re-downloads despite
	// a live old file.
	ListSrc   map[string]string `json:"list_src,omitempty"`
	BlockQUIC bool              `json:"block_quic"`
	// TrafficMode is the default-route category (1.3.9): where traffic
	// goes when no bucket, section or Steer claims it. "" = not chosen
	// (legacy behaviour: MATCH,DIRECT, Zapret left as the user set it);
	// "vpn" | "direct" | "zapret" — the three plain-words options on
	// the VPN page. Direct overrides all managed routing and suppresses
	// Zapret without changing saved preferences. In VPN/Zapret modes
	// explicit buckets and sections precede the default. In supported
	// managed policies, active Zapret destinations precede VPN; Direct
	// exclusions still prevent their processing. Other protected VPN
	// selectors reject traffic when the VPN group is unavailable.
	TrafficMode string `json:"traffic_mode"`
	// ForeignVPNOff turns the foreign-VPN peace off (1.3.6, решение №11):
	// absent/false in old configs = peace ON (the right zero value, Р-6).
	ForeignVPNOff bool `json:"foreign_vpn_off"`
	// Foreign is the detection snapshot Generate consumes (Р-4). It is
	// NOT persisted in the routing KV — Restart fills it from
	// state/foreignvpn.json; tests construct it by hand.
	Foreign *ForeignSnapshot `json:"-"`
	// OwnEndpoints is the resolved IP set of the manager's own
	// tunnel endpoints (1.3.18), filled by Restart next to Foreign:
	// Generate puts it into tun.route-exclude-address so the tunnel
	// transport never routes into the tunnel itself. NOT persisted.
	OwnEndpoints []string `json:"-"`
}

var (
	kv = app.NewKV("routing")
	mu sync.Mutex
)

// TachyonCatalogID is the built-in Tachyon Lists source slot. The original
// ships Tachyon off by default; the catalog URL is filled in the panel
// (the Steer core that carries the upstream address is not part of the
// manager repo — see DECISIONS, П10).
const TachyonCatalogID = "tachyon"

func Load() Config {
	c, _ := loadChecked()
	return c
}

func loadChecked() (Config, error) {
	defaults := Config{DNSMode: "fake-ip", ListsIv: "1d", CtrlPort: 9097, Steer: Steer{Tunnels: 2, I1: "quic"}}
	c := defaults
	err := kv.LoadChecked(&c)
	if err != nil {
		c = defaults
	}
	if c.CtrlPort == 0 {
		c.CtrlPort = 9097
	}
	if c.Steer.Tunnels == 0 {
		c.Steer.Tunnels = 2
	}
	found := false
	for _, cat := range c.Catalogs {
		if cat.ID == TachyonCatalogID {
			found = true
		}
	}
	if !found {
		c.Catalogs = append([]Catalog{{ID: TachyonCatalogID, Title: "Tachyon Lists", Enabled: false}}, c.Catalogs...)
	}
	return c, err
}

func save(c Config) error { return kv.Save(&c) }

var (
	secIDRx  = regexp.MustCompile(`^s[0-9]{1,3}$`)
	schemeRx = regexp.MustCompile(`(?i)^(vless|vmess|trojan|ss|socks4|socks4a|socks5|hysteria2|hy2|tuic|wireguard|anytls)://\S+$`)
	domRx    = regexp.MustCompile(`^[a-z0-9*]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	cidrRx   = regexp.MustCompile(`^[0-9a-fA-F:.]+(/[0-9]{1,3})?$`)
)

func splitList(s string) []string {
	var out []string
	for _, l := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' || r == ' ' || r == '\t' }) {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

func normDomain(d string) string {
	d = strings.ToLower(strings.TrimSpace(d))
	if i := strings.Index(d, "://"); i >= 0 {
		d = d[i+3:]
	}
	d = strings.SplitN(d, "/", 2)[0]
	return strings.Trim(strings.TrimPrefix(d, "*."), ".")
}

// Validate checks a section the way netshift.uc cmd_set does.
func (s *Section) Validate() error {
	if !secIDRx.MatchString(s.ID) {
		return fmt.Errorf("неверный идентификатор секции")
	}
	if strings.TrimSpace(s.Name) == "" {
		s.Name = s.ID
	}
	switch s.Mode {
	case "links":
		links := splitLines(s.Links)
		if len(links) == 0 {
			return fmt.Errorf("«%s»: добавьте хотя бы одну ссылку vless:// / vmess:// / trojan:// / ss:// / hy2://", s.Name)
		}
		for _, l := range links {
			if !schemeRx.MatchString(l) {
				return fmt.Errorf("«%s»: не похоже на ссылку прокси: %.60s", s.Name, l)
			}
		}
	case "subscription":
		urls := splitList(s.SubURLs)
		if len(urls) == 0 || len(urls) > 10 {
			return fmt.Errorf("«%s»: укажите от 1 до 10 ссылок на подписку", s.Name)
		}
		for _, u := range urls {
			if !regexp.MustCompile(`^https?://[^ \t/]+`).MatchString(u) {
				return fmt.Errorf("«%s»: ссылка на подписку должна начинаться с http(s)://", s.Name)
			}
		}
	case "warp":
	case "interface":
		if strings.TrimSpace(s.Iface) == "" {
			return fmt.Errorf("«%s»: выберите сетевой интерфейс (например, туннель AmneziaWG)", s.Name)
		}
	default:
		return fmt.Errorf("«%s»: неизвестный способ подключения", s.Name)
	}
	for _, d := range splitList(s.Domains) {
		if !domRx.MatchString(normDomain(d)) {
			return fmt.Errorf("«%s»: не похоже на домен: %s", s.Name, d)
		}
	}
	for _, n := range splitList(s.Subnets) {
		if !cidrRx.MatchString(n) {
			return fmt.Errorf("«%s»: адрес или подсеть, например 203.0.113.0/24: %s", s.Name, n)
		}
	}
	for _, id := range s.Services {
		if _, ok := serviceByID(id); !ok {
			return fmt.Errorf("неизвестный сервис %s", id)
		}
	}
	return nil
}

func splitLines(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

// usedServices is the union of services referenced by enabled sections and Steer.
func (c Config) usedServices() []string {
	set := map[string]bool{}
	for _, s := range c.Sections {
		if s.Enabled {
			for _, id := range s.Services {
				set[id] = true
			}
		}
	}
	if c.Steer.Enabled {
		for _, id := range c.Steer.Services {
			set[id] = true
		}
	}
	var out []string
	for id := range set {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func newSectionID(c Config) string {
	for i := 1; ; i++ {
		id := fmt.Sprintf("s%d", i)
		free := true
		for _, s := range c.Sections {
			if s.ID == id {
				free = false
			}
		}
		if free {
			return id
		}
	}
}

func jsonPretty(v any) string {
	b, _ := json.MarshalIndent(v, "", "  ")
	return string(b) + "\n"
}
