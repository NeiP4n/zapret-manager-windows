package routing

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/awg"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

const (
	repo     = "MetaCubeX/mihomo"
	uiRepo   = "MetaCubeX/metacubexd"
	procName = "mihomo"
	tunName  = "ZapretManager"
)

func Dir() string          { return filepath.Join(app.ToolsDir, "mihomo") }
func exe() string          { return filepath.Join(Dir(), "mihomo.exe") }
func rulesDir() string     { return filepath.Join(Dir(), "rules") }
func provDir() string      { return filepath.Join(Dir(), "providers") }
func genConf() string      { return filepath.Join(Dir(), "config.json") }
func MixomoConf() string   { return filepath.Join(Dir(), "mixomo.yaml") }
func uiDir() string        { return filepath.Join(Dir(), "ui") }
func Installed() bool      { return app.Exists(exe()) || (app.Dev && Load().Version != "") }
func UIInstalled() bool    { return app.Exists(filepath.Join(uiDir(), "index.html")) }
func warpKeysPath() string { return app.P("state", "routing_warp.json") }

// ---------------- install ----------------

func Install(j *app.Job) error {
	ctx := j.Ctx()
	j.Say("==> Узнаём последнюю версию Mihomo")
	tag := app.LatestTag(ctx, repo)
	if tag == "" {
		tag = "v1.19.32"
		j.Say("!! Не удалось узнать версию, используем %s", tag)
	}
	asset := fmt.Sprintf("mihomo-windows-amd64-compatible-%s.zip", tag)
	url := fmt.Sprintf("%s/%s/releases/download/%s/%s", app.GHMain, repo, tag, asset)
	tmp := filepath.Join(app.TmpDir, asset)
	j.Say("==> Скачиваем %s", asset)
	if err := app.Download(ctx, url, tmp, 4, j); err != nil {
		return err
	}
	defer os.Remove(tmp)
	stopEngine()
	if _, err := app.Unzip(tmp, Dir(), func(n string) string {
		if strings.HasSuffix(strings.ToLower(n), ".exe") {
			return "mihomo.exe"
		}
		return ""
	}); err != nil {
		return err
	}
	j.Say("==> Скачиваем wintun (драйвер TUN)")
	wz := filepath.Join(app.TmpDir, "wintun.zip")
	if err := app.Download(ctx, "https://www.wintun.net/builds/wintun-0.14.1.zip", wz, 3, j); err == nil {
		_, _ = app.Unzip(wz, Dir(), func(n string) string {
			if strings.HasSuffix(n, "bin/amd64/wintun.dll") {
				return "wintun.dll"
			}
			return ""
		})
		os.Remove(wz)
	} else {
		j.Say("   wintun не скачался — mihomo использует встроенный")
	}
	mu.Lock()
	c := Load()
	c.Version = tag
	if c.Secret == "" {
		c.Secret = randHex(12)
	}
	_ = save(c)
	mu.Unlock()
	j.Say("==> Готово, Mihomo %s установлен", tag)
	return nil
}

func InstallUI(j *app.Job) error {
	tag := app.LatestTag(j.Ctx(), uiRepo)
	if tag == "" {
		return fmt.Errorf("не удалось узнать версию metacubexd")
	}
	url := fmt.Sprintf("%s/%s/releases/download/%s/compressed-dist.tgz", app.GHMain, uiRepo, tag)
	tmp := filepath.Join(app.TmpDir, "metacubexd.tgz")
	j.Say("==> Скачиваем веб-интерфейс metacubexd %s", tag)
	if err := app.Download(j.Ctx(), url, tmp, 3, j); err != nil {
		return err
	}
	defer os.Remove(tmp)
	app.Remove(uiDir())
	if err := app.UnTarGz(tmp, uiDir(), 0); err != nil {
		return err
	}
	if !UIInstalled() {
		// archives sometimes wrap files in a folder
		if sub, _ := filepath.Glob(filepath.Join(uiDir(), "*", "index.html")); len(sub) > 0 {
			d := filepath.Dir(sub[0])
			entries, _ := os.ReadDir(d)
			for _, e := range entries {
				_ = os.Rename(filepath.Join(d, e.Name()), filepath.Join(uiDir(), e.Name()))
			}
		}
	}
	j.Say("==> Готово")
	return Restart()
}

func Remove(j *app.Job) error {
	stopEngine()
	app.Remove(Dir(), warpKeysPath(), vpnDir())
	mu.Lock()
	_ = save(Config{})
	mu.Unlock()
	j.Say("==> Mihomo, списки и настройки маршрутизации удалены")
	return nil
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ---------------- lists ----------------

func listFile(id string) string   { return filepath.Join(rulesDir(), id+".txt") }
func subnetFile(id string) string { return filepath.Join(rulesDir(), id+"_ip.txt") }

// convertDomains turns a plain itdoginfo list into mihomo "domain" rule-provider text
// (+.example.com = the domain and all its subdomains).
func convertDomains(t string) string {
	var b strings.Builder
	for _, l := range strings.Split(t, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "regexp:") {
			continue
		}
		l = strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(l, "full:"), "domain:"), "*.")
		l = strings.TrimPrefix(l, ".")
		if !domRx.MatchString(strings.ToLower(l)) {
			continue
		}
		b.WriteString("+." + strings.ToLower(l) + "\n")
	}
	return b.String()
}

func convertCIDR(t string) string {
	var b strings.Builder
	for _, l := range strings.Split(t, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		if !strings.Contains(l, "/") {
			if ip := net.ParseIP(l); ip != nil {
				if ip.To4() != nil {
					l += "/32"
				} else {
					l += "/128"
				}
			}
		}
		if _, _, err := net.ParseCIDR(l); err == nil {
			b.WriteString(l + "\n")
		}
	}
	return b.String()
}

// UpdateLists downloads every list in use (router: do_fk_lists / steer lists).
func UpdateLists(ctx context.Context, say func(string, ...any), force bool) error {
	_, err := updateLists(ctx, say, force)
	return err
}

