// Package doh is the "DNS over HTTPS" page: provider choice, bootstrap DNS, forced DNS, and the
// switch of Windows network adapters to the local DoH proxy (or to native Windows 11 DoH).
package doh

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

type Provider struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	URL       string `json:"url"`
	Bootstrap string `json:"bootstrap,omitempty"`
	Kind      string `json:"kind,omitempty"`  // filtering variant: plain | safe | family (router: PROVIDERS v/k)
	Group     string `json:"group,omitempty"` // plain («Без подмены») | geo («С обходом геоблокировок»)
}

// Providers — the router's full catalog (ZapretManager_LuCI doh.js PROVIDERS + _doh_url_of/_doh_boot_of).
var Providers = []Provider{
	{"google", "Google", "https://dns.google/dns-query", "8.8.8.8,8.8.4.4,2001:4860:4860::8888,2001:4860:4860::8844", "plain", "plain"},
	{"cloudflare", "Cloudflare", "https://cloudflare-dns.com/dns-query", "1.1.1.1,1.0.0.1,2606:4700:4700::1111,2606:4700:4700::1001", "plain", "plain"},
	{"cloudflare_sec", "Cloudflare · Защита от угроз", "https://security.cloudflare-dns.com/dns-query", "1.1.1.2,1.0.0.2,2606:4700:4700::1112,2606:4700:4700::1002", "safe", "plain"},
	{"cloudflare_fam", "Cloudflare · Семейный фильтр", "https://family.cloudflare-dns.com/dns-query", "1.1.1.3,1.0.0.3,2606:4700:4700::1113,2606:4700:4700::1003", "family", "plain"},
	{"quad9_open", "Quad9 · Без фильтрации", "https://dns10.quad9.net/dns-query", "9.9.9.10,149.112.112.10,2620:fe::10,2620:fe::fe:10", "plain", "plain"},
	{"quad9", "Quad9 · Защита от угроз", "https://dns.quad9.net/dns-query", "9.9.9.9,149.112.112.112,2620:fe::fe,2620:fe::9", "safe", "plain"},
	{"controld", "Control D", "https://freedns.controld.com/p0", "76.76.2.0,76.76.10.0", "plain", "plain"},
	{"controld_sec", "Control D · Защита от угроз", "https://freedns.controld.com/p1", "76.76.2.1,76.76.10.1", "safe", "plain"},
	{"controld_fam", "Control D · Семейный фильтр", "https://freedns.controld.com/family", "76.76.2.4,76.76.10.4", "family", "plain"},
	{"dns4eu", "DNS4EU", "https://unfiltered.joindns4.eu/dns-query", "86.54.11.100,86.54.11.200", "plain", "plain"},
	{"dns4eu_sec", "DNS4EU · Защита от угроз", "https://protective.joindns4.eu/dns-query", "86.54.11.1,86.54.11.201", "safe", "plain"},
	{"dns4eu_fam", "DNS4EU · Семейный фильтр", "https://child.joindns4.eu/dns-query", "86.54.11.12,86.54.11.212", "family", "plain"},
	{"yandex", "Яндекс", "https://common.dot.dns.yandex.net/dns-query", "77.88.8.8,77.88.8.1", "plain", "plain"},
	{"yandex_safe", "Яндекс · Защита от угроз", "https://safe.dot.dns.yandex.net/dns-query", "77.88.8.88,77.88.8.2", "safe", "plain"},
	{"yandex_family", "Яндекс · Семейный фильтр", "https://family.dot.dns.yandex.net/dns-query", "77.88.8.7,77.88.8.3", "family", "plain"},
	{"xbox", "XBOX", "https://xbox-dns.ru/dns-query", "", "", "geo"},
	{"comss", "Comss", "https://dns.comss.one/dns-query", "", "", "geo"},
	{"dnsai", "DNS-AI", "https://dns.dns-ai.ru/dns-query", "", "", "geo"},
	{"bezmezhau", "Bezmezhau", "https://sync.bezmezhau.com/dns-query", "", "", "geo"},
	{"geohide_eu", "GeoHide EU", "https://eu.geohide.ru/dns-query", "", "", "geo"},
	{"geohide_us", "GeoHide US", "https://us.geohide.ru/dns-query", "", "", "geo"},
	{"malw", "MALW", "https://dns.malw.link/dns-query", "", "", "geo"},
	{"webshift", "WebShift", "https://d.webshiftvpn.ru/dns-query", "", "", "geo"},
	{"dagami", "Dagami", "https://dns.dagami.ru/dns-query", "", "", "geo"},
	{"magicdns", "MagicDNS", "https://dns.magicdns.ru/dns-query", "", "", "geo"},
	{"tamaev", "tamaev-gifts.xyz", "https://tamaev-gifts.xyz/dns-query", "", "", "geo"},
	{"zombiez", "zombiez.ru", "https://dns.zombiez.ru/dns-query", "", "", "geo"},
	{"wlrus", "wlrus.cfd", "https://dns.wlrus.cfd/dns-query", "", "", "geo"},
	{"magicinfo", "magicinfo.art", "https://api.magicinfo.art/dns-query", "", "", "geo"},
	{"quicbest", "quic.best", "https://w.quic.best/dns-query", "", "", "geo"},
}

// default bootstrap for providers without their own (https-dns-proxy default)
var defaultBoot = []string{"77.88.8.8", "1.1.1.1", "8.8.8.8"}

type Adapter struct {
	Idx     int    `json:"idx"`
	Name    string `json:"name"`
	Desc    string `json:"desc"`
	GUID    string `json:"guid"`
	Static4 string `json:"static4"`
	Static6 string `json:"static6"`
	Current string `json:"current,omitempty"`
}

// OwnServer is a user-added DoH server («Свои», router: doh_own, DOH_OWN_MAX).
type OwnServer struct {
	URL  string `json:"url"`
	Name string `json:"name,omitempty"`
}