// updateLists reports whether the effective on-disk list data changed.
// Scheduled refreshes must not bounce live engines for an empty or
// byte-identical result.
func updateLists(ctx context.Context, say func(string, ...any), force bool) (bool, error) {
	listRefreshMu.Lock()
	defer listRefreshMu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	c := Load()
	if err := os.MkdirAll(rulesDir(), 0o755); err != nil {
		return false, err
	}
	if force {
		if err := FetchCatalogs(ctx, say); err != nil && say != nil {
			say("!! %v", err)
		}
		c = Load()
	}
	var failed []string
	downloaded := 0
	changed := false
	pendingSrc := map[string]string{}
	// srcKey is the ListSrc key for a destination file: its base name minus
	// the extension (and minus the ".ip" variant suffix), e.g. "sec1_ext0".
	srcKey := func(dst string) string {
		k := filepath.Base(dst)
		k = strings.TrimSuffix(k, ".ip")
		return strings.TrimSuffix(k, filepath.Ext(k))
	}
	// cached reports whether dst may serve from cache: the file (or its .ip
	// variant) exists AND was fetched from the very same URL. A first-time
	// file has no recorded source and is always downloaded.
	cached := func(u, dst string) bool {
		if c.ListSrc[srcKey(dst)] != u {
			return false
		}
		return app.Exists(dst) || app.Exists(dst+".ip")
	}
	noteFetch := func(u, dst string) {
		sayList(say, "   · %s", maskSubURL(u))
		app.Logf("routing: качаем список %s", maskSubURL(u))
	}
	fetch := func(u, dst string, conv func(string) string) {
		if !force && app.Exists(dst) && cached(u, dst) {
			return
		}
		noteFetch(u, dst)
		t, err := app.FetchText(ctx, u, 40*time.Second)
		if err != nil {
			failed = append(failed, filepath.Base(dst))
			app.Logf("routing: не скачался список %s: %v", u, err)
			return
		}
		data := conv(t)
		old, readErr := os.ReadFile(dst)
		if readErr != nil || string(old) != data {
			if err := app.WriteText(dst, data); err != nil {
				failed = append(failed, filepath.Base(dst))
				return
			}
			changed = true
		}
		downloaded++
		pendingSrc[srcKey(dst)] = u
	}
	for _, id := range c.usedServices() {
		s, _ := serviceByID(id)
		if say != nil {
			say("   · %s", s.Title)
		}
		if s.Source != "" && s.Source != "itdoginfo" && s.Subnets == "" {
			// catalog entry with a single URL: the file may carry domains,
			// subnets or both — sniff the content like section list URLs do
			if force || !cached(s.Domains, listFile(id)) {
				noteFetch(s.Domains, listFile(id))
				t, err := app.FetchText(ctx, s.Domains, 40*time.Second)
				if err != nil {
					failed = append(failed, filepath.Base(listFile(id)))
					app.Logf("routing: не скачался список %s: %v", s.Domains, err)
				} else {
					domains, subnets := convertDomains(t), convertCIDR(t)
					didChange, err := replaceListFiles(
						listCacheFile{path: listFile(id), data: domains, remove: strings.TrimSpace(domains) == ""},
						listCacheFile{path: subnetFile(id), data: subnets, remove: strings.TrimSpace(subnets) == ""},
					)
					changed = changed || didChange
					if err != nil {
						failed = append(failed, fmt.Sprintf("%s: %v", id, err))
					} else {
						downloaded++
						pendingSrc[srcKey(listFile(id))] = s.Domains
					}
				}
			}
			continue
		}
		fetch(s.Domains, listFile(id), convertDomains)
		if s.Subnets != "" {
			fetch(s.Subnets, subnetFile(id), convertCIDR)
		}
	}
	for _, s := range c.Sections {
		if !s.Enabled {
			continue
		}
		sayList(say, "   · %s", s.Name)
		for i, u := range splitList(s.ListURLs) {
			dst := filepath.Join(rulesDir(), fmt.Sprintf("%s_ext%d.txt", s.ID, i))
			if !force && cached(u, dst) {
				continue
			}
			noteFetch(u, dst)
			t, err := app.FetchText(ctx, u, 40*time.Second)
			if err != nil {
				failed = append(failed, maskSubURL(u))
				app.Logf("routing: не скачался список секции «%s»: %s: %v", s.Name, u, err)
				continue
			}
			path, data, stale := dst, convertDomains(t), dst+".ip"
			if strings.TrimSpace(convertCIDR(t)) != "" && strings.TrimSpace(data) == "" {
				path, data, stale = dst+".ip", convertCIDR(t), dst
			}
			didChange, err := replaceListFiles(
				listCacheFile{path: path, data: data},
				listCacheFile{path: stale, remove: true},
			)
			changed = changed || didChange
			if err != nil {
				failed = append(failed, fmt.Sprintf("%s: %v", filepath.Base(path), err))
				continue
			}
			downloaded++
			pendingSrc[srcKey(dst)] = u
		}
	}
	// Stamp discipline: ListsAt moves only on a pass that actually
	// downloaded something with zero failures (a fully cached pass moves
	// NO stamp — cache is not an update, and the ">3 days" CheckReport
	// warning must be able to age honestly). ListsTryAt moves only on
	// force attempts. ListSrc and the stamps are overlaid onto a freshly
	// re-read config: the pass may have taken minutes, and the config
	// loaded at entry must not clobber changes made meanwhile.
	mu.Lock()
	c = Load()
	if c.ListSrc == nil {
		c.ListSrc = map[string]string{}
	}
	for k, v := range pendingSrc {
		c.ListSrc[k] = v
	}
	if force {
		c.ListsTryAt = time.Now().Unix()
	}
	if downloaded > 0 && len(failed) == 0 {
		c.ListsAt = time.Now().Unix()
	}
	saveErr := save(c)
	mu.Unlock()
	if saveErr != nil {
		saveErr = fmt.Errorf("не удалось сохранить метаданные списков: %w", saveErr)
	}
	if len(failed) > 0 {
		return changed, errors.Join(fmt.Errorf("не обновились списки: %s", strings.Join(failed, ", ")), saveErr, ctx.Err())
	}
	return changed, errors.Join(saveErr, ctx.Err())
}

// ---------------- WARP accounts for Steer / "warp" sections ----------------

type warpAcc struct {
	Keys     awg.Keys `json:"keys"`
	Endpoint string   `json:"endpoint"`
}

func loadWarp() []warpAcc {
	var w []warpAcc
	b, _ := os.ReadFile(warpKeysPath())
	_ = json.Unmarshal(b, &w)
	return w
}

// EnsureWarp registers missing WARP accounts (Steer "подобрать три туннеля").
func EnsureWarp(ctx context.Context, n int, recreate bool, say func(string, ...any)) error {
	if n < 1 {
		n = 1
	}
	if n > 3 {
		n = 3
	}
	ws := loadWarp()
	if recreate {
		ws = nil
	}
	c := Load()
	ep := c.Steer.Endpoint
	if ep == "" {
		ep = "engage.cloudflareclient.com:4500"
	}
	for len(ws) < n {
		say("==> Получаем ключи WARP для туннеля %d", len(ws)+1)
		k, err := awg.Register(ctx, say)
		if err != nil {
			return err
		}
		ws = append(ws, warpAcc{Keys: *k, Endpoint: awg.Endpoints[len(ws)%len(awg.Endpoints)]})
	}
	ws = ws[:n]
	for i := range ws {
		if c.Steer.Endpoint != "" {
			ws[i].Endpoint = ep
		}
	}
	b, _ := json.MarshalIndent(ws, "", " ")
	return app.WriteFileAtomic(warpKeysPath(), b)
}

func warpProxies(c Config) []map[string]any {
	var out []map[string]any
	i1 := awg.I1(c.Steer.I1)
	for i, w := range loadWarp() {
		host, port, err := net.SplitHostPort(w.Endpoint)
		if err != nil {
			host, port = "engage.cloudflareclient.com", "4500"
		}
		p, _ := strconv.Atoi(port)
		opt := map[string]any{"jc": 4, "jmin": 40, "jmax": 70, "s1": 0, "s2": 0, "h1": 1, "h2": 2, "h3": 3, "h4": 4}
		if i1 != "" {
			opt["i1"] = i1
		}
		px := map[string]any{
			"name": fmt.Sprintf("WARP %d", i+1), "type": "wireguard", "server": host, "port": p,
			"ip": strings.Split(w.Keys.V4, "/")[0], "private-key": w.Keys.Priv, "public-key": w.Keys.Peer,
			"allowed-ips": []string{"0.0.0.0/0", "::/0"}, "mtu": 1280, "udp": true, "amnezia-wg-option": opt,
		}
		if w.Keys.V6 != "" {
			px["ipv6"] = strings.Split(w.Keys.V6, "/")[0]
		}
		out = append(out, px)
	}
	return out
}

// ---------------- config generation ----------------

type M = map[string]any

func groupName(s Section, used map[string]bool) string {
	n := strings.TrimSpace(s.Name)
	if n == "" || used[n] || n == "DIRECT" || n == "REJECT" || n == "WARP" {
		n = n + " (" + s.ID + ")"
	}
	used[n] = true
	return n
}

// fakeIPRange is the pool mihomo hands out in fake-ip DNS mode. It is
// also a winws exclusion (exclude.go): packets addressed to the pool
// are on their way INTO the TUN — a leg that never leaves the machine —
// and desyncing them poisons the tunnel's payload (1.3.17).
const fakeIPRange = "198.18.0.1/16"

func dnsBlock(c Config) M {
	mode := c.DNSMode
	if mode != "redir-host" {
		mode = "fake-ip"
	}
	ns := []string{"https://1.1.1.1/dns-query", "https://dns.google/dns-query", "https://common.dot.dns.yandex.net/dns-query"}
	return M{
		"enable": true, "ipv6": !app.S().DisableIPv6, "enhanced-mode": mode, "fake-ip-range": fakeIPRange,
		"fake-ip-filter": []string{"*.lan", "*.local", "*.localdomain", "+.msftconnecttest.com", "+.msftncsi.com",
			"time.windows.com", "+.ntp.org", "+.pool.ntp.org", "stun.*.*", "stun.*.*.*", "+.stun.*.*", "localhost.ptlogin2.qq.com"},
		"default-nameserver":      []string{"77.88.8.8", "1.1.1.1", "8.8.8.8"},
		"nameserver":              ns,
		"proxy-server-nameserver": ns,
		"respect-rules":           true, // 1.3.18: mihomo's own DNS obeys the routing rules — in «Только VPN» the public DoH no longer leaks past the tunnel (and under winws filters)
	}
}

func baseConfig(c Config) M {
	m := M{
		"mode": "rule", "log-level": "warning", "ipv6": !app.S().DisableIPv6, "unified-delay": true,
		"tcp-concurrent": true, "find-process-mode": "off", "allow-lan": false,
		"profile":      M{"store-selected": true, "store-fake-ip": true},
		"geodata-mode": false, "geo-auto-update": false,
		"sniffer": M{"enable": true, "force-dns-mapping": true, "parse-pure-ip": true, "override-destination": false,
			"sniff": M{"HTTP": M{"ports": []any{80, "8080-8880"}}, "TLS": M{"ports": []any{443, 8443}}, "QUIC": M{"ports": []any{443, 8443}}}},
		"tun": M{"enable": true, "stack": "mixed", "device": tunName, "auto-route": true, "auto-detect-interface": true,
			"strict-route": false, "dns-hijack": []string{"any:53", "tcp://any:53"}, "mtu": 1500},
		"dns": dnsBlock(c),
	}
	return m
}