const ownMax = 12 // router: DOH_OWN_MAX

type Config struct {
	Enabled   bool        `json:"enabled"`
	Provider  string      `json:"provider"` // server ref: catalog id or an own server's URL
	CustomURL string      `json:"custom_url,omitempty"`
	Mode      string      `json:"mode"` // proxy | windows
	Force     bool        `json:"force"`
	Bootstrap string      `json:"bootstrap"`
	Own       []OwnServer `json:"own,omitempty"`
	Failover  bool        `json:"failover"` // router: doh_failover fo
	Direct    bool        `json:"direct"`   // router: doh_failover direct (fall back to plain DNS)
	Chain     []string    `json:"chain,omitempty"`
	Saved     []Adapter   `json:"saved"`
	NativeIPs []string    `json:"native_ips"`
}

var (
	kv    = app.NewKV("doh")
	mu    sync.Mutex
	proxy *Proxy
	perr  string
)

// presetMoved maps DoH URLs whose service moved/closed to the catalog id that replaces them
// (router: _dns_preset_map; folder "addresses updated" migrations).
var presetMoved = []struct{ host, id string }{
	{"dns.bezmezhau.com", "bezmezhau"}, // → https://sync.bezmezhau.com/dns-query
	{"geohide.ru", "comss"},
	{"dns.geohide.ru", "comss"},
	{"api.magicdns.ru", "magicdns"}, // → https://dns.magicdns.ru/dns-query
	{"dns.zapret.moe", "comss"},
}

func load() Config {
	c, _ := loadChecked()
	return c
}

func loadChecked() (Config, error) {
	defaults := Config{Mode: "proxy", Provider: "cloudflare"}
	c := defaults
	if err := kv.LoadChecked(&c); err != nil {
		return defaults, err
	}
	if c.Mode == "" {
		c.Mode = "proxy"
	}
	migrate(&c)
	return c, nil
}

// migrate brings older configs to the current catalog/model, like the router's
// _doh_legacy_fix/_dns_preset_map: dead or moved servers are replaced, a custom URL that
// became built-in turns into the provider id, the legacy single custom URL joins «Свои».
func migrate(c *Config) {
	// Legacy single custom server → «Свои» + ref by URL.
	if c.Provider == "custom" {
		if c.CustomURL != "" {
			c.Own = ownAdd(c.Own, OwnServer{URL: c.CustomURL, Name: ownName(c.Own, c.CustomURL)})
			c.Provider = c.CustomURL
		} else {
			c.Provider = "cloudflare"
		}
	}
	// A selected URL whose service moved or became built-in → the catalog id.
	if isRefURL(c.Provider) {
		if id := movedOrCatalogID(c.Provider); id != "" {
			c.Provider = id
		}
	}
	// Provider gone from the catalog (e.g. geohide_ru): fall back to the default,
	// otherwise Apply fails and an enabled DoH stays dead.
	if !isRefURL(c.Provider) {
		if _, ok := providerByID(c.Provider); !ok {
			c.Provider = "cloudflare"
		}
	}
	// «Свои» entries that are now built-in (or moved) are dropped — the catalog wins,
	// and a chain entry pointing at such a URL is rewritten to the id (router: _doh_own_dedup).
	var own []OwnServer
	for _, o := range c.Own {
		if id := movedOrCatalogID(o.URL); id != "" {
			c.Chain = chainReplace(c.Chain, o.URL, id, c.Provider)
			continue
		}
		own = ownAdd(own, o)
	}
	c.Own = own
	c.Chain = validChain(c.Chain, c.Provider)
}

func save(c Config) { _ = kv.Save(&c) }