// sortedUnique returns the list sorted and deduplicated.
func sortedUnique(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// Generate compiles Forkozz sections + Steer into a mihomo config.
func Generate(c Config) (M, error) {
	c = c.effectiveDesktop()
	m := baseConfig(c)
	// Direct is an explicit override of every managed traffic bucket.
	// Keep the stored lists; do not generate their VPN/Forkozz routes.
	if c.TrafficMode == TrafficModeDirect {
		m["rules"] = []string{"MATCH,DIRECT"}
		return m, nil
	}
	var proxies []M
	providers := M{}
	ruleProv := M{}
	var groups []M
	var rules []string

	addRP := func(name, behavior, path string) {
		ruleProv[name] = M{"type": "file", "behavior": behavior, "format": "text", "path": path}
	}
	svcRules := func(ids []string, target string) {
		for _, id := range ids {
			if app.Exists(listFile(id)) || app.Dev {
				addRP(id, "domain", listFile(id))
				if c.BlockQUIC {
					rules = append(rules, fmt.Sprintf("AND,((NETWORK,UDP),(DST-PORT,443),(RULE-SET,%s)),REJECT", id))
				}
				rules = append(rules, "RULE-SET,"+id+","+target)
			}
			if s, _ := serviceByID(id); app.Exists(subnetFile(id)) || (app.Dev && s.Subnets != "") {
				addRP(id+"_ip", "ipcidr", subnetFile(id))
				rules = append(rules, "RULE-SET,"+id+"_ip,"+target+",no-resolve")
			}
		}
	}
	custom := func(domains, subnets, target string) {
		for _, d := range splitList(domains) {
			rules = append(rules, "DOMAIN-SUFFIX,"+normDomain(d)+","+target)
		}
		for _, n := range splitList(subnets) {
			if !strings.Contains(n, "/") {
				if strings.Contains(n, ":") {
					n += "/128"
				} else {
					n += "/32"
				}
			}
			kind := "IP-CIDR"
			if strings.Contains(n, ":") {
				kind = "IP-CIDR6"
			}
			rules = append(rules, kind+","+n+","+target+",no-resolve")
		}
	}

	// exclusions first: always direct
	exD, exN := splitDomainsCIDR(c.Exclude)
	custom(exD, exN, "DIRECT")
	rules = append(rules, "IP-CIDR,10.0.0.0/8,DIRECT,no-resolve", "IP-CIDR,172.16.0.0/12,DIRECT,no-resolve",
		"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve", "IP-CIDR,127.0.0.0/8,DIRECT,no-resolve", "IP-CIDR,169.254.0.0/16,DIRECT,no-resolve")

	// Foreign VPNs (1.3.6, B2/B3а): the detected clients' own traffic
	// always goes direct — never into our tunnel (no VPN-over-VPN loop)
	// — and their servers' addresses are excluded from the TUN route.
	// Generate runs only on the generated-TUN path (Restart), so the
	// rules and find-process-mode exist only when the TUN really rises
	// (вариант (в), Р-0); in Mixomo nothing is inserted anywhere.
	procRules := false
	if !c.ForeignVPNOff && c.Foreign != nil {
		for _, exe := range c.Foreign.Exes {
			rules = append(rules, "PROCESS-NAME,"+exe+",DIRECT")
			procRules = true
		}
	}
	// Route exclusions for the TUN: the foreign ends (the peace
	// above) plus the manager's OWN node IPs (1.3.18) — the tunnel's
	// transport must reach its servers over the physical interface,
	// never through the tunnel itself. Until 1.3.18 only the foreign
	// ends were listed. Own endpoints arrive pre-resolved by Restart
	// as plain IPs (the form the winws ipset file needs); mihomo
	// parses route-exclude-address entries with netip.ParsePrefix
	// and rejects a plain IP, failing the whole config test so the
	// engine never starts (1.3.19). routePrefixes normalizes every
	// entry for this field at write time.
	var routeExclude []string
	if !c.ForeignVPNOff && c.Foreign != nil {
		routeExclude = append(routeExclude, c.Foreign.Endpoints...)
	}
	routeExclude = append(routeExclude, c.OwnEndpoints...)
	if len(routeExclude) > 0 {
		if tun, ok := m["tun"].(M); ok {
			tun["route-exclude-address"] = sortedUnique(routePrefixes(routeExclude))
		}
	}

	// VPN page (1.3.0): subscription proxies/groups join the same config,
	// and the three plain-words buckets become rules right here — after
	// the global exclusions, before sections and Steer (first match wins).
	// In a supported managed policy the explicit Zapret destinations
	// go DIRECT ahead of VPN; Direct still excludes them from winws.
	// Preserve the old ordering for non-Zapret destinations and programs.
	vpnGroupLive := false
	if c.VPN.Enabled {
		pxs, grps, _ := vpnProxiesGroups(c, loadAllCaches(c))
		vpnGroupLive = len(grps) > 0
		proxies = append(proxies, pxs...)
		groups = append(groups, grps...)
	}
	{
		bk := c.activeBuckets() // switched-off entries give no rules (1.3.13)
		zapretRules, zapretProc := bucketRules(bk.Zapret, "DIRECT")
		if prioritizeZapretBucket(c) {
			var late []string
			for _, rule := range zapretRules {
				if strings.HasPrefix(rule, "PROCESS-NAME,") {
					late = append(late, rule) // winws cannot select by process
				} else {
					rules = append(rules, rule)
				}
			}
			zapretRules = late
		}
		vpnRules, vpnProc := bucketRules(bk.VPN, protectedVPNTarget(vpnGroupLive))
		directRules, directProc := bucketRules(bk.Direct, "DIRECT")
		rules = append(rules, vpnRules...)
		rules = append(rules, directRules...)
		rules = append(rules, zapretRules...)
		procRules = procRules || vpnProc || directProc || zapretProc
	}
	if procRules {
		// PROCESS-NAME rules are inert while find-process-mode is off
		m["find-process-mode"] = "always"
	}

	needWarp := c.Steer.Enabled
	for _, s := range c.Sections {
		if s.Enabled && (s.Mode == "warp" || s.Chain == "warp") {
			needWarp = true
		}
	}
	if needWarp {
		wp := warpProxies(c)
		if len(wp) == 0 {
			return nil, fmt.Errorf("нет ключей WARP — нажмите «Подобрать туннели WARP» на странице Steer")
		}
		var names []string
		for _, p := range wp {
			proxies = append(proxies, p)
			names = append(names, p["name"].(string))
		}
		groups = append(groups, M{"name": "WARP", "type": "url-test", "proxies": names, "url": "https://www.gstatic.com/generate_204",
			"interval": 300, "tolerance": 80, "lazy": false})
	}

	// Group names are fixed up front: exit chains refer to them by section ID.
	names, _ := groupNames(c)
	// chainTarget resolves a section's exit chain to a group name. mihomo has
	// no group-level chaining (relay groups are removed, dialer-proxy on a
	// group is rejected), so the chain is applied per proxy / per provider
	// via dialer-proxy — see DECISIONS, П10 capability check.
	chainTarget := func(s Section) (string, bool) {
		t := strings.TrimSpace(s.Chain)
		if t == "" || s.Mode == "warp" {
			return "", false
		}
		seen := map[string]bool{s.ID: true}
		for cur := t; ; {
			if seen[cur] {
				return "", false // chain cycle — drop the chain, keep the config valid
			}
			seen[cur] = true
			var cs *Section
			for i := range c.Sections {
				if c.Sections[i].ID == cur {
					cs = &c.Sections[i]
					break
				}
			}
			if cs == nil {
				break
			}
			nt := strings.TrimSpace(cs.Chain)
			if nt == "" || nt == "warp" {
				break
			}
			cur = nt
		}
		if t == "warp" {
			return "WARP", needWarp
		}
		name, ok := names[t]
		return name, ok
	}

	for _, s := range c.Sections {
		if !s.Enabled {
			continue
		}
		g := names[s.ID]
		chain, hasChain := chainTarget(s)
		var use []string
		switch s.Mode {
		case "links":
			p := filepath.Join(provDir(), s.ID+"-links.txt")
			_ = os.MkdirAll(provDir(), 0o755)
			_ = app.WriteText(p, strings.Join(splitLines(s.Links), "\n")+"\n")
			pv := M{"type": "file", "path": p,
				"health-check": M{"enable": true, "url": "https://www.gstatic.com/generate_204", "interval": 300}}
			if hasChain {
				pv["override"] = M{"dialer-proxy": chain}
			}
			providers[s.ID+"-links"] = pv
			use = append(use, s.ID+"-links")
		case "subscription":
			iv := map[string]int{"30m": 1800, "1h": 3600, "3h": 10800, "6h": 21600, "12h": 43200, "1d": 86400}[s.SubIv]
			if iv == 0 {
				iv = 21600
			}
			for i, u := range splitList(s.SubURLs) {
				pv := M{"type": "http", "url": u, "interval": iv, "path": filepath.Join(provDir(), fmt.Sprintf("%s-sub%d.yaml", s.ID, i)),
					"health-check": M{"enable": true, "url": "https://www.gstatic.com/generate_204", "interval": 300},
					"header":       M{"User-Agent": []string{"clash.meta"}}}
				if f := strings.TrimSpace(s.Filter); f != "" {
					pv["filter"] = kwRegex(f)
				}
				if f := strings.TrimSpace(s.ExFilter); f != "" {
					pv["exclude-filter"] = kwRegex(f)
				}
				if hasChain {
					pv["override"] = M{"dialer-proxy": chain}
				}
				providers[fmt.Sprintf("%s-sub%d", s.ID, i)] = pv
				use = append(use, fmt.Sprintf("%s-sub%d", s.ID, i))
			}
		case "interface":
			name := s.ID + " → " + s.Iface
			px := M{"name": name, "type": "direct", "interface-name": s.Iface, "udp": true}
			if hasChain {
				px["dialer-proxy"] = chain
			}
			proxies = append(proxies, px)
			groups = append(groups, M{"name": g, "type": "select", "proxies": []string{name}})
		case "warp":
			groups = append(groups, M{"name": g, "type": "select", "proxies": []string{"WARP"}})
		}
		if len(use) > 0 {
			auto := g + " · авто"
			autoG := M{"name": auto, "type": "url-test", "use": use, "url": "https://www.gstatic.com/generate_204", "interval": 300, "tolerance": 50}
			if f := strings.TrimSpace(s.AutoExclude); f != "" {
				// «Убрать из Авто»: the names stay in the section (selectable
				// by hand) but the auto group never picks them.
				autoG["exclude-filter"] = kwRegex(f)
			}
			groups = append(groups,
				M{"name": g, "type": "select", "proxies": []string{auto}, "use": use},
				autoG)
		}
		svcRules(s.Services, g)
		custom(s.Domains, s.Subnets, g)
		for i := range splitList(s.ListURLs) {
			base := filepath.Join(rulesDir(), fmt.Sprintf("%s_ext%d.txt", s.ID, i))
			if app.Exists(base) {
				addRP(fmt.Sprintf("%s_ext%d", s.ID, i), "domain", base)
				rules = append(rules, fmt.Sprintf("RULE-SET,%s_ext%d,%s", s.ID, i, g))
			} else if app.Exists(base + ".ip") {
				addRP(fmt.Sprintf("%s_ext%d_ip", s.ID, i), "ipcidr", base+".ip")
				rules = append(rules, fmt.Sprintf("RULE-SET,%s_ext%d_ip,%s,no-resolve", s.ID, i, g))
			}
		}
	}
	if c.Steer.Enabled {
		svcRules(c.Steer.Services, "WARP")
		custom(c.Steer.Domains, "", "WARP")
	}
	// The VPN default remains protected even when the group disappears.
	// REJECT is a built-in target, not a dangling proxy group.
	matchTarget := "DIRECT"
	if c.TrafficMode == TrafficModeVPN {
		matchTarget = protectedVPNTarget(vpnGroupLive)
	}
	if err := addDesktop(c, m, &proxies, &rules, matchTarget, vpnGroupLive); err != nil {
		return nil, err
	}
	rules = append(rules, "MATCH,"+matchTarget)
	if len(proxies) > 0 {
		m["proxies"] = proxies
	}
	if len(providers) > 0 {
		m["proxy-providers"] = providers
	}
	if len(groups) > 0 {
		m["proxy-groups"] = groups
	}
	if len(ruleProv) > 0 {
		m["rule-providers"] = ruleProv
	}
	m["rules"] = rules
	return m, nil
}

func kwRegex(s string) string {
	var parts []string
	for _, k := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '|' || r == '\n' }) {
		if k = strings.TrimSpace(k); k != "" {
			parts = append(parts, regexp.QuoteMeta(k))
		}
	}
	return "(?i)" + strings.Join(parts, "|")
}