func providerByID(id string) (Provider, bool) {
	for _, p := range Providers {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

// exactCatalogID returns the catalog id whose built-in address is exactly this URL.
func exactCatalogID(u string) string {
	for _, p := range Providers {
		if p.URL == u {
			return p.ID
		}
	}
	return ""
}

// providerOfURL mirrors the router's _doh_provider_of: which catalog provider a URL belongs to.
// Family variants differ by subdomain or path, so an exact URL match decides; the IP-addressed
// forms of Cloudflare/Google are recognized by host.
func providerOfURL(u string) string {
	if id := exactCatalogID(u); id != "" {
		return id
	}
	switch urlHost(u) {
	case "1.1.1.1", "1.0.0.1":
		return "cloudflare"
	case "8.8.8.8", "8.8.4.4":
		return "google"
	}
	return ""
}

// movedOrCatalogID returns the catalog id for a URL that is exactly a built-in address or
// a moved one (router: _doh_own_dedup compares full URLs — IP forms of a provider stay own).
func movedOrCatalogID(u string) string {
	h := urlHost(u)
	for _, m := range presetMoved {
		if h == m.host {
			return m.id
		}
	}
	return exactCatalogID(u)
}

func urlHost(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return strings.ToLower(p.Hostname())
}

func isRefURL(ref string) bool { return strings.HasPrefix(ref, "https://") }

// validRef reports whether ref names a usable server: a catalog id or a well-formed
// https URL (router: _doh_url_of acceptance, ≤200 chars).
var refURLRx = regexp.MustCompile(`^https://[A-Za-z0-9.-]+\.[A-Za-z0-9-]+(:[0-9]{1,5})?(/[A-Za-z0-9._~%/+=&?-]*)?$`)

func validRef(ref string) bool {
	if _, ok := providerByID(ref); ok {
		return true
	}
	return isRefURL(ref) && len(ref) <= 200 && refURLRx.MatchString(ref)
}

// urlOfRef resolves a server ref to its DoH URL.
func urlOfRef(ref string) string {
	if p, ok := providerByID(ref); ok {
		return p.URL
	}
	if isRefURL(ref) {
		return ref
	}
	return ""
}

// nameOfRef is the display name of a server ref (router: _doh_name).
func (c Config) nameOfRef(ref string) string {
	if p, ok := providerByID(ref); ok {
		return p.Title
	}
	if isRefURL(ref) {
		if n := ownName(c.Own, ref); n != "" {
			return n
		}
		return urlHost(ref)
	}
	return ref
}

func ownName(own []OwnServer, u string) string {
	for _, o := range own {
		if o.URL == u {
			return o.Name
		}
	}
	return ""
}

func ownAdd(own []OwnServer, o OwnServer) []OwnServer {
	for i, x := range own {
		if x.URL == o.URL {
			if o.Name != "" {
				own[i].Name = o.Name
			}
			return own
		}
	}
	return append(own, o)
}

// validChain normalizes a failover chain like doh_failover_set: known refs only,
// the preferred server and duplicates dropped, at most 3 entries.
func validChain(chain []string, pref string) []string {
	var out []string
	for _, id := range chain {
		if len(out) >= 3 {
			break
		}
		if id == "" || id == pref || !validRef(id) {
			continue
		}
		dup := false
		for _, x := range out {
			dup = dup || x == id
		}
		if !dup {
			out = append(out, id)
		}
	}
	return out
}

func chainReplace(chain []string, from, to, pref string) []string {
	for i, id := range chain {
		if id == from {
			chain[i] = to
		}
	}
	return validChain(chain, pref)
}

func (c Config) url() string { return urlOfRef(c.Provider) }

// dohDefaultDomains mirrors the router's ZO_DOH_DEF fallback set.
const dohDefaultDomains = "cloudflare-dns.com,dns.google,dns.comss.one,dns.quad9.net"

// StrategyDomains returns the resolver hostnames for the #DoH block in the zapret strategy
// (router: _zo_doh_doms over _zo_doh_hosts): the host of the server DNS currently goes
// through, plus — when failover is on — the preferred server and the chain, deduplicated
// with subdomain-of-another hosts dropped. Anything unusable falls back to the default set.
func StrategyDomains() string {
	c := load()
	refs := []string{effectiveRef(c)}
	if c.Failover || c.Direct {
		refs = append(refs, c.Provider)
		refs = append(refs, c.Chain...)
	}
	var hosts []string
	for _, ref := range refs {
		h := urlHost(urlOfRef(ref))
		if !validDohHost(h) {
			continue
		}
		dup := false
		for _, x := range hosts {
			dup = dup || x == h
		}
		if !dup {
			hosts = append(hosts, h)
		}
	}
	// Router rule: a host that is a subdomain of another listed host is dropped.
	var out []string
	for i, h := range hosts {
		sub := false
		for j, o := range hosts {
			if i != j && strings.HasSuffix(h, "."+o) {
				sub = true
			}
		}
		if !sub {
			out = append(out, h)
		}
	}
	if len(out) == 0 {
		return dohDefaultDomains
	}
	return strings.Join(out, ",")
}

// effectiveRef is the server DNS actually goes through: the failover state's active
// server when one is set (and still valid), otherwise the configured provider.
func effectiveRef(c Config) string {
	st := loadState()
	if st.Active != "" && validRef(st.Active) && urlOfRef(st.Active) != "" {
		return st.Active
	}
	return c.Provider
}

// validDohHost mirrors the router's host check: [a-z0-9.-] with at least one letter.
func validDohHost(h string) bool {
	if h == "" {
		return false
	}
	letter := false
	for _, r := range h {
		switch {
		case r >= 'a' && r <= 'z':
			letter = true
		case r >= '0' && r <= '9' || r == '.' || r == '-':
		default:
			return false
		}
	}
	return letter
}

func (c Config) bootstrap() []string { return c.bootstrapFor(c.Provider) }

// bootstrapFor resolves the effective bootstrap list for a server ref: the user's custom
// list wins, then the provider's own (by id, or by the URL's catalog owner), then the default.
func (c Config) bootstrapFor(ref string) []string {
	src := c.Bootstrap
	if src == "" {
		id := ref
		if isRefURL(ref) {
			id = providerOfURL(ref)
		}
		if p, ok := providerByID(id); ok {
			src = p.Bootstrap
		}
	}
	var out []string
	for _, ip := range strings.FieldsFunc(src, func(r rune) bool { return r == ',' || r == ';' || r == ' ' }) {
		if pi := net.ParseIP(ip); pi != nil && pi.To4() != nil {
			out = append(out, ip)
		}
	}
	if len(out) == 0 {
		out = defaultBoot
	}
	return out
}

// ---------------- Bootstrap DNS card (router: doh_boot_check) ----------------

type BootEntry struct {
	IP string `json:"ip"`
	OK bool   `json:"ok"`
}

// BootCheckInfo is the panel's Bootstrap DNS card: which plain-DNS servers resolve the
// DoH server's own hostname, and whether each of them answers.
type BootCheckInfo struct {
	Need    bool        `json:"need"`
	Host    string      `json:"host"`
	Src     string      `json:"src"` // custom | provider | default
	Running bool        `json:"running"`
	OK      int         `json:"ok"`
	Total   int         `json:"total"`
	List    []BootEntry `json:"list"`
}

var (
	bootMu    sync.Mutex
	bootCache struct {
		at   time.Time
		key  string
		info BootCheckInfo
	}
)

// BootCheck probes every effective bootstrap server for the active DoH host
// (router: _doh_boot_live). Results are cached for 30 s — the panel polls status.
func BootCheck(force bool) BootCheckInfo {
	c, err := loadChecked()
	if err != nil || (!force && (!c.Enabled || c.Mode == "windows")) {
		return BootCheckInfo{}
	}
	ref := effectiveRef(c)
	host := urlHost(urlOfRef(ref))
	src := "default"
	if c.Bootstrap != "" {
		src = "custom"
	} else {
		id := ref
		if isRefURL(ref) {
			id = providerOfURL(ref)
		}
		if p, ok := providerByID(id); ok && p.Bootstrap != "" {
			src = "provider"
		}
	}
	running := false
	mu.Lock()
	running = proxy != nil
	mu.Unlock()
	if ip := net.ParseIP(host); ip != nil || host == "" {
		return BootCheckInfo{Need: false, Host: host, Src: src, Running: running}
	}
	boots := c.bootstrapFor(ref)
	if len(boots) > 8 {
		boots = boots[:8]
	}
	key := host + "|" + strings.Join(boots, ",")
	bootMu.Lock()
	if !force && time.Since(bootCache.at) < 30*time.Second && bootCache.key == key {
		info := bootCache.info
		bootMu.Unlock()
		info.Running = running
		return info
	}
	bootMu.Unlock()
	info := BootCheckInfo{Need: true, Host: host, Src: src, Running: running, Total: len(boots)}
	oks := make([]bool, len(boots))
	var wg sync.WaitGroup
	for i, b := range boots {
		wg.Add(1)
		go func(i int, b string) {
			defer wg.Done()
			oks[i] = bootAlive(host, b)
		}(i, b)
	}
	wg.Wait()
	for i, b := range boots {
		info.List = append(info.List, BootEntry{IP: b, OK: oks[i]})
		if oks[i] {
			info.OK++
		}
	}
	bootMu.Lock()
	bootCache.at, bootCache.key, bootCache.info = time.Now(), key, info
	bootMu.Unlock()
	return info
}

// bootAlive asks one plain-DNS server for the host's A records (router: _doh_boot_live).
func bootAlive(host, server string) bool {
	r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "udp", net.JoinHostPort(server, "53"))
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	addrs, err := r.LookupIP(ctx, "ip4", host)
	return err == nil && len(addrs) > 0
}

// bootstrapAuto reports whether the bootstrap list for ref comes from the catalog/default
// rather than the user's custom setting (the router retries without it when DNS stays dead).
func (c Config) bootstrapAuto(ref string) bool {
	if c.Bootstrap != "" {
		return false
	}
	id := ref
	if isRefURL(ref) {
		id = providerOfURL(ref)
	}
	if p, ok := providerByID(id); ok && p.Bootstrap != "" {
		return true
	}
	return false
}

const fwForceU, fwForceT = "ZM DoH Force UDP53", "ZM DoH Force TCP53"

type StatusInfo struct {
	NativeDNS         string        `json:"native_dns,omitempty"`
	AdaptersReadError bool          `json:"adapters_read_error,omitempty"`
	Enabled           bool          `json:"installed"`
	Provider          string        `json:"current"`
	URL               string        `json:"url"`
	CustomURL         string        `json:"custom_url"`
	Mode              string        `json:"mode"`
	Running           bool          `json:"running"`
	Force             bool          `json:"force_dns"`
	Bootstrap         string        `json:"bootstrap_custom"`
	BootEff           []string      `json:"bootstrap"`
	Providers         []Provider    `json:"providers"`
	Own               []OwnServer   `json:"own"`
	Failover          FailoverInfo  `json:"failover"`
	BootCheck         BootCheckInfo `json:"boot_check"`
	ClockSkew         int           `json:"clock_skew_sec"`
	ClockBad          bool          `json:"clock_bad"`
	Adapters          []Adapter     `json:"adapters"`
	Stats             Stats         `json:"stats"`
	Error             string        `json:"error,omitempty"`
	Win11             bool          `json:"win11"`
	HostsExtra        bool          `json:"hosts_extra"`
}

func Status(withAdapters bool) StatusInfo {
	isWin11 := win11()
	mu.Lock()
	c, loadErr := loadChecked()
	eff := effectiveRef(c)
	st := StatusInfo{Enabled: c.Enabled, Provider: eff, URL: urlOfRef(eff), CustomURL: c.CustomURL, Mode: c.Mode,
		Force: c.Force, Bootstrap: c.Bootstrap, BootEff: c.bootstrapFor(eff), Providers: Providers, Own: c.Own,
		Failover: failoverInfo(c), Error: perr, Win11: isWin11}
	if loadErr != nil {
		st.Error = "Не удалось прочитать настройки DoH"
	}
	if proxy != nil && c.Mode != "windows" {
		st.Running = true
		st.Stats = proxy.Stats()
	}
	mu.Unlock()
	if loadErr == nil && c.Enabled && c.Mode != "windows" {
		st.BootCheck = BootCheck(false)
	}
	if skew, known := ClockSkew(); known {
		st.ClockSkew = int(skew.Seconds())
		st.ClockBad = clockBad()
	}
	if withAdapters {
		var err error
		st.Adapters, err = adapters()
		st.AdaptersReadError = err != nil
		if err != nil && st.Error == "" {
			st.Error = "Не удалось прочитать сетевые адаптеры"
		}
	}
	if c.Enabled && c.Mode == "windows" {
		st.NativeDNS = nativeDNSStatus(c.NativeIPs, st.Adapters, !withAdapters, st.AdaptersReadError, app.S().DirectAll)
	}
	return st
}

var (
	buildOnce sync.Once
	build     int
)

func win11() bool {
	buildOnce.Do(func() {
		out, _ := osx.PS(nil, 15*time.Second, "(Get-ItemProperty 'HKLM:\\SOFTWARE\\Microsoft\\Windows NT\\CurrentVersion').CurrentBuild")
		fmt.Sscanf(strings.TrimSpace(out), "%d", &build)
		if app.Dev {
			build = 26100
		}
	})
	return build >= 22000
}

// ---------------- adapters ----------------

var skipAdapterRx = regexp.MustCompile(`(?i)wintun|meta|mihomo|amneziawg|wireguard|tap-windows|sing-tun|loopback|zapretmanager`)

func adapters() ([]Adapter, error) {
	if app.Dev {
		return []Adapter{{Idx: 12, Name: "Ethernet", Desc: "Intel(R) Ethernet (dev)", Current: "192.168.1.1"}}, nil
	}
	out, err := osx.PS(nil, 40*time.Second, `$r=@(); Get-NetAdapter | ?{$_.Status -eq 'Up'} | %{ $g=$_.InterfaceGuid; `+
		`$p4=(Get-ItemProperty ('HKLM:\SYSTEM\CurrentControlSet\Services\Tcpip\Parameters\Interfaces\'+$g) -EA SilentlyContinue).NameServer; `+
		`$p6=(Get-ItemProperty ('HKLM:\SYSTEM\CurrentControlSet\Services\Tcpip6\Parameters\Interfaces\'+$g) -EA SilentlyContinue).NameServer; `+
		`$cur=((Get-DnsClientServerAddress -InterfaceIndex $_.ifIndex -EA SilentlyContinue | %{$_.ServerAddresses}) -join ','); `+
		`$r+=[pscustomobject]@{idx=$_.ifIndex;name=$_.Name;desc=$_.InterfaceDescription;guid=$g;static4=[string]$p4;static6=[string]$p6;current=$cur} }; `+
		`ConvertTo-Json -InputObject $r -Compress`)
	if err != nil {
		return nil, fmt.Errorf("не удалось прочитать сетевые адаптеры: %v %s", err, out)
	}
	list, err := decodeAdapterSnapshot(out)
	if err != nil {
		return nil, err
	}
	var res []Adapter
	for _, a := range list {
		if !skipAdapterRx.MatchString(a.Desc + " " + a.Name) {
			res = append(res, a)
		}
	}
	return res, nil
}

func decodeAdapterSnapshot(out string) ([]Adapter, error) {
	data := []byte(strings.TrimSpace(out))
	var list []Adapter
	if err := json.Unmarshal(data, &list); err != nil {
		var one Adapter
		if json.Unmarshal(data, &one) != nil {
			return nil, fmt.Errorf("неверный ответ при чтении сетевых адаптеров")
		}
		list = []Adapter{one}
	}
	if list == nil {
		return nil, fmt.Errorf("пустой ответ при чтении сетевых адаптеров")
	}
	for i, a := range list {
		if a.Idx <= 0 || strings.TrimSpace(a.Name) == "" {
			return nil, fmt.Errorf("неполная запись сетевого адаптера")
		}
		list[i].Static4 = cleanRegistryDNS(a.Static4)
		list[i].Static6 = cleanRegistryDNS(a.Static6)
	}
	return list, nil
}

// NameServer can contain embedded NULs and trailing registry padding.
// Normalize both new snapshots and old backups before spawning PowerShell.
func cleanRegistryDNS(value string) string {
	return strings.TrimSpace(strings.ReplaceAll(value, "\x00", " "))
}

func setAdapterDNS(a Adapter, servers []string) error {
	q := make([]string, len(servers))
	for i, s := range servers {
		q[i] = osx.PSQuote(s)
	}
	_, err := osx.PS(nil, 30*time.Second, fmt.Sprintf("Set-DnsClientServerAddress -ErrorAction Stop -InterfaceIndex %d -ServerAddresses @(%s)", a.Idx, strings.Join(q, ",")))
	return err
}

func restoreAdapter(a Adapter) error {
	script, err := restoreDNSScript(a)
	if err != nil {
		return err
	}
	_, err = osx.PS(nil, 30*time.Second, script)
	return err
}

func restoreDNSScript(a Adapter) (string, error) {
	var static []string
	raw := cleanRegistryDNS(a.Static4 + "," + a.Static6)
	for _, s := range strings.Fields(strings.ReplaceAll(raw, ",", " ")) {
		if _, err := netip.ParseAddr(s); err != nil {
			return "", fmt.Errorf("неверный адрес в сохранённых настройках DNS")
		}
		if s != "127.0.0.1" && s != "::1" {
			static = append(static, s)
		}
	}
	script := fmt.Sprintf("Set-DnsClientServerAddress -ErrorAction Stop -InterfaceIndex %d -ResetServerAddresses", a.Idx)
	if len(static) > 0 {
		q := make([]string, len(static))
		for i, s := range static {
			q[i] = osx.PSQuote(s)
		}
		script = fmt.Sprintf("Set-DnsClientServerAddress -ErrorAction Stop -InterfaceIndex %d -ServerAddresses @(%s)", a.Idx, strings.Join(q, ","))
	}
	return script, nil
}

// applySystem points every active adapter at the target servers, remembering originals.
func applySystem(c *Config, servers []string) error {
	list, err := adapters()
	if err != nil {
		return err
	}
	known := map[string]bool{}
	for _, s := range c.Saved {
		known[s.GUID] = true
	}
	want := strings.Join(servers, ",")
	var firstErr error
	for _, a := range list {
		if !known[a.GUID] {
			c.Saved = append(c.Saved, Adapter{Idx: a.Idx, Name: a.Name, Desc: a.Desc, GUID: a.GUID, Static4: a.Static4, Static6: a.Static6})
			known[a.GUID] = true
		}
		if a.Current != want {
			if err := setAdapterDNS(a, servers); err != nil {
				app.Logf("doh: set dns %s: %v", a.Name, err)
				if firstErr == nil {
					firstErr = err
				}
			}
		}
	}
	osx.FlushDNS()
	return firstErr
}

func restoreSystem(c *Config) error {
	cur, _ := adapters()
	idx := map[string]int{}
	for _, a := range cur {
		idx[a.GUID] = a.Idx
	}
	// Keep entries whose restore failed (or whose adapter is currently
	// absent): clearing Saved unconditionally lost the original DNS
	// forever and left the adapter pointing at a dead proxy. Never
	// restore by a stale interface index — it may belong to a
	// different (foreign) adapter now; GUID is the identity.
	var keep []Adapter
	var firstErr error
	for _, s := range c.Saved {
		i, ok := idx[s.GUID]
		if !ok {
			keep = append(keep, s)
			continue
		}
		s.Idx = i
		if err := restoreAdapter(s); err != nil {
			app.Logf("doh: restore dns %s: %v", s.Name, err)
			if firstErr == nil {
				firstErr = err
			}
			keep = append(keep, s)
		}
	}
	c.Saved = keep
	osx.FlushDNS()
	return firstErr
}

// ---------------- native Windows 11 DoH ----------------

func nativeApply(c *Config, ref string) error {
	u, err := url.Parse(urlOfRef(ref))
	if err != nil {
		return err
	}
	ips := Bootstrap(context.Background(), u.Hostname(), c.bootstrapFor(ref), false)
	id := ref
	if isRefURL(ref) {
		id = providerOfURL(ref)
	}
	if p, ok := providerByID(id); ok && p.Bootstrap != "" {
		ips = nil
		for _, ip := range strings.Split(p.Bootstrap, ",") {
			if net.ParseIP(ip).To4() != nil {
				ips = append(ips, ip)
			}
		}
	}
	if len(ips) == 0 {
		return fmt.Errorf("не удалось узнать IP-адреса %s", u.Hostname())
	}
	if len(ips) > 2 {
		ips = ips[:2]
	}
	nativeRemove(c)
	for _, ip := range ips {
		if _, err := osx.Run(nil, 20*time.Second, "netsh", "dns", "add", "encryption", "server="+ip, "dohtemplate="+urlOfRef(ref), "autoupgrade=yes", "udpfallback=no"); err != nil {
			return fmt.Errorf("netsh dns add encryption: %v", err)
		}
	}
	c.NativeIPs = ips
	if err := applySystem(c, ips); err != nil {
		return err
	}
	list, _ := adapters()
	for _, a := range list {
		for _, ip := range ips {
			_, _ = osx.PS(nil, 20*time.Second, fmt.Sprintf(`$k='HKLM:\System\CurrentControlSet\Services\Dnscache\InterfaceSpecificParameters\%s\DohInterfaceSettings\Doh\%s'; New-Item -Path $k -Force | Out-Null; New-ItemProperty -Path $k -Name DohFlags -Value 1 -PropertyType QWord -Force | Out-Null`, a.GUID, ip))
		}
	}
	osx.FlushDNS()
	return nil
}

func nativeRemove(c *Config) {
	for _, ip := range c.NativeIPs {
		_, _ = osx.Run(nil, 20*time.Second, "netsh", "dns", "delete", "encryption", "server="+ip)
	}
	for _, s := range c.Saved {
		for _, ip := range c.NativeIPs {
			_, _ = osx.PS(nil, 20*time.Second, fmt.Sprintf(`Remove-Item -Path 'HKLM:\System\CurrentControlSet\Services\Dnscache\InterfaceSpecificParameters\%s\DohInterfaceSettings\Doh\%s' -Recurse -Force -EA SilentlyContinue`, s.GUID, ip))
		}
	}
	c.NativeIPs = nil
}

// ---------------- lifecycle ----------------

func startProxyLocked(c Config, ref string, boot []string) error {
	if proxy != nil {
		proxy.Stop()
		proxy = nil
	}
	p := &Proxy{URL: urlOfRef(ref), Bootstrap: boot, NoPlain: c.Force}
	listen := []string{"127.0.0.1:53", "[::1]:53"}
	if app.Dev {
		listen = []string{"127.0.0.1:5353"}
	}
	if err := p.Start(listen); err != nil {
		perr = err.Error()
		return err
	}
	perr = ""
	proxy = p
	return nil
}

func applyForce(c Config) {
	if c.Enabled && c.Force {
		_ = osx.FirewallBlock(fwForceU, "UDP", "53")
		_ = osx.FirewallBlock(fwForceT, "TCP", "53")
	} else {
		osx.FirewallRemove(fwForceU)
		osx.FirewallRemove(fwForceT)
	}
}

// applyRefLocked (re)starts the local proxy on ref and points the adapters at it. mu held.
func applyRefLocked(c *Config, ref string, boot []string) error {
	nativeRemove(c)
	if err := startProxyLocked(*c, ref, boot); err != nil {
		return err
	}
	return applySystem(c, []string{"127.0.0.1", "::1"})
}

// applyCheckedLocked applies ref and verifies that local DNS actually answers through it
// (router: _doh_apply's _doh_wait_local). When the bootstrap came from the catalog and DNS
// stays dead, it retries once with the default bootstrap (router does the same by dropping
// the auto bootstrap). mu held.
func applyCheckedLocked(c *Config, ref string) bool {
	boot := c.bootstrapFor(ref)
	if err := applyRefLocked(c, ref, boot); err != nil {
		return false
	}
	if localLiveWait(8 * time.Second) {
		return true
	}
	if c.bootstrapAuto(ref) && !sameIPs(boot, defaultBoot) {
		if err := applyRefLocked(c, ref, defaultBoot); err == nil && localLiveWait(8*time.Second) {
			return true
		}
	}
	return false
}

// applyCheckedFn is the checked-apply used by enable/switch paths (a seam for tests).
var applyCheckedFn = func(c *Config, ref string) bool { return applyCheckedLocked(c, ref) }

func sameIPs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// teardownLocked stops the proxy and returns the adapters to plain DNS. mu held.
func teardownLocked(c *Config) {
	if proxy != nil {
		proxy.Stop()
		proxy = nil
	}
	nativeRemove(c)
	_ = restoreSystem(c)
	// Teardown must always drop the Force firewall: Enabled stays
	// saved for the next boot, so applyForce here would re-block
	// plain DNS on adapters that were just restored to it.
	osx.FirewallRemove(fwForceU)
	osx.FirewallRemove(fwForceT)
}

// Apply brings the system to the saved configuration (called on change and at service start).
func Apply() (retErr error) {
	mu.Lock()
	defer mu.Unlock()
	c := load()
	defer func() { save(c) }()
	return applyConfigLocked(&c)
}

// applyConfigLocked is Apply's body for an already loaded config. mu held; the caller saves.
func applyConfigLocked(c *Config) error {
	if !c.Enabled || app.S().DirectAll {
		// «Всё напрямую» (П11): DNS is restored but the DoH config keeps
		// Enabled as the user set it — Apply brings it back when the mode ends.
		teardownLocked(c)
		return nil
	}
	ref := effectiveRef(*c)
	if urlOfRef(ref) == "" {
		return fmt.Errorf("не задан адрес DoH")
	}
	if c.Mode == "windows" {
		if proxy != nil {
			proxy.Stop()
			proxy = nil
		}
		if err := nativeApply(c, ref); err != nil {
			perr = err.Error()
			return err
		}
		perr = ""
	} else {
		if err := applyRefLocked(c, ref, c.bootstrapFor(ref)); err != nil {
			return err
		}
	}
	applyForce(*c)
	return nil
}

// Shutdown restores adapters when the service stops, so the PC never stays without DNS.
func Shutdown() {
	mu.Lock()
	defer mu.Unlock()
	c := load()
	// Always tear down, whatever the saved config now says: native
	// mode and a config flipped off after applying both left DNS
	// behind under the old Enabled/proxy-only guard. Config itself
	// (Enabled, Mode) is preserved for the next boot.
	teardownLocked(&c)
	save(c)
}

// Watch re-applies DNS to adapters that appeared later (new Wi-Fi, docking station…)
// and, when failover is configured, runs the failover watch (see failover.go).
func Watch() {
	if app.S().DirectAll {
		return
	}
	c := load()
	if !c.Enabled || c.Mode != "proxy" {
		return
	}
	if c.Failover || c.Direct {
		watchFailover()
		return
	}
	reapplyAdapters()
}

var reapplySystem = applySystem

func reapplyAdapters() {
	mu.Lock()
	defer mu.Unlock()
	c := load()
	// Watch may have observed an older configuration before Disable acquired
	// the lock. Never point adapters back to a stopped proxy.
	if app.S().DirectAll || !c.Enabled || c.Mode != "proxy" {
		return
	}
	if (c.Failover || c.Direct) && loadState().Mode == "direct" {
		return
	}
	if proxy == nil {
		// Never point adapters at a proxy that is not running.
		return
	}
	_ = reapplySystem(&c, []string{"127.0.0.1", "::1"})
	save(c)
}

func Enable(on bool) error {
	if on && app.S().DirectAll {
		return app.ErrDirectAll
	}
	mu.Lock()
	defer mu.Unlock()
	c := load()
	defer func() { save(c) }()
	if !on {
		c.Enabled = false
		clearState()
		return applyConfigLocked(&c)
	}
	c.Enabled = true
	clearState() // enabling starts from the preferred server (router clears the FO state)
	if c.Mode == "windows" {
		return applyConfigLocked(&c)
	}
	ref := c.Provider
	if applyCheckedFn(&c, ref) {
		perr = ""
		applyForce(c)
		return nil
	}
	// Failsafe (router _doh_apply tail, goldfish requirement): not a single server
	// answered — DoH turns itself off instead of leaving the network without DNS.
	c.Enabled = false
	teardownLocked(&c)
	perr = fmt.Sprintf("через %s DNS не заработал — DoH выключен", c.nameOfRef(ref))
	foEvent(fmt.Sprintf("при включении %s не ответил — DoH выключен, DNS идёт через обычные серверы", c.nameOfRef(ref)))
	return fmt.Errorf("через %s DNS не заработал — DoH выключен, DNS идёт через обычные серверы. Выберите другой сервер", c.nameOfRef(ref))
}

func SetProvider(id, custom string) error {
	ref := id
	switch {
	case id == "custom":
		ref = custom
		if !isRefURL(ref) || !validRef(ref) {
			return fmt.Errorf("адрес должен быть вида https://сервер/dns-query")
		}
	case isRefURL(id):
		if !validRef(id) {
			return fmt.Errorf("адрес должен быть вида https://сервер/dns-query")
		}
	default:
		if _, ok := providerByID(id); !ok {
			return fmt.Errorf("неизвестный провайдер")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	c := load()
	defer func() { save(c) }()
	prevProvider, prevState := c.Provider, loadState()
	wasEnabled := c.Enabled
	c.Provider = ref
	if isRefURL(ref) {
		c.CustomURL = ref // legacy field kept in sync
	} else {
		c.CustomURL = ""
	}
	c.Enabled = true
	clearState() // a manual choice becomes pref+active (router: doh_set)
	if c.Mode == "windows" {
		return applyConfigLocked(&c)
	}
	if applyCheckedFn(&c, ref) {
		perr = ""
		applyForce(c)
		return nil
	}
	if wasEnabled && prevProvider != ref {
		// Roll back to the previous server (router restores the previous config).
		c.Provider = prevProvider
		saveState(prevState)
		if applyCheckedFn(&c, effectiveRef(c)) {
			perr = ""
			applyForce(c)
			return fmt.Errorf("через %s DNS не заработал — вернули прежние настройки", c.nameOfRef(ref))
		}
	}
	// Nothing answers — DoH turns itself off (failsafe).
	c.Enabled = false
	teardownLocked(&c)
	perr = fmt.Sprintf("через %s DNS не заработал — DoH выключен", c.nameOfRef(ref))
	foEvent(fmt.Sprintf("%s не ответил — DoH выключен, DNS идёт через обычные серверы", c.nameOfRef(ref)))
	return fmt.Errorf("через %s DNS не заработал — DoH выключен, DNS идёт через обычные серверы. Выберите другой сервер", c.nameOfRef(ref))
}

func SetMode(mode string) error {
	if mode != "proxy" && mode != "windows" {
		return fmt.Errorf("неизвестный режим")
	}
	if mode == "windows" && !win11() {
		return fmt.Errorf("встроенный DoH есть только в Windows 11 — используйте режим «Свой DoH-прокси»")
	}
	mu.Lock()
	c := load()
	if c.Enabled && c.Mode != mode {
		if c.Mode == "windows" {
			nativeRemove(&c)
		} else if proxy != nil {
			proxy.Stop()
			proxy = nil
		}
		restoreSystem(&c)
	}
	c.Mode = mode
	save(c)
	mu.Unlock()
	return Apply()
}

func SetForce(on bool) error {
	mu.Lock()
	c := load()
	c.Force = on
	save(c)
	mu.Unlock()
	return Apply()
}

// SetBootstrap validates "IP, IP" (≤6) like doh_bootstrap_set.
func SetBootstrap(v string) error {
	var out []string
	seen := map[string]bool{}
	for _, ip := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ';' || r == ' ' }) {
		if net.ParseIP(ip) == nil {
			return fmt.Errorf("«%s» — не IP-адрес. Укажите IP через запятую, например 77.88.8.8, 1.1.1.1", ip)
		}
		if !seen[ip] {
			seen[ip] = true
			out = append(out, ip)
		}
	}
	if len(out) > 6 {
		return fmt.Errorf("укажите не больше 6 адресов")
	}
	mu.Lock()
	c := load()
	c.Bootstrap = strings.Join(out, ",")
	save(c)
	en := c.Enabled
	mu.Unlock()
	if en {
		return Apply()
	}
	return nil
}

// SetFailover stores the failover settings (router: doh_failover_set). Chain entries are
// server refs (catalog ids or own URLs); an unknown one is an error, like on the router.
func SetFailover(fo, direct bool, chain []string) error {
	for _, id := range chain {
		if !validRef(id) {
			return fmt.Errorf("адрес запасного сервера не подходит: %s", id)
		}
	}
	mu.Lock()
	c := load()
	c.Failover, c.Direct = fo, direct
	c.Chain = validChain(chain, c.Provider)
	save(c)
	st := loadState()
	turningOff := !fo && !direct
	mu.Unlock()
	if turningOff {
		if st.Mode == "direct" {
			// Was parked on plain DNS — DoH comes back (router starts the service again).
			if err := Apply(); err != nil {
				return err
			}
			foEvent("автопереключение выключено — DNS снова идёт через DoH")
		} else if effectiveRef(c) != c.Provider && probeFn(c.Provider) {
			// Sit on a backup while the preferred server answers again — return to it.
			if applyFn(c.Provider) {
				foEvent(fmt.Sprintf("автопереключение выключено — вернулись на основной %s", c.nameOfRef(c.Provider)))
			}
		}
		clearState()
	}
	return nil
}

// OwnSet adds or removes a «Свои» server (router: doh_own_set).
func OwnSet(action, urlStr, name string) error {
	mu.Lock()
	defer mu.Unlock()
	c := load()
	defer func() { save(c) }()
	switch action {
	case "add":
		if !isRefURL(urlStr) || !validRef(urlStr) {
			return fmt.Errorf("адрес не подходит — нужна ссылка вида https://dns.example.com/dns-query")
		}
		if id := providerOfURL(urlStr); id != "" && urlOfRef(id) == urlStr {
			return fmt.Errorf("этот сервер уже есть в списке — %s", c.nameOfRef(id))
		}
		name = cleanOwnName(name)
		if len([]rune(name)) > 96 {
			return fmt.Errorf("название слишком длинное")
		}
		if !ownHas(c.Own, urlStr) && len(c.Own) >= ownMax {
			return fmt.Errorf("в списке «Свои» уже %d серверов — уберите ненужный", ownMax)
		}
		c.Own = ownAdd(c.Own, OwnServer{URL: urlStr, Name: name})
		return nil
	case "del":
		if !ownHas(c.Own, urlStr) {
			return fmt.Errorf("нет такого сервера")
		}
		if effectiveRef(c) == urlStr {
			return fmt.Errorf("сейчас DNS идёт через этот сервер — сначала выберите другой")
		}
		if c.Provider == urlStr && (c.Failover || c.Direct) {
			return fmt.Errorf("это основной сервер цепочки «Если сервер перестал отвечать» — сначала выберите другой")
		}
		var own []OwnServer
		for _, o := range c.Own {
			if o.URL != urlStr {
				own = append(own, o)
			}
		}
		c.Own = own
		c.Chain = validChain(chainDrop(c.Chain, urlStr), c.Provider)
		return nil
	}
	return fmt.Errorf("неизвестное действие")
}

func ownHas(own []OwnServer, u string) bool {
	for _, o := range own {
		if o.URL == u {
			return true
		}
	}
	return false
}

func chainDrop(chain []string, ref string) []string {
	var out []string
	for _, id := range chain {
		if id != ref {
			out = append(out, id)
		}
	}
	return out
}

// cleanOwnName strips control characters and quotes from a «Свои» name (router: doh_own_set).
func cleanOwnName(s string) string {
	var b strings.Builder
	lastSpace := true
	for _, r := range s {
		if r < 0x20 || r == 0x7f || r == '"' || r == '\\' || r == '<' || r == '>' {
			continue
		}
		if r == ' ' || r == '\t' {
			if lastSpace {
				continue
			}
			lastSpace = true
		} else {
			lastSpace = false
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// Test resolves a name through the configured (or given) provider.
func Test(ctx context.Context, provider, name string) ([]string, time.Duration, error) {
	c := load()
	if provider != "" {
		c.Provider = provider
	}
	if name == "" {
		name = "youtube.com"
	}
	t0 := time.Now()
	ips, err := Query(ctx, c.url(), name, c.bootstrap())
	return ips, time.Since(t0), err
}