// MixomoTemplate builds a ready config from a subscription (router: Mixomo install).
func MixomoTemplate(c Config) M {
	m := baseConfig(c)
	var groups []M
	var rules []string
	ruleProv := M{}
	main := []string{"PROXY · авто"}
	if c.Mixomo.SubURL != "" {
		pv := M{"type": "http", "url": c.Mixomo.SubURL, "interval": 21600, "path": filepath.Join(provDir(), "mixomo-sub.yaml"),
			"health-check": M{"enable": true, "url": "https://www.gstatic.com/generate_204", "interval": 300}}
		if f := strings.TrimSpace(c.Mixomo.Filter); f != "" {
			pv["exclude-filter"] = kwRegex(f)
		}
		m["proxy-providers"] = M{"sub": pv}
	}
	if c.Mixomo.WarpProxy {
		if wp := warpProxies(c); len(wp) > 0 {
			m["proxies"] = wp
			var names []string
			for _, p := range wp {
				names = append(names, p["name"].(string))
			}
			groups = append(groups, M{"name": "WARP", "type": "url-test", "proxies": names, "url": "https://www.gstatic.com/generate_204", "interval": 300})
			main = append(main, "WARP")
		}
	}
	auto := M{"name": "PROXY · авто", "type": "url-test", "url": "https://www.gstatic.com/generate_204", "interval": 300, "tolerance": 50}
	sel := M{"name": "PROXY", "type": "select", "proxies": append(main, "DIRECT")}
	if c.Mixomo.SubURL != "" {
		auto["use"] = []string{"sub"}
		sel["use"] = []string{"sub"}
	} else {
		auto["proxies"] = []string{"DIRECT"}
	}
	groups = append([]M{sel, auto}, groups...)
	preset := c.Mixomo.ListPreset
	if preset == "" {
		preset = "russia_inside"
	}
	for _, id := range strings.Split(preset, ",") {
		if _, ok := serviceByID(id); ok {
			ruleProv[id] = M{"type": "file", "behavior": "domain", "format": "text", "path": listFile(id)}
			rules = append(rules, "RULE-SET,"+id+",PROXY")
			if s, _ := serviceByID(id); s.Subnets != "" {
				ruleProv[id+"_ip"] = M{"type": "file", "behavior": "ipcidr", "format": "text", "path": subnetFile(id)}
				rules = append(rules, "RULE-SET,"+id+"_ip,PROXY,no-resolve")
			}
		}
	}
	rules = append(rules, "MATCH,DIRECT")
	m["proxy-groups"] = groups
	m["rule-providers"] = ruleProv
	m["rules"] = rules
	return m
}

// ---------------- run ----------------

type Mode string

func (c Config) mode() string {
	if c.TrafficMode == TrafficModeDirect {
		return "off"
	}
	if c.Mixomo.Enabled {
		return "mixomo"
	}
	if c.Steer.Enabled {
		return "generated"
	}
	for _, s := range c.Sections {
		if s.Enabled {
			return "generated"
		}
	}
	if c.astraEnabled() || requiresVPNPolicy(c) || (c.VPN.Enabled && vpnGoodNodes(c) > 0) {
		return "generated"
	}
	return "off"
}

// Routing policy updates serialize with each other. Invalidate the
// winws gate before writing; only release it after a complete apply.
var routingApplyMu sync.Mutex

// The file on disk may belong to a failed or cancelled apply. Only a
// successful launch acknowledges a generated configuration, under routingApplyMu.
var launchedConfig [sha256.Size]byte
var errRoutingPending = errors.New("политика маршрутизации Zapret обновляется")
var sealRoutingPolicy = zapret.SealRoutingPolicy

func Restart() error {
	routingApplyMu.Lock()
	defer routingApplyMu.Unlock()
	return restartLocked()
}

func routingContext(parent ...context.Context) context.Context {
	if len(parent) > 0 && parent[0] != nil {
		return parent[0]
	}
	return context.Background()
}

func restartLocked(parent ...context.Context) error {
	ctx := routingContext(parent...)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := zapret.QuiesceRoutingPolicy(errRoutingPending); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return restartWithSnapshot(RefreshForeign(), true, true, ctx)
}

// A refresh can reapply policy without resurrecting a stopped mihomo.
// All callers hold routingApplyMu; the applied snapshot is advanced
// only after actual policy publication and routing apply succeed.
func restartWithSnapshotLocked(snap ForeignSnapshot, startMihomo bool) (retErr error) {
	return restartWithSnapshot(snap, startMihomo, true)
}

func restartWithSnapshot(snap ForeignSnapshot, startMihomo, forceEngineRestart bool, parent ...context.Context) error {
	ctx := routingContext(parent...)
	cold := startMihomo && !EngineRunning()
	err := applySnapshotOnce(snap, startMihomo, forceEngineRestart, ctx)
	if !cold || !errors.Is(err, errStartupDNS) || ctx.Err() != nil || !EngineRunning() {
		return err
	}
	// Windows DNS may have been unavailable before the controller started.
	// Retry only failed names once. Keep the gate closed if any are missing.
	c := Load()
	forgetFailedLookups(ownNodeEndpoints(c))
	if _, retryErr := resolvedOwnEndpoints(c, ctx); retryErr != nil {
		return errors.Join(err, ctx.Err())
	}
	return applySnapshotOnce(RefreshForeign(), true, false, ctx)
}

var errStartupDNS = errors.New("при запуске Mihomo не удалось проверить все адреса VPN")

func applySnapshotOnce(snap ForeignSnapshot, startMihomo, forceEngineRestart bool, ctx context.Context) (retErr error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	policyWasHealthy := zapret.RoutingPolicyHealthy()
	if app.S().DirectAll {
		stopEngine()
		return nil
	}
	var policyErr, constraintErr error
	var appliedNodes []string
	var appliedEndpoints []string
	var direct bool
	var scopedStartRequired bool
	var policyFilesChanged bool
	var quiesced, startedMihomo, pinsNeeded bool
	var pinConfig Config
	defer func() {
		// Once the update has touched the policy, cancellation is a failed
		// publication. Never reopen the Zapret gate or leave a new engine
		// running on behalf of an abandoned request.
		if err := ctx.Err(); err != nil {
			retErr = errors.Join(retErr, err)
			if startedMihomo {
				retErr = errors.Join(retErr, osx.ProcStopChecked(procName))
			}
		} else if pinsNeeded && !app.Dev {
			go applyPins(pinConfig)
		}
		if retErr != nil || policyErr != nil || constraintErr != nil {
			zapret.SetRoutingPolicyError(errors.Join(retErr, policyErr, constraintErr))
			retErr = errors.Join(retErr, policyErr)
			return
		}
		// Shared policy remains valid when an individual contour
		// fails to start. Manual restart can recover independently.
		foreignApplied = snap
		foreignAppliedAt = time.Now()
		foreignAppliedNodes = appliedNodes
		foreignAppliedIPs = append([]string(nil), appliedEndpoints...)
		zapret.SetRoutingPolicyError(nil)
		if direct {
			return // both contours were stopped before policy publication
		}
		if scopedStartRequired {
			st := app.S()
			if (st.ZapretEnabled && !zapret.Installed()) || (st.Zapret2Enabled && !zapret.Installed2()) {
				retErr = fmt.Errorf("выбранный обработчик Zapret не установлен — scope не применён")
				return
			}
		}
		if forceEngineRestart || policyFilesChanged || !policyWasHealthy || quiesced {
			retErr = restartZapretEngines()
		}
	}()

	mu.Lock()
	c := Load()
	mu.Unlock()
	c = c.effectiveDesktop()
	c.Foreign = &snap
	direct = c.TrafficMode == TrafficModeDirect
	var endpoints []string
	var dnsErr error
	if !direct {
		appliedNodes = ownNodeEndpoints(c)
		sort.Strings(appliedNodes)
		endpoints, dnsErr = resolvedOwnEndpoints(c, ctx)
		appliedEndpoints = endpoints
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.OwnEndpoints = endpoints
	domains, ips := zapretScopeContent(c)
	scopedStartRequired = c.TrafficMode == TrafficModeVPN && len(domains)+len(ips) != 0
	scoped := c.Standalone() || c.TrafficMode == TrafficModeVPN || c.TrafficMode == TrafficModeDirect
	expected := zapret.RoutingPolicyFiles{
		Scoped:      scoped,
		HostExclude: bucketHostExcludeContent(c),
		IPExclude:   tunnelPolicyContent(c, snap, endpoints),
	}
	if scoped {
		expected.ScopeHost = joinScopeLines(domains)
		expected.ScopeIP = joinScopeLines(ips)
	}
	// Do not tear down live packet processing for an unchanged policy.
	// On a changed or unverified policy, close the gate before writing.
	quiesced = dnsErr != nil || !zapret.RoutingPolicyMatches(expected)
	if quiesced {
		if err := zapret.QuiesceRoutingPolicy(errRoutingPending); err != nil {
			return err
		}
	}
	scopeChanged, scopeErr := writeScopeChecked(c)
	hostChanged, hostErr := writeBucketHostExclude(c)
	var ipErr error
	ipChanged := false
	if dnsErr == nil {
		ipChanged, ipErr = writeResolvedTunnelExclude(c, snap, endpoints)
	}
	policyFilesChanged = scopeChanged || hostChanged || ipChanged
	policyErr = errors.Join(scopeErr, hostErr, ipErr, dnsErr)
	// An unchanged, verified publication is still used by the running
	// supervisor. Replacing its generation would invalidate its saved
	// launch arguments on the next watchdog restart.
	if policyErr == nil && (quiesced || policyFilesChanged) {
		policyErr = sealRoutingPolicy(expected)
	}
	// An empty, sealed VPN scope already prohibits both winws processes.
	// Check process exclusions again when the first target is added.
	if !direct && !c.Standalone() && (c.TrafficMode != TrafficModeVPN || scopedStartRequired) {
		if constraint := zapretPolicyConstraint(c); constraint != nil {
			if app.S().ZapretEnabled || app.S().Zapret2Enabled {
				policyErr = errors.Join(policyErr, constraint)
			} else {
				constraintErr = constraint
			}
		}
	}
	if !direct && !c.Standalone() {
		if err := zapret.CheckSavedCompatibility(); err != nil {
			policyErr = errors.Join(policyErr, err)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	mode := c.mode()
	if direct {
		if err := osx.ProcStopChecked(procName); err != nil {
			return err
		}
		sweepStrays()
		stopDesktop()
		return nil
	}
	if requiresVPNPolicy(c) && (mode != "generated" || !Installed() || !startMihomo) {
		return fmt.Errorf("защищённая VPN-маршрутизация не применена: нужен работающий управляемый Mihomo; Zapret остановлен")
	}
	if mode == "off" || !Installed() || !startMihomo {
		stopEngine()
		return nil
	}
	finishDesktop, err := prepareDesktop(&c)
	if err != nil {
		return err
	}
	defer func() { finishDesktop(retErr == nil) }()
	conf := genConf()
	configUnchanged := false
	var genBytes []byte
	candidate := ""
	var digest [sha256.Size]byte
	if mode == "generated" {
		m, err := Generate(c)
		if err != nil {
			return err
		}
		b, _ := json.MarshalIndent(m, "", "  ")
		if err := ctx.Err(); err != nil {
			return err
		}
		// Foreign VPN endpoints are re-resolved periodically. If DNS still
		// returns the same addresses, the generated config is byte-for-byte
		// identical; restarting Mihomo in that case briefly tears down its
		// TUN and interrupts long-running game connections for no benefit.
		digest = sha256.Sum256(b)
		if old, err := os.ReadFile(conf); err == nil && bytes.Equal(old, b) && digest == launchedConfig && osx.ProcRunning(procName) {
			configUnchanged = true
		} else {
			// Validate a candidate first: publishing an invalid
			// config left it on disk for the watchdog to restart
			// into, while the live process kept the old one.
			genBytes = b
			candidate = conf + ".candidate"
			if err := app.WriteFileAtomic(candidate, b); err != nil {
				return err
			}
			defer os.Remove(candidate)
		}
	} else {
		conf = MixomoConf()
		if !app.Exists(conf) {
			return fmt.Errorf("нет конфигурации Mixomo — вставьте свою или создайте по подписке")
		}
	}
	args := []string{"-d", Dir(), "-f", conf, "-ext-ctl", fmt.Sprintf("127.0.0.1:%d", c.CtrlPort), "-secret", c.Secret}
	if UIInstalled() {
		args = append(args, "-ext-ui", uiDir())
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	testConf := conf
	if candidate != "" {
		testConf = candidate
	}
	if !app.Dev {
		if out, err := osx.Run(ctx, 30*time.Second, exe(), "-t", "-d", Dir(), "-f", testConf); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("mihomo отклонил конфигурацию: %s", lastLines(out, 4))
		}
	}
	if candidate != "" {
		if err := app.WriteFileAtomic(conf, genBytes); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if configUnchanged && !forceEngineRestart {
		pinConfig, pinsNeeded = c, true
		return nil
	}
	// No second instance: a stray from an earlier race would keep the
	// controller port and the TUN, and the new process would start
	// deaf (1.3.12). ProcStart stops the tracked one itself.
	sweepStrays()
	if err := ctx.Err(); err != nil {
		return err
	}
	// The initial launch may wait for the process supervisor's lifecycle
	// lock. Recheck the request there, but do not bind later watchdog
	// restarts of a successfully launched process to the request lifetime.
	initialLaunch := true
	if err := osx.ProcStart(osx.ProcSpec{Name: procName, Exe: exe(), Args: args, Dir: Dir(), Restart: true,
		OnRelaunch: func(state osx.ProcState) {
			if !app.Dev && mode == "generated" {
				go applyPinsForProcess(Load().effectiveDesktop(), state)
			}
		},
		BeforeLaunch: func() error {
			if initialLaunch {
				initialLaunch = false
				return ctx.Err()
			}
			return nil
		},
	}); err != nil {
		return err
	}
	startedMihomo = true
	if !app.Dev {
		// Spawn success is not readiness: a process that dies on a
		// busy controller port or wintun left traffic direct while
		// Restart reported success.
		ready := false
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			var v struct {
				Version string `json:"version"`
			}
			if api("GET", "/version", nil, &v) == nil && (c.desktop == nil || c.desktop.ExitReady(ctx)) {
				ready = true
				break
			}
			if !osx.ProcRunning(procName) {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
		if !ready {
			stopEngine()
			startedMihomo = false
			if c.desktop != nil {
				return fmt.Errorf("Mihomo или локальный выход ASTRA не подтвердил готовность за 10 с — движок остановлен")
			}
			return fmt.Errorf("mihomo запустился, но контроллер не ответил за 10 с — движок остановлен")
		}
	}
	launchedConfig = digest
	pinConfig, pinsNeeded = c, true
	if dnsErr != nil && mode == "generated" {
		return errStartupDNS
	}
	return ctx.Err()
}

// strayPids lists processes running our mihomo exe; killPid terminates
// one. Variables so tests can stub them (the live lister needs Windows
// process APIs).
var (
	strayPids = func() []int { return osx.PidsByPath(exe()) }
	killPid   = osx.KillPID
)

// sweepStrays kills mihomo processes this host does not supervise. A
// start/stop race inside one host once left an untracked mihomo holding
// the controller port and the TUN while every later stop killed only
// the tracked sibling (1.3.12, JEKA 2026-12-04: pids 1248/12348, same
// parent). The supervised process is excluded — callers sweep around
// starts and stops, never instead of ProcStop.
func sweepStrays() {
	tracked := osx.ProcStatus(procName).PID
	for _, pid := range strayPids() {
		if pid <= 0 || pid == tracked {
			continue
		}
		app.Logf("routing: остановлен потерянный процесс mihomo (pid %d) — второй экземпляр не нужен", pid)
		killPid(pid)
	}
}

// stopEngine stops the supervised mihomo and sweeps any stray running
// the same exe: a stop must finish the engine, not only the process
// this host happens to track.
func stopEngine() {
	osx.ProcStop(procName)
	stopDesktop()
	sweepStrays()
}

func lastLines(s string, n int) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return strings.Join(ls, " / ")
}

func Stop() {
	routingApplyMu.Lock()
	defer routingApplyMu.Unlock()
	stopEngine()
}

func Boot() {
	if err := Restart(); err != nil {
		app.Logf("routing: %v", err)
	}
}

// sayList says through the job's say func when there is one; the app.Logf
// visibility for list downloads is unconditional and lives at the call
// sites — most apply() callers pass say == nil, and a silent multi-minute
// download is exactly the bug being fixed.
func sayList(say func(string, ...any), format string, a ...any) {
	if say != nil {
		say(format, a...)
	}
}

// ---------------- controller API ----------------

func api(method, path string, body any, out any) error {
	return apiCtx(context.Background(), method, path, body, out)
}

// ctrlTimeout bounds an ordinary controller call: one hanging call must
// not eat a whole readiness budget (applyPins polls /version with it).
const ctrlTimeout = 2 * time.Second

// delayBudget bounds a delay-test call. Mihomo probes every group
// member itself with a per-node timeout of 4 s and runs the probes in
// parallel waves; with ~75 subscription nodes a healthy engine measured
// ~4 s of wall time for one group test, and the worst case (several
// waves plus DNS) sits an order of magnitude above ctrlTimeout — the
// panel ping died at 2 s while mihomo was fine (1.3.12). 60 s covers
// the worst case and still bounds a truly hung controller. Variable so
// tests can shrink it.
var delayBudget = 60 * time.Second

// ctrlTransportError marks a controller call that never got an HTTP
// response, so wrappers can word the failure honestly.
type ctrlTransportError struct{ err error }

func (e *ctrlTransportError) Error() string { return e.err.Error() }
func (e *ctrlTransportError) Unwrap() error { return e.err }

// ctrlStatusError is a controller call the mihomo API answered with
// a non-2xx status. Typed (1.3.18) so callers can classify: the
// readiness poll retries server errors while the controller warms
// up, but a 401/403 or another client error will not heal by
// waiting. The message format is the one doCtrl always produced.
type ctrlStatusError struct {
	code int
	body string
}

func (e *ctrlStatusError) Error() string {
	return fmt.Sprintf("mihomo: %d %s", e.code, e.body)
}

// Reuse a bounded pool across controller calls. Creating a transport per
// request leaves idle loopback connections and goroutines behind.
var controllerHTTP = &http.Client{
	Transport: &http.Transport{
		Proxy:                 nil,
		MaxConnsPerHost:       8,
		MaxIdleConnsPerHost:   4,
		MaxIdleConns:          8,
		IdleConnTimeout:       30 * time.Second,
		ResponseHeaderTimeout: 0,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Long-running delay probes must not occupy the connections used for control
// writes such as selecting a VPN node.
var probeHTTP = &http.Client{
	Transport: &http.Transport{
		Proxy: nil, MaxConnsPerHost: 4, MaxIdleConnsPerHost: 4,
		IdleConnTimeout: 30 * time.Second,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// doCtrl performs one controller call with an explicit client timeout.
// A transport failure comes back as *ctrlTransportError (unwrapped by
// apiCtx into the usual «mihomo не отвечает»); an HTTP error status is
// a *ctrlStatusError carrying the same message as before.
func doCtrl(ctx context.Context, timeout time.Duration, method, path string, body any, out any) (retErr error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c := Load()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d%s", c.CtrlPort, path), rd)
	if err != nil {
		return &ctrlTransportError{err}
	}
	req.Header.Set("Authorization", "Bearer "+c.Secret)
	req.Header.Set("Content-Type", "application/json")
	client := controllerHTTP
	if strings.Contains(path, "/delay?") {
		client = probeHTTP
	}
	resp, err := client.Do(req)
	if err != nil {
		return &ctrlTransportError{err}
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return &ctrlStatusError{code: resp.StatusCode, body: strings.TrimSpace(string(b))}
	}
	if out != nil {
		if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out); err != nil {
			return err
		}
	}
	// Drain a bounded remainder so normal responses can reuse the connection.
	_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	return err
}

// apiCtx is api() with a caller context and the short per-call budget:
// one hanging controller call must not eat a whole readiness budget.
// api() keeps its exact behaviour for the existing callers by
// delegating with a background context.
func apiCtx(ctx context.Context, method, path string, body any, out any) error {
	err := doCtrl(ctx, ctrlTimeout, method, path, body, out)
	var te *ctrlTransportError
	if errors.As(err, &te) {
		return fmt.Errorf("mihomo не отвечает: %w", te.err)
	}
	return err
}

type Node struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Delay int    `json:"delay"`
	Alive bool   `json:"alive"`
}

type Group struct {
	Name  string `json:"name"`
	Type  string `json:"type"`
	Now   string `json:"now"`
	Nodes []Node `json:"nodes"`
}

// proxiesReply is the /proxies payload shape parseGroups reads.
type proxiesReply struct {
	Proxies map[string]struct {
		Name    string   `json:"name"`
		Type    string   `json:"type"`
		Now     string   `json:"now"`
		All     []string `json:"all"`
		Alive   bool     `json:"alive"`
		History []struct {
			Delay int `json:"delay"`
		} `json:"history"`
	} `json:"proxies"`
}

func parseGroups(r proxiesReply) []Group {
	var out []Group
	for _, p := range r.Proxies {
		if p.Type != "Selector" && p.Type != "URLTest" && p.Type != "Fallback" {
			continue
		}
		if p.Name == "GLOBAL" {
			continue
		}
		g := Group{Name: p.Name, Type: p.Type, Now: p.Now}
		for _, n := range p.All {
			x := r.Proxies[n]
			nd := Node{Name: n, Type: x.Type, Alive: x.Alive}
			if len(x.History) > 0 {
				nd.Delay = x.History[len(x.History)-1].Delay
			}
			g.Nodes = append(g.Nodes, nd)
		}
		out = append(out, g)
	}
	sortGroups(out)
	return out
}

// Groups lists selectable groups with their nodes and last delays (mixomo_proxies / forkop servers).
func Groups() ([]Group, error) {
	var r proxiesReply
	if err := api("GET", "/proxies", nil, &r); err != nil {
		return nil, err
	}
	return parseGroups(r), nil
}

// groupsCtx is Groups over doCtrl with the caller's context, for
// the readiness poll (1.3.18): unlike api() it keeps the error
// types (transport vs status) the poll classifies retries on.
func groupsCtx(ctx context.Context) ([]Group, error) {
	var r proxiesReply
	if err := doCtrl(ctx, ctrlTimeout, "GET", "/proxies", nil, &r); err != nil {
		return nil, err
	}
	return parseGroups(r), nil
}

func sortGroups(g []Group) {
	for i := 1; i < len(g); i++ {
		for k := i; k > 0 && g[k].Name < g[k-1].Name; k-- {
			g[k], g[k-1] = g[k-1], g[k]
		}
	}
}

func Select(group, node string) error {
	return SelectContext(context.Background(), group, node)
}

func SelectContext(ctx context.Context, group, node string) (retErr error) {
	if group == vpnGroup && strings.EqualFold(node, "DIRECT") {
		return fmt.Errorf("DIRECT запрещён для защищённого VPN selector")
	}
	if group == vpnGroup {
		return VPNSelectContext(ctx, node)
	}
	return apiCtx(ctx, "PUT", "/proxies/"+url.PathEscape(group), M{"name": node}, nil)
}

func selectCtx(ctx context.Context, group, node string) error {
	if group == vpnGroup && strings.EqualFold(node, "DIRECT") {
		return fmt.Errorf("DIRECT запрещён для защищённого VPN selector")
	}
	return apiCtx(ctx, "PUT", "/proxies/"+url.PathEscape(group), M{"name": node}, nil)
}

func TestDelay(group string) (map[string]int, error) {
	return TestDelayContext(context.Background(), group)
}
func TestDelayContext(ctx context.Context, group string) (map[string]int, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := map[string]int{}
	err := doCtrl(ctx, delayBudget, "GET", "/group/"+url.PathEscape(group)+"/delay?url="+url.QueryEscape("https://www.gstatic.com/generate_204")+"&timeout=4000", nil, &out)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err == nil {
		return out, nil
	}
	var te *ctrlTransportError
	if errors.As(err, &te) {
		if isTimeoutErr(te.err) {
			// The controller is probably still probing: /version
			// answers instantly even while a group test is running.
			// If it answers, the honest failure is the wait, not a
			// dead mihomo (1.3.12).
			var v struct {
				Version string `json:"version"`
			}
			if apiCtx(ctx, "GET", "/version", nil, &v) == nil {
				return nil, fmt.Errorf("проверка серверов заняла слишком много времени — попробуйте ещё раз")
			}
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, fmt.Errorf("mihomo не отвечает: %v", te.err)
	}
	return nil, err
}

// ---------------- controller readiness (status) ----------------

var (
	readyMu       sync.Mutex
	readyAt       time.Time
	readyOK       bool
	readyPID      int
	readyRestarts int
	readyPort     int
)

// readyCacheTTL bounds how often the status path probes the
// controller: the panel polls status every few seconds, and a hung
// engine must not stall every poll for a full controller timeout.
const readyCacheTTL = 5 * time.Second

// ctrlReady reports whether the controller actually answers — the
// honest «engine works» signal for the VPN page badge. The mihomo
// process can be alive while its controller is still warming up or
// hung: the badge said «работает» while ping said «не запущен»
// (2026-12-06).
func ctrlReady() bool {
	if !engineProcRunning() {
		return false
	}
	state := osx.ProcStatus(procName)
	port := Load().CtrlPort
	readyMu.Lock()
	defer readyMu.Unlock()
	if readyPID == state.PID && readyRestarts == state.Restarts && readyPort == port && time.Since(readyAt) < readyCacheTTL {
		return readyOK
	}
	var v struct {
		Version string `json:"version"`
	}
	readyOK = api("GET", "/version", nil, &v) == nil
	readyPID, readyRestarts, readyPort = state.PID, state.Restarts, port
	readyAt = time.Now()
	return readyOK
}

func isTimeoutErr(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ue *url.Error
	return errors.As(err, &ue) && ue.Timeout()
}

func RefreshProviders() error {
	var r struct {
		Providers map[string]struct {
			VehicleType string `json:"vehicleType"`
		} `json:"providers"`
	}
	if err := api("GET", "/providers/proxies", nil, &r); err != nil {
		return err
	}
	for name, p := range r.Providers {
		if p.VehicleType == "HTTP" {
			_ = api("PUT", "/providers/proxies/"+url.PathEscape(name), nil, nil)
		}
	}
	return nil
}

// pinsBudget bounds the whole applyPins run: waiting for the controller
// plus applying the pins. Variable so tests can shrink it.
var pinsBudget = 12 * time.Second

// applyPins restores user-pinned servers after a restart. It waits for the
// controller to answer instead of sleeping a fixed 3 s, and it never
// swallows a Select error: every failure lands in manager.log. Blowing the
// budget is logged, not treated as an engine failure — Restart has already
// succeeded by the time applyPins runs (it is a goroutine).
func applyPins(c Config) {
	applyPinsForProcess(c, osx.ProcState{})
}

func applyPinsForProcess(c Config, state osx.ProcState) {
	current := func() bool {
		if !state.Managed {
			return true
		}
		p := osx.ProcStatus(procName)
		return p.Running && p.PID == state.PID && p.Restarts == state.Restarts
	}
	ctx, cancel := context.WithTimeout(context.Background(), pinsBudget)
	defer cancel()
	deadline, _ := ctx.Deadline()
	for {
		if !current() {
			return
		}
		var v struct {
			Version string `json:"version"`
		}
		if err := apiCtx(ctx, "GET", "/version", nil, &v); err == nil {
			break
		}
		if time.Now().After(deadline) {
			app.Logf("routing: контроллер не ответил за %s — пины не применены", pinsBudget)
			return
		}
		select {
		case <-ctx.Done():
			app.Logf("routing: контроллер не ответил за %s — пины не применены", pinsBudget)
			return
		case <-time.After(250 * time.Millisecond):
		}
	}
	used := map[string]bool{}
	if c.Steer.Enabled {
		used["WARP"] = true
	}
	pin := func(group, node string) {
		if !current() {
			return
		}
		err := selectCtx(ctx, group, node)
		if err != nil {
			app.Logf("routing: пин %s → %s не применён: %v", group, node, err)
		}
	}
	for _, s := range c.Sections {
		if !s.Enabled {
			continue
		}
		g := groupName(s, used)
		if s.Pinned != "" {
			pin(g, s.Pinned)
		}
	}
	if !current() {
		return
	}
	if err := restoreVPNPin(ctx, c); err != nil {
		app.Logf("routing: восстановление VPN-пина не подтверждено: %v", err)
	}
}

func Traffic() (up, down int64) {
	var r struct {
		Up   int64 `json:"uploadTotal"`
		Down int64 `json:"downloadTotal"`
	}
	if api("GET", "/connections", nil, &r) == nil {
		return r.Up, r.Down
	}
	return 0, 0
}

// splitDomainsCIDR separates a mixed list into domains and addresses/subnets.
func splitDomainsCIDR(s string) (domains, nets string) {
	var d, n []string
	for _, x := range splitList(s) {
		if ip := net.ParseIP(strings.Split(x, "/")[0]); ip != nil {
			n = append(n, x)
		} else {
			d = append(d, x)
		}
	}
	return strings.Join(d, "\n"), strings.Join(n, "\n")
}
