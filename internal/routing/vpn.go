package routing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

// The VPN page (1.3.0): user subscriptions of any common format, parsed by
// the manager itself into inline mihomo proxies. One engine, one TUN — the
// VPN group joins the generated config next to Forkozz sections and Steer.
// Design: files/design-130-vpn.md + goldfish-130-consolidated.md.

type VPNSub struct {
	ID        string `json:"id"` // v1, v2, …
	Name      string `json:"name"`
	URL       string `json:"url,omitempty"` // "" = pasted text, source in state/vpn/<id>.src
	Kind      string `json:"kind"`          // clash | links, detected at parse time
	Enabled   bool   `json:"enabled"`
	UpdatedAt int64  `json:"updated_at"`
	LastError string `json:"last_error,omitempty"`
	Nodes     int    `json:"nodes"`   // good servers at the last successful parse
	Skipped   int    `json:"skipped"` // problem entries at the last successful parse
	Up        int64  `json:"up,omitempty"`
	Down      int64  `json:"down,omitempty"`
	Total     int64  `json:"total,omitempty"` // 0 = unlimited or unknown
	Expire    int64  `json:"expire,omitempty"`
}

type VPNBuckets struct {
	VPN    string `json:"vpn"`
	Direct string `json:"direct"`
	Zapret string `json:"zapret"`
}

type VPNConfig struct {
	Enabled    bool       `json:"enabled"`
	Subs       []VPNSub   `json:"subs"`
	ActiveSub  string     `json:"active_sub"`  // selection identity: sub ID…
	ActiveName string     `json:"active_name"` // …plus the node's display name in it
	AutoUpdate string     `json:"auto_update"` // "" | 6h | 12h | 24h
	LastAuto   int64      `json:"last_auto"`
	Buckets    VPNBuckets `json:"buckets"`
	// BucketsOff (1.3.13): the bucket entries the user switched off —
	// the same line format as Buckets, matched case-insensitively.
	// A parallel list (not a flag on the entry) keeps the storage a
	// plain string list: old configs simply have no off-list, which
	// migrates losslessly to «everything on», and the routing.json
	// file — hence every .zmb backup — carries the state as-is.
	BucketsOff VPNBuckets `json:"buckets_off"`
	// BucketWarnings holds the unrecognized lines of the last bucket save
	// so the page can show them after the apply job finishes.
	BucketWarnings []string `json:"bucket_warnings,omitempty"`
	// AutoExclude lists country codes that auto-selection must skip.
	// Manual server choice is not affected.
	AutoExclude []string `json:"auto_exclude,omitempty"`
}

const (
	vpnGroup     = "VPN"
	vpnAutoGroup = "VPN · авто"
	maxNodesAll  = 1000
)

// ---------------- storage ----------------

func vpnDir() string                { return app.P("state", "vpn") }
func vpnCachePath(id string) string { return app.P("state", "vpn", id+".json") }
func vpnSrcPath(id string) string   { return app.P("state", "vpn", id+".src") }

type vpnCache struct {
	Nodes []ParsedNode `json:"nodes"`
}

// vpnMu guards subscription fetch/parse/cache-swap. It is never held while
// calling apply()/Restart() (those re-enter cache reads via Generate).
var vpnMu sync.Mutex

func loadCache(id string) []ParsedNode {
	b := app.ReadText(vpnCachePath(id))
	if b == "" {
		return nil
	}
	var c vpnCache
	if err := json.Unmarshal([]byte(b), &c); err != nil {
		return nil
	}
	for i := range c.Nodes {
		if c.Nodes[i].Proxy == nil {
			continue
		}
		if !validServerAddress(fmt.Sprint(c.Nodes[i].Proxy["server"])) {
			c.Nodes[i].Proxy = nil
			c.Nodes[i].Bad = "неверный адрес сервера"
		}
	}
	return c.Nodes
}

func saveCache(id string, nodes []ParsedNode) error {
	b, err := json.Marshal(vpnCache{Nodes: nodes})
	if err != nil {
		return err
	}
	return app.WriteFileAtomic(vpnCachePath(id), b)
}

func loadAllCaches(c Config) map[string][]ParsedNode {
	out := map[string][]ParsedNode{}
	for _, s := range c.VPN.Subs {
		out[s.ID] = loadCache(s.ID)
	}
	return out
}

// ---------------- name assignment ----------------

// groupNames computes Forkozz section group names exactly as Generate does,
// with the VPN group names reserved up front: a section literally named
// «VPN» gets a suffix instead of colliding with the VPN groups (mihomo -t
// would reject the whole config).
func groupNames(c Config) (map[string]string, map[string]bool) {
	used := map[string]bool{"DIRECT": true, "REJECT": true, "GLOBAL": true}
	if c.astraEnabled() {
		used[astraName] = true
		used[datagramName] = true
	}
	if c.VPN.Enabled {
		used[vpnGroup] = true
		used[vpnAutoGroup] = true
	}
	needWarp := c.Steer.Enabled
	for _, s := range c.Sections {
		if s.Enabled && (s.Mode == "warp" || s.Chain == "warp") {
			needWarp = true
		}
	}
	if needWarp {
		used["WARP"] = true
	}
	names := map[string]string{}
	for _, s := range c.Sections {
		if s.Enabled {
			names[s.ID] = groupName(s, used)
		}
	}
	return names, used
}

type vpnNodeRef struct {
	SubID string
	Sub   string // sub display name
	Node  ParsedNode
	Cfg   string // unique name in the generated config; "" for bad nodes
}

// collectFrom assigns unique config names to all good nodes of enabled
// subscriptions. Single source used by Generate, Status and Select.
// It deliberately does NOT check the master VPN switch: the page must
// list the subscription's servers and accept a choice while VPN is off
// (1.3.1 showed «Серверов пока нет» for a downloaded subscription until
// the switch was flipped). Every caller that feeds the generated config
// — Generate, applyPins — checks c.VPN.Enabled itself, so nothing leaks
// into a live config from here.
func collectFrom(c Config, caches map[string][]ParsedNode) []vpnNodeRef {
	_, used := groupNames(c)
	var out []vpnNodeRef
	good := 0
	for _, sub := range c.VPN.Subs {
		if !sub.Enabled {
			continue
		}
		for _, n := range caches[sub.ID] {
			ref := vpnNodeRef{SubID: sub.ID, Sub: sub.Name, Node: n}
			if n.Bad == "" && good < maxNodesAll {
				cfg := n.Name
				for i := 2; used[cfg]; i++ {
					cfg = fmt.Sprintf("%s (%d)", n.Name, i)
				}
				used[cfg] = true
				ref.Cfg = cfg
				good++
			}
			out = append(out, ref)
		}
	}
	return out
}

func collectVPN(c Config) []vpnNodeRef {
	vpnMu.Lock()
	defer vpnMu.Unlock()
	return collectFrom(c, loadAllCaches(c))
}

// vpnGoodNodes counts good nodes of enabled subscriptions. The single
// caller checks the master VPN switch before asking.
func vpnGoodNodes(c Config) int {
	n := 0
	for _, r := range collectVPN(c) {
		if r.Cfg != "" {
			n++
		}
	}
	return n
}

// activeCfg resolves the stored selection {sub, name} to a config name;
// "" means auto (never chosen, or the node is gone).
func activeCfg(c Config, refs []vpnNodeRef) string {
	if c.VPN.ActiveSub == "" {
		return ""
	}
	for _, r := range refs {
		if r.SubID == c.VPN.ActiveSub && r.Node.Name == c.VPN.ActiveName && r.Cfg != "" {
			return r.Cfg
		}
	}
	return ""
}

// vpnProxiesGroups builds the proxies + groups fragment for Generate and
// for the standalone mihomo -t validation of a candidate cache set.
func autoExcludedSet(c Config) map[string]bool {
	out := map[string]bool{}
	for _, raw := range c.VPN.AutoExclude {
		if code := strings.ToUpper(strings.TrimSpace(raw)); code != "" {
			out[code] = true
		}
	}
	return out
}

func vpnProxiesGroups(c Config, caches map[string][]ParsedNode) (proxies []M, groups []M, names []string) {
	refs := collectFrom(c, caches)
	excluded := autoExcludedSet(c)
	var autoNames []string
	for _, r := range refs {
		if r.Cfg == "" {
			continue
		}
		px := M{}
		for k, v := range r.Node.Proxy {
			px[k] = v
		}
		px["name"] = r.Cfg
		proxies = append(proxies, px)
		names = append(names, r.Cfg)
		if !excluded[strings.ToUpper(r.Node.Country.Code)] {
			autoNames = append(autoNames, r.Cfg)
		}
	}
	if len(names) == 0 {
		return proxies, nil, names
	}
	if len(autoNames) == 0 {
		autoNames = names // never build an empty url-test group
	}
	groups = []M{
		{"name": vpnAutoGroup, "type": "url-test", "proxies": autoNames,
			"url": "https://www.gstatic.com/generate_204", "interval": 300, "tolerance": 50, "lazy": false},
		{"name": vpnGroup, "type": "select", "proxies": append([]string{vpnAutoGroup}, names...)},
	}
	return proxies, groups, names
}

// ---------------- fetch ----------------

// maskSubURL renders a subscription URL safe for logs and error texts:
// the host stays (the user recognises his provider by it), the path and
// the query — where the personal token lives — are hidden.
func maskSubURL(rawurl string) string {
	u, err := url.Parse(rawurl)
	if err != nil || u.Host == "" {
		return "ссылка подписки"
	}
	return u.Scheme + "://" + u.Host + "/…"
}

// scrubSubURL removes every trace of a subscription URL (full form, path,
// query, token) from an error text before it can reach a log or the
// stored LastError. Transport errors embed the full URL via *url.Error —
// that is exactly how a token would leak.
func scrubSubURL(text, rawurl string) string {
	if rawurl == "" {
		return text
	}
	text = strings.ReplaceAll(text, rawurl, maskSubURL(rawurl))
	if u, err := url.Parse(rawurl); err == nil {
		for _, frag := range []string{u.EscapedPath(), u.RawQuery, u.Query().Encode()} {
			if len(frag) > 3 {
				text = strings.ReplaceAll(text, frag, "…")
			}
		}
	}
	return text
}

// setErr records a subscription failure in LastError with the sub's own
// URL scrubbed out — LastError is persisted and shown on the sub's card.
func (s *VPNSub) setErr(err error) {
	if err == nil {
		s.LastError = ""
		return
	}
	s.LastError = scrubSubURL(err.Error(), s.URL)
}

// subUserAgents is the request-identity cascade for subscription fetches.
// Panels gate on the client string: some answer only clash clients, some
// cut unknown ones mid-connection (a bare EOF), some serve an HTML page
// to anything but a browser. One fixed UA (1.3.0) lost to all of those.
var subUserAgents = []string{
	"clash.meta",
	"clash-verge/v2.2.0",
	"sing-box/1.11.0",
	"Happ/1.60.0",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36",
}

// The fetch machinery — failure classes, the hardened HTTP/1.1
// client, the three download paths — lives in internal/app since
// 1.3.16 (app.Fail / app.ClassifyError / app.WalkPaths), shared with
// component downloads and version checks. The aliases keep this
// file's cascade code reading as it did in 1.3.9, when the machinery
// was born here: fetchFail is one failed attempt; next=true means
// another identity (or one retry of the same one, for transport
// failures) may still succeed; class says HOW the attempt ended —
// an answer from the provider is final (another path gets the same
// answer), a dead connection or a failed name lookup is exactly
// what another path can fix.
type fetchFail = app.Fail

type fetchClass = app.FailClass

const (
	fetchAnswered  = app.ClassAnswered
	fetchTransport = app.ClassTransport
	fetchDNS       = app.ClassDNS
)

// Per-path total budgets of one subscription fetch (the 1.3.9 values,
// named in 1.3.16): the direct path gets the longest, the fallbacks
// are rescue attempts, not second full downloads.
const (
	subFetchDirectBudget = 60 * time.Second
	subFetchDoHBudget    = 30 * time.Second
	subFetchSOCKSBudget  = 45 * time.Second
)

// fetchSubOnce makes a single download attempt with one User-Agent
// over one path's client.
func fetchSubOnce(ctx context.Context, rawurl, ua string, client *http.Client) (string, VPNSub, error) {
	var info VPNSub
	req, err := http.NewRequestWithContext(ctx, "GET", rawurl, nil)
	if err != nil {
		return "", info, &fetchFail{Err: err}
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.7")
	resp, err := client.Do(req)
	if err != nil {
		// The shared classifier (app.ClassifyError): *url.Error embeds
		// the full URL — it keeps only the cause, classes a dead name
		// lookup as DNS and words a bare EOF in plain Russian.
		return "", info, app.ClassifyError(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", info, &fetchFail{Next: true, Err: fmt.Errorf("провайдер подписки ответил HTTP %d", resp.StatusCode)}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, (8<<20)+1))
	if err != nil {
		return "", info, &fetchFail{Next: true, Class: fetchTransport, Err: fmt.Errorf("сервер оборвал загрузку: %v", err)}
	}
	if len(b) > 8<<20 {
		return "", info, fmt.Errorf("подписка слишком большая (больше 8 МБ)")
	}
	head := strings.ToLower(string(b[:min(len(b), 512)]))
	if strings.Contains(head, "<html") || strings.Contains(head, "<!doctype") {
		return "", info, &fetchFail{Next: true, Err: fmt.Errorf("по ссылке пришла веб-страница, а не подписка")}
	}
	info.Up, info.Down, info.Total, info.Expire = parseSubInfo(resp.Header.Get("subscription-userinfo"))
	return strings.ReplaceAll(string(b), "\r", ""), info, nil
}

// fetchCascade walks the User-Agent cascade over one path's client
// (providers answer Clash YAML to a clash UA; those who don't send
// base64 — the parser takes both), with one retry per identity on
// transport failures. The returned class is the LAST failure's class;
// a non-cascade error (bad body, oversize) ends the walk at once.
func fetchCascade(ctx context.Context, rawurl string, client *http.Client) (string, VPNSub, error, fetchClass) {
	var info VPNSub
	var last error
	lastClass := fetchAnswered
	for _, ua := range subUserAgents {
		for try := 0; try < 2; try++ {
			body, got, err := fetchSubOnce(ctx, rawurl, ua, client)
			if err == nil {
				return body, got, nil, fetchAnswered
			}
			last = err
			ff, ok := err.(*fetchFail)
			if !ok || !ff.Next {
				return "", info, err, fetchAnswered
			}
			lastClass = ff.Class
			// A server that answered (HTTP status, web page) will not
			// change its mind for the same identity — move on. A
			// transport failure earns one retry first.
			if ff.Class == fetchAnswered {
				break
			}
			if try == 0 {
				select {
				case <-ctx.Done():
					return "", info, &fetchFail{Class: lastClass, Err: fmt.Errorf("превышено время ожидания")}, lastClass
				case <-time.After(600 * time.Millisecond):
				}
			}
		}
	}
	return "", info, last, lastClass
}

// subDoHLookup resolves the subscription host through encrypted DNS
// (the doh package's machinery), bypassing a poisoned or hijacked
// system resolver. Best effort: nil on any failure. A package var so
// The path providers (encrypted-DNS lookup, the local ByeDPI
// address and its SOCKS dial) are wired into app.Paths by core —
// since 1.3.16 the walk itself is the shared app.WalkPaths; the
// implementations that lived here in 1.3.9 moved to
// internal/core/wiring.go unchanged.

// humanFetchError renders the final fetch failure in plain words with
// the next action — the panel shows it verbatim on the sub's card.
func humanFetchError(rawurl string, err error, class fetchClass) error {
	host := maskSubURL(rawurl)
	cause := ""
	if err != nil {
		cause = scrubSubURL(err.Error(), rawurl)
	}
	switch class {
	case fetchDNS:
		return fmt.Errorf("не удалось скачать подписку (%s): не нашёлся адрес сервера подписки. Проверьте интернет и попробуйте обновить ещё раз", host)
	case fetchTransport:
		return fmt.Errorf("не удалось скачать подписку (%s): соединение с сервером обрывается (%s). Проверьте интернет и попробуйте ещё раз; если ошибка повторяется — откройте ссылку подписки в браузере: если и там не открывается, проблема у провайдера подписки", host, cause)
	default:
		return fmt.Errorf("не удалось скачать подписку (%s): %s", host, cause)
	}
}

// fetchSub downloads a subscription. Only http(s); the URL is the
// user's own, from his panel. Every error it returns is scrubbed of
// the URL: the token never reaches a log or LastError.
//
// The walk over the three paths (direct / encrypted-DNS addresses /
// local ByeDPI) is the shared app.WalkPaths since 1.3.16; what stays
// subscription-specific here is the attempt itself — the User-Agent
// cascade (fetchCascade) — and the human wording of the final error.
// A path is only tried when the previous one died at the connection
// level; once the provider ANSWERS (any status, a web page), that
// answer is final and is what the user sees.
func fetchSub(ctx context.Context, rawurl string) (string, VPNSub, error) {
	return fetchSubSay(ctx, rawurl, nil)
}

func fetchSubSay(ctx context.Context, rawurl string, say func(string, ...any)) (string, VPNSub, error) {
	var info VPNSub
	u, err := url.Parse(rawurl)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", info, fmt.Errorf("ссылка на подписку должна начинаться с http(s)://")
	}
	if app.Offline {
		return "", info, fmt.Errorf("нет сети (включён offline-режим)")
	}
	note := func(format string, a ...any) {
		if say != nil {
			say(format, a...)
		} else {
			app.Logf(format, a...)
		}
	}
	var body string
	var got VPNSub
	class, err := app.WalkPaths(ctx, rawurl, app.PathBudgets{
		Direct: subFetchDirectBudget,
		DoH:    subFetchDoHBudget,
		SOCKS:  subFetchSOCKSBudget,
	}, app.PathNotes{
		ToDoH:   "==> Обычное соединение с провайдером подписки не удалось — пробуем через зашифрованный DNS",
		ToSOCKS: "==> Пробуем скачать подписку через ByeDPI",
	}, note, func(c context.Context, client *http.Client, _ app.PathKind) (app.FailClass, error) {
		b, g, e, cl := fetchCascade(c, rawurl, client)
		if e == nil {
			body, got = b, g
		}
		return cl, e
	})
	if err == nil {
		return body, got, nil
	}
	return "", info, humanFetchError(rawurl, err, fetchClass(class))
}

// parseSubInfo parses "upload=…; download=…; total=…; expire=…".
func parseSubInfo(h string) (up, down, total, expire int64) {
	for _, part := range strings.Split(h, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		switch strings.TrimSpace(k) {
		case "upload":
			up = n
		case "download":
			down = n
		case "total":
			total = n
		case "expire":
			expire = n
		}
	}
	return
}

// ---------------- parse + validate + swap ----------------

// validateVPNSet runs mihomo -t on a minimal config (base + only the VPN
// fragment) in a TEMP file — the live config is never touched by a check.
// Skipped in Dev and when the binary is absent (Restart re-validates the
// full config on Windows anyway; the VM covers it via TestGenerateValid).
func validateVPNSet(c Config, caches map[string][]ParsedNode) error {
	if app.Dev || !app.Exists(exe()) {
		return nil
	}
	proxies, groups, _ := vpnProxiesGroups(c, caches)
	if len(proxies) == 0 {
		return nil
	}
	m := baseConfig(c)
	m["proxies"] = proxies
	m["proxy-groups"] = groups
	m["rules"] = []string{"MATCH,DIRECT"}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tmp := app.P("state", "vpn", "test-config.json")
	if err := app.WriteFileAtomic(tmp, b); err != nil {
		return err
	}
	out, err := osx.Run(nil, 30*time.Second, exe(), "-t", "-d", Dir(), "-f", tmp)
	if err != nil {
		return fmt.Errorf("mihomo отклонил серверы подписки: %s", lastLines(out, 3))
	}
	return nil
}

// stageSub parses a subscription body, validates the candidate cache set
// and swaps the sub's cache in. On success it returns an undo function
// restoring the previous cache (used when the following apply fails).
// sub.LastError is set on every failure path; counters move only on success.
func stageSub(c Config, sub *VPNSub, body string) (func(), error) {
	res, err := ParseSubscription(body)
	if err != nil {
		sub.setErr(err)
		return nil, err
	}
	if res.Good == 0 {
		err := fmt.Errorf("в подписке не нашлось ни одного рабочего сервера — оставлен прежний список")
		sub.setErr(err)
		return nil, err
	}
	vpnMu.Lock()
	caches := loadAllCaches(c)
	oldBytes := app.ReadText(vpnCachePath(sub.ID))
	caches[sub.ID] = res.Nodes
	if err := validateVPNSet(c, caches); err != nil {
		vpnMu.Unlock()
		sub.setErr(err)
		return nil, err
	}
	if err := saveCache(sub.ID, res.Nodes); err != nil {
		vpnMu.Unlock()
		return nil, err
	}
	vpnMu.Unlock()
	sub.Kind = res.Kind
	sub.Nodes = res.Good
	sub.Skipped = len(res.Nodes) - res.Good
	sub.UpdatedAt = time.Now().Unix()
	sub.LastError = ""
	undo := func() {
		vpnMu.Lock()
		defer vpnMu.Unlock()
		if oldBytes == "" {
			app.Remove(vpnCachePath(sub.ID))
		} else {
			_ = app.WriteText(vpnCachePath(sub.ID), oldBytes)
		}
	}
	return undo, nil
}

// applyVPN saves the config and applies it; on failure it undoes the cache
// swap and re-applies, so a broken update never replaces a working setup.
func applyVPN(ctx context.Context, c Config, say func(string, ...any), undo func()) error {
	if err := apply(ctx, c, say); err != nil {
		if undo != nil {
			undo()
			_ = apply(ctx, c, say)
		}
		return err
	}
	return nil
}

func subByID(c Config, id string) *VPNSub {
	for i := range c.VPN.Subs {
		if c.VPN.Subs[i].ID == id {
			return &c.VPN.Subs[i]
		}
	}
	return nil
}

func newSubID(c Config) string {
	for i := 1; ; i++ {
		id := fmt.Sprintf("v%d", i)
		if subByID(c, id) == nil {
			return id
		}
	}
}

func validSubName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("у подписки должно быть имя")
	}
	if len([]rune(name)) > 60 {
		return "", fmt.Errorf("имя подписки длиннее 60 символов")
	}
	return name, nil
}

// ---------------- operations (called from web/api.go) ----------------

// VPNAdd adds a subscription from the one-field input: a lone http(s) URL
// becomes a URL subscription, anything else is pasted source text.
func VPNAdd(ctx context.Context, content string, say func(string, ...any)) (VPNSub, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return VPNSub{}, fmt.Errorf("вставьте ссылку на подписку или её текст")
	}
	mu.Lock()
	c := Load()
	mu.Unlock()
	sub := VPNSub{ID: newSubID(c), Enabled: true}
	var body string
	if !strings.Contains(content, "\n") && (strings.HasPrefix(content, "http://") || strings.HasPrefix(content, "https://")) {
		sub.URL = content
		if u, err := url.Parse(content); err == nil && u.Host != "" {
			sub.Name = u.Host
		} else {
			sub.Name = "Подписка"
		}
		for _, s := range c.VPN.Subs {
			if s.URL == content {
				return VPNSub{}, fmt.Errorf("такая подписка уже есть: «%s»", s.Name)
			}
		}
		say("==> Скачиваем подписку %s", sub.Name)
		b, info, err := fetchSubSay(ctx, content, say)
		if err != nil {
			return VPNSub{}, err
		}
		body = b
		sub.Up, sub.Down, sub.Total, sub.Expire = info.Up, info.Down, info.Total, info.Expire
		// The download took its time: re-load and re-check before
		// appending, so the save below cannot roll back panel edits
		// made meanwhile (same lost update as bughunt 1.3.9/1).
		mu.Lock()
		c = Load()
		mu.Unlock()
		for _, s := range c.VPN.Subs {
			if s.URL == content {
				return VPNSub{}, fmt.Errorf("такая подписка уже есть: «%s»", s.Name)
			}
		}
		sub.ID = newSubID(c)
	} else {
		sub.Name = fmt.Sprintf("Подписка %d", len(c.VPN.Subs)+1)
		body = content
	}
	c.VPN.Subs = append(c.VPN.Subs, sub)
	staged := subByID(c, sub.ID)
	undo, err := stageSub(c, staged, body)
	if err != nil {
		return VPNSub{}, err
	}
	_ = undo // a fresh add has nothing to roll back to; cache stays valid
	if sub.URL == "" {
		if err := app.WriteText(vpnSrcPath(sub.ID), body); err != nil {
			return VPNSub{}, err
		}
	}
	say("==> Подписка «%s»: серверов %d, с проблемами %d", staged.Name, staged.Nodes, staged.Skipped)
	return *staged, applyVPN(ctx, c, say, nil)
}

// VPNUpdate refetches a URL subscription (manual «Обновить»). The
// download can take minutes, so the result lands on a FRESHLY loaded
// config: saving the snapshot taken before the download silently
// rolled back whatever the user did in the panel meanwhile — the
// lost update the auto-update suffered from (bughunt 1.3.9/1).
func VPNUpdate(ctx context.Context, id string, say func(string, ...any)) error {
	mu.Lock()
	c := Load()
	mu.Unlock()
	sub := subByID(c, id)
	if sub == nil {
		return fmt.Errorf("подписка не найдена")
	}
	if sub.URL == "" {
		return fmt.Errorf("текстовая подписка не обновляется по сети — измените её текст через «Изменить»")
	}
	say("==> Скачиваем подписку «%s»", sub.Name)
	fetchedURL := sub.URL
	body, info, err := fetchSubSay(ctx, fetchedURL, say)
	mu.Lock()
	c = Load()
	mu.Unlock()
	sub = subByID(c, id)
	if sub == nil {
		return fmt.Errorf("подписка удалена во время обновления")
	}
	if err != nil {
		sub.setErr(err)
		mu.Lock()
		_ = save(c)
		mu.Unlock()
		return err
	}
	if sub.URL != fetchedURL {
		return fmt.Errorf("ссылка подписки изменилась во время обновления — нажмите «Обновить» ещё раз")
	}
	sub.Up, sub.Down, sub.Total, sub.Expire = info.Up, info.Down, info.Total, info.Expire
	undo, err := stageSub(c, sub, body)
	if err != nil {
		mu.Lock()
		_ = save(c)
		mu.Unlock()
		return err
	}
	say("==> Серверов %d, с проблемами %d", sub.Nodes, sub.Skipped)
	return applyVPN(ctx, c, say, undo)
}

// VPNEdit renames a subscription, changes a URL subscription's URL
// (refetch), or replaces a text subscription's source (reparse).
func VPNEdit(ctx context.Context, id, name, rawurl, content string, say func(string, ...any)) error {
	name, err := validSubName(name)
	if err != nil {
		return err
	}
	mu.Lock()
	c := Load()
	mu.Unlock()
	sub := subByID(c, id)
	if sub == nil {
		return fmt.Errorf("подписка не найдена")
	}
	sub.Name = name
	if sub.URL != "" {
		if rawurl != "" && rawurl != sub.URL {
			for _, s := range c.VPN.Subs {
				if s.ID != id && s.URL == rawurl {
					return fmt.Errorf("такая подписка уже есть: «%s»", s.Name)
				}
			}
			say("==> Скачиваем подписку по новой ссылке")
			body, info, err := fetchSubSay(ctx, rawurl, say)
			if err != nil {
				return err
			}
			sub.URL = rawurl
			sub.Up, sub.Down, sub.Total, sub.Expire = info.Up, info.Down, info.Total, info.Expire
			undo, err := stageSub(c, sub, body)
			if err != nil {
				mu.Lock()
				_ = save(c)
				mu.Unlock()
				return err
			}
			return applyVPN(ctx, c, say, undo)
		}
		mu.Lock()
		err := save(c)
		mu.Unlock()
		return err
	}
	// text subscription: content replaces the source
	if strings.TrimSpace(content) == "" {
		return fmt.Errorf("текст подписки пуст")
	}
	undo, err := stageSub(c, sub, content)
	if err != nil {
		mu.Lock()
		_ = save(c)
		mu.Unlock()
		return err
	}
	if err := app.WriteText(vpnSrcPath(id), content); err != nil {
		return err
	}
	return applyVPN(ctx, c, say, undo)
}

// VPNSource returns the stored source text of a text subscription (for
// the edit dialog). URL subscriptions have no stored source.
func VPNSource(id string) (string, error) {
	c := Load()
	sub := subByID(c, id)
	if sub == nil {
		return "", fmt.Errorf("подписка не найдена")
	}
	if sub.URL != "" {
		return "", fmt.Errorf("у подписки по ссылке нет хранимого текста")
	}
	return app.ReadText(vpnSrcPath(id)), nil
}

// VPNDelete removes a subscription, its source and its cache.
func VPNDelete(ctx context.Context, id string) error {
	mu.Lock()
	c := Load()
	mu.Unlock()
	if subByID(c, id) == nil {
		return fmt.Errorf("подписка не найдена")
	}
	var out []VPNSub
	for _, s := range c.VPN.Subs {
		if s.ID != id {
			out = append(out, s)
		}
	}
	c.VPN.Subs = out
	app.Remove(vpnCachePath(id), vpnSrcPath(id))
	return apply(ctx, c, nil)
}

// VPNSubToggle enables/disables one subscription.
func VPNSubToggle(ctx context.Context, id string, on bool) error {
	mu.Lock()
	c := Load()
	mu.Unlock()
	sub := subByID(c, id)
	if sub == nil {
		return fmt.Errorf("подписка не найдена")
	}
	sub.Enabled = on
	return apply(ctx, c, nil)
}

// VPNEnable is the page's main switch. Turning VPN on turns Mixomo off
// (its settings and config file stay — only the mode flag flips) and says
// so in the job log.
func VPNEnable(ctx context.Context, on bool, say func(string, ...any)) error {
	if Load().Standalone() {
		return errors.New("сначала отключите самостоятельный режим ASTRA в разделе «Система»")
	}
	if on {
		if !Installed() {
			return fmt.Errorf("сначала установите Mihomo — кнопка на карточке движка выше")
		}
		if app.S().DirectAll {
			return app.ErrDirectAll
		}
		return applyWithPreparation(ctx, Config{}, say, nil, func(ctx context.Context, old Config) (Config, error) {
			next, err := prepareManualVPNEnable(ctx, old)
			if err == nil && old.Mixomo.Enabled && say != nil {
				say("==> Адреса VPN проверены; при применении VPN заменит Mixomo")
			}
			return next, err
		})
	}
	mu.Lock()
	c := Load()
	mu.Unlock()
	c.VPN.Enabled = false
	return apply(ctx, c, say)
}

// The manual selector and background pin restore share a bounded gate.
// Never hold the routing config mutex across controller I/O: a silent
// Mihomo must not prevent unrelated settings from being read or saved.
var vpnSelectionGate = make(chan struct{}, 1)
var vpnSelectionBudget = 5 * time.Second

// Context-aware controller seam for local regression tests.
var vpnSelectNode = selectCtx

func lockVPNSelection(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case vpnSelectionGate <- struct{}{}:
		if err := ctx.Err(); err != nil {
			<-vpnSelectionGate
			return err
		}
		return nil
	}
}

func unlockVPNSelection() { <-vpnSelectionGate }

// stageSub may hold vpnMu during mihomo config validation. Do not wait
// for that lock while holding mu: unrelated configuration writes must
// continue even when subscription validation stalls. Keep the existing
// mu -> vpnMu lock order, but acquire both without an unbounded wait.
func lockVPNSelectionConfig(ctx context.Context, needsCache bool) error {
	t := time.NewTicker(10 * time.Millisecond)
	defer t.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if mu.TryLock() {
			if !needsCache || vpnMu.TryLock() {
				return nil
			}
			mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}

func unlockVPNSelectionConfig(needsCache bool) {
	if needsCache {
		vpnMu.Unlock()
	}
	mu.Unlock()
}

// VPNSelect keeps the existing public contract for CLI and panel callers.
func VPNSelect(cfgName string) error {
	return VPNSelectContext(context.Background(), cfgName)
}

// VPNSelectContext serializes persistence and controller application.
// A request that times out waiting for the gate does not change settings.
func VPNSelectContext(parent context.Context, cfgName string) (retErr error) {
	ctx, cancel := context.WithTimeout(parent, vpnSelectionBudget)
	defer cancel()
	if err := lockVPNSelection(ctx); err != nil {
		return fmt.Errorf("не удалось дождаться переключения VPN: %w", err)
	}
	defer unlockVPNSelection()
	automatic := cfgName == "" || cfgName == vpnAutoGroup
	if automatic {
		cfgName = vpnAutoGroup
	}

	// The read/modify/save transaction must use the current config under
	// mu, not a stale full snapshot captured before another writer.
	c, err := func() (Config, error) {
		if err := lockVPNSelectionConfig(ctx, !automatic); err != nil {
			return Config{}, err
		}
		defer unlockVPNSelectionConfig(!automatic)
		c := Load()
		if err := ctx.Err(); err != nil {
			return c, err
		}
		if automatic {
			c.VPN.ActiveSub, c.VPN.ActiveName = "", ""
		} else {
			found := false
			for _, r := range collectFrom(c, loadAllCaches(c)) {
				if r.Cfg == cfgName && r.Cfg != "" {
					c.VPN.ActiveSub, c.VPN.ActiveName = r.SubID, r.Node.Name
					found = true
					break
				}
			}
			if !found {
				return c, fmt.Errorf("сервер не найден — обновите страницу")
			}
		}
		if err := ctx.Err(); err != nil {
			return c, err
		}
		return c, save(c)
	}()
	if err != nil {
		return err
	}
	if !c.VPN.Enabled || !engineProcRunning() || app.S().DirectAll || c.TrafficMode == TrafficModeDirect {
		return nil // preference only; never start a stopped/disabled component
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("выбор сохранён, применение не подтверждено: %w", err)
	}
	// Status() can trigger a synchronous foreign-policy scan/restart.
	// Only process liveness is needed here, and all writes use one seam.
	if err := vpnSelectNode(ctx, vpnGroup, cfgName); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if automatic {
			return fmt.Errorf("автовыбор сохранён, но не применён: %w", err)
		}
		return fmt.Errorf("сервер сохранён, но не применён: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("выбор сохранён, применение не подтверждено: %w", err)
	}
	return nil
}

// restoreVPNPin is the VPN branch of applyPins. Call it instead of the
// generic retrying pin closure, once per engine startup/recovery.
// Ignore an obsolete snapshot, and avoid sending a redundant PUT when
// the controller already has the desired node. No blind write retries.
func restoreVPNPin(parent context.Context, snapshot Config) error {
	ctx, cancel := context.WithTimeout(parent, vpnSelectionBudget)
	defer cancel()
	if err := lockVPNSelection(ctx); err != nil {
		return err
	}
	defer unlockVPNSelection()

	c := Load()
	if !snapshot.VPN.Enabled || !c.VPN.Enabled || !engineProcRunning() || app.S().DirectAll || c.TrafficMode == TrafficModeDirect ||
		c.CtrlPort != snapshot.CtrlPort || c.Secret != snapshot.Secret ||
		c.VPN.ActiveSub != snapshot.VPN.ActiveSub || c.VPN.ActiveName != snapshot.VPN.ActiveName {
		return nil
	}
	target := vpnAutoGroup
	if c.VPN.ActiveSub != "" {
		// The cache lock can be held by subscription validation; wait
		// only within the selection budget, without holding mu.
		if err := lockVPNSelectionConfig(ctx, true); err != nil {
			return err
		}
		current := Load()
		same := current.VPN.Enabled && current.CtrlPort == c.CtrlPort && current.Secret == c.Secret &&
			current.VPN.ActiveSub == c.VPN.ActiveSub && current.VPN.ActiveName == c.VPN.ActiveName &&
			current.TrafficMode != TrafficModeDirect
		if same {
			c = current
			if cfg := activeCfg(c, collectFrom(c, loadAllCaches(c))); cfg != "" {
				target = cfg
			}
		}
		unlockVPNSelectionConfig(true)
		if !same {
			return nil
		}
	}

	// Check the actual selection first. An inaccessible or malformed
	// controller is not permission to issue repeated mutating requests.
	var group struct {
		Now string `json:"now"`
	}
	if err := apiCtx(ctx, "GET", "/proxies/"+url.PathEscape(vpnGroup), nil, &group); err != nil {
		return err
	}
	if group.Now == "" {
		return fmt.Errorf("контроллер не сообщил текущий выбор VPN")
	}
	if group.Now == target {
		return nil
	}

	// Settings may change outside this gate (disable, reload, subscription
	// update). Re-read before the single PUT; never intentionally apply
	// an obsolete selection or one belonging to a replaced controller.
	current := Load()
	if !current.VPN.Enabled || !engineProcRunning() || app.S().DirectAll || current.TrafficMode == TrafficModeDirect ||
		current.CtrlPort != c.CtrlPort || current.Secret != c.Secret ||
		current.VPN.ActiveSub != c.VPN.ActiveSub || current.VPN.ActiveName != c.VPN.ActiveName {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := vpnSelectNode(ctx, vpnGroup, target); err != nil {
		return err
	}
	return ctx.Err()
}

// ---------------- ping ----------------

var (
	pingMu         sync.Mutex
	pingAt         int64
	pingRes        map[string]int
	pingGeneration uint64
	livePingCancel context.CancelFunc
)

// engineProcRunning reports whether the mihomo process exists at
// all. A variable so tests can stub the process table (the pattern
// of strayPids/killPid in engine.go).
var engineProcRunning = func() bool { return osx.ProcStatus(procName).Running }

// The ping readiness budget: right after a start the controller
// needs seconds before /proxies answers, and one attempt gets only
// the short ctrlTimeout — a single failed attempt is not a stopped
// engine (the 2026-12-06 panel report). Variables so tests can
// shrink them (the delayBudget pattern).
var (
	pingReadyBudget = 15 * time.Second
	pingRetryDelay  = 750 * time.Millisecond
)

// VPNPing delay-tests every VPN node at once through the mihomo
// controller (it probes the group members in parallel itself).
func VPNPing() (map[string]int, error) {
	return VPNPingContext(context.Background())
}

// VPNPingContext propagates the caller's cancellation all the way to
// the controller. An older, slower request may not publish stale delays.
func VPNPingContext(ctx context.Context) (map[string]int, error) {
	pingMu.Lock()
	pingGeneration++
	generation := pingGeneration
	pingRes, pingAt = nil, 0
	pingMu.Unlock()

	groups, err := groupsForPingContext(ctx)
	if err != nil {
		return nil, err
	}
	var found bool
	nodes := map[string]bool{}
	for _, g := range groups {
		if g.Name == vpnGroup {
			found = true
		}
		if g.Name == vpnAutoGroup {
			for _, n := range g.Nodes {
				if n.Name != "" {
					nodes[n.Name] = true
				}
			}
		}
	}
	if !found {
		return nil, fmt.Errorf("группа VPN не запущена — включите VPN и дождитесь запуска движка")
	}
	if len(nodes) == 0 {
		return nil, fmt.Errorf("нет узлов VPN для проверки")
	}
	d, err := TestDelayContext(ctx, vpnAutoGroup)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !engineProcRunning() {
		return nil, fmt.Errorf("движок остановился во время проверки")
	}
	// Missing or nonpositive delays mean that a known node did not respond.
	// Unknown response keys must not be used to claim a reachable VPN.
	measured := make(map[string]int, len(nodes))
	reachable := 0
	for name := range nodes {
		if ms := d[name]; ms > 0 {
			measured[name] = ms
			reachable++
		} else {
			measured[name] = 0
		}
	}
	pingMu.Lock()
	defer pingMu.Unlock()
	if generation != pingGeneration {
		return nil, fmt.Errorf("проверка заменена более новой")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pingRes = make(map[string]int, len(measured))
	for name, ms := range measured {
		pingRes[name] = ms
	}
	pingAt = time.Now().Unix()
	if reachable == 0 {
		return measured, fmt.Errorf("ни один из %d узлов VPN не ответил", len(nodes))
	}
	return measured, nil
}

// groupsForPing polls the controller until it answers or the
// readiness budget runs out, telling «process is gone» apart from
// «controller is not answering yet»: any single failed call used to
// be reported as «движок не запущен» even with mihomo alive and
// serving traffic (2026-12-06). Only failures that can heal by
// waiting are retried (1.3.18): a transport error (nobody listening
// yet) and a 5xx (the API still warming up). A 401/403, another 4xx
// or an undecodable answer will not heal — the poll returns at
// once instead of burning the whole budget on a hopeless wait. The
// budget itself is a context deadline, so an in-flight call is
// bounded by it too.
func groupsForPing() ([]Group, error) { return groupsForPingContext(context.Background()) }
func groupsForPingContext(parent context.Context) ([]Group, error) {
	if err := parent.Err(); err != nil {
		return nil, err
	}
	if !engineProcRunning() {
		return nil, fmt.Errorf("движок не запущен — включите VPN и дождитесь запуска")
	}
	ctx, cancel := context.WithTimeout(parent, pingReadyBudget)
	defer cancel()
	for {
		groups, err := groupsCtx(ctx)
		if err := parent.Err(); err != nil {
			return nil, err
		}
		if err == nil {
			return groups, nil
		}
		if !engineProcRunning() {
			return nil, fmt.Errorf("движок не запущен — включите VPN и дождитесь запуска")
		}
		if !pingRetryable(err) {
			var se *ctrlStatusError
			if errors.As(err, &se) {
				return nil, fmt.Errorf("контроллер отклонил запрос: %v", err)
			}
			return nil, fmt.Errorf("контроллер вернул непонятный ответ: %v", err)
		}
		select {
		case <-ctx.Done():
			if err := parent.Err(); err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("движок запущен, но контроллер не отвечает — подождите несколько секунд и попробуйте ещё раз")
		case <-time.After(pingRetryDelay):
		}
	}
}

// pingRetryable classifies a controller failure for the readiness
// poll: transport errors and 5xx statuses may heal while mihomo
// warms up; everything else (4xx, undecodable answers) is final.
func pingRetryable(err error) bool {
	var te *ctrlTransportError
	if errors.As(err, &te) {
		return true
	}
	var se *ctrlStatusError
	if errors.As(err, &se) {
		return se.code >= 500
	}
	return false
}

func lastPing() (map[string]int, int64) {
	pingMu.Lock()
	defer pingMu.Unlock()
	copy := make(map[string]int, len(pingRes))
	for name, delay := range pingRes {
		copy[name] = delay
	}
	return copy, pingAt
}

// ---------------- buckets (простая маршрутизация) ----------------

// bucketEntry classifies one bucket line into a mihomo rule.
// Returns ("", false) for lines that are neither a domain, an address
// nor a program.
func bucketEntry(line, target string) (string, bool) {
	l := strings.TrimSpace(line)
	if l == "" {
		return "", false
	}
	if base := bucketBase(l); strings.HasSuffix(strings.ToLower(base), ".exe") {
		if strings.TrimSpace(base[:len(base)-4]) == "" || strings.Contains(l, "://") ||
			strings.ContainsAny(base, ",:\"<>|?*\x00\r\n\t") {
			return "", false
		}
		return "PROCESS-NAME," + base + "," + target, true
	}
	if ip := net.ParseIP(strings.Split(l, "/")[0]); ip != nil || strings.Contains(l, "/") {
		n := l
		if !strings.Contains(n, "/") {
			if strings.Contains(n, ":") {
				n += "/128"
			} else {
				n += "/32"
			}
		}
		if _, _, err := net.ParseCIDR(n); err == nil {
			kind := "IP-CIDR"
			if strings.Contains(n, ":") {
				kind = "IP-CIDR6"
			}
			return kind + "," + n + "," + target + ",no-resolve", true
		}
		return "", false
	}
	d := normDomain(l)
	if domRx.MatchString(d) {
		return "DOMAIN-SUFFIX," + d + "," + target, true
	}
	return "", false
}

// bucketRules compiles a bucket list into rules (generation side: invalid
// lines are skipped — the save path reports them to the user).
func bucketRules(list, target string) (rules []string, hasProc bool) {
	for _, l := range splitLines(list) {
		if r, ok := bucketEntry(l, target); ok {
			rules = append(rules, r)
			if strings.HasPrefix(r, "PROCESS-NAME,") {
				hasProc = true
			}
		}
	}
	return
}

// bucketOffKeys normalizes an off-list into a lookup set: entries
// match by trimmed, case-folded line text (domains are case-folded by
// normDomain at rule time, program names compare EqualFold too).
func bucketOffKeys(off string) map[string]bool {
	m := map[string]bool{}
	for _, l := range splitLines(off) {
		m[strings.ToLower(strings.TrimSpace(l))] = true
	}
	return m
}

// activeList returns the bucket list with the switched-off entries
// removed — the only view generation and ExplainRoute may use (1.3.13).
func activeList(list, off string) string {
	if strings.TrimSpace(off) == "" {
		return list
	}
	offKeys := bucketOffKeys(off)
	var keep []string
	for _, l := range splitLines(list) {
		if !offKeys[strings.ToLower(strings.TrimSpace(l))] {
			keep = append(keep, l)
		}
	}
	return strings.Join(keep, "\n")
}

// activeBuckets applies the off-lists of all three buckets.
func (c Config) activeBuckets() VPNBuckets {
	return VPNBuckets{
		VPN:    activeList(c.VPN.Buckets.VPN, c.VPN.BucketsOff.VPN),
		Direct: activeList(c.VPN.Buckets.Direct, c.VPN.BucketsOff.Direct),
		Zapret: activeList(c.VPN.Buckets.Zapret, c.VPN.BucketsOff.Zapret),
	}
}

// validateBucketsOff cleans the off-lists against the already-cleaned
// buckets: an off entry survives only while its line is a valid entry
// of the same bucket (a deleted or edited line drops its off state
// with it). Survivors take the bucket line's own spelling, so the
// page can pair them back up exactly.
func validateBucketsOff(b, off VPNBuckets) VPNBuckets {
	cleanOne := func(list, offList string) string {
		if strings.TrimSpace(offList) == "" {
			return ""
		}
		byKey := map[string]string{}
		for _, l := range splitLines(list) {
			byKey[strings.ToLower(strings.TrimSpace(l))] = strings.TrimSpace(l)
		}
		var keep []string
		seen := map[string]bool{}
		for _, l := range splitLines(offList) {
			k := strings.ToLower(strings.TrimSpace(l))
			if main, ok := byKey[k]; ok && !seen[k] {
				keep = append(keep, main)
				seen[k] = true
			}
		}
		return strings.Join(keep, "\n")
	}
	return VPNBuckets{
		VPN:    cleanOne(b.VPN, off.VPN),
		Direct: cleanOne(b.Direct, off.Direct),
		Zapret: cleanOne(b.Zapret, off.Zapret),
	}
}

// validateBuckets cleans the three lists and reports unrecognized lines.
func validateBuckets(b VPNBuckets) (VPNBuckets, []string) {
	clean := func(list string) string {
		var keep []string
		for _, l := range splitLines(list) {
			if _, ok := bucketEntry(l, "DIRECT"); ok {
				keep = append(keep, strings.TrimSpace(l))
			}
		}
		return strings.Join(keep, "\n")
	}
	var warnings []string
	for _, pair := range []struct {
		title string
		list  string
	}{{"Через VPN", b.VPN}, {"Напрямую", b.Direct}, {"Через Zapret", b.Zapret}} {
		for _, l := range splitLines(pair.list) {
			if _, ok := bucketEntry(l, "DIRECT"); !ok {
				warnings = append(warnings, fmt.Sprintf("«%s» в списке «%s» — не похоже на сайт, адрес или программу, пропущено", l, pair.title))
			}
		}
	}
	return VPNBuckets{VPN: clean(b.VPN), Direct: clean(b.Direct), Zapret: clean(b.Zapret)}, warnings
}

func withRouteLists(current Config, edit VPNConfig) Config {
	current.VPN.Buckets = edit.Buckets
	current.VPN.BucketsOff = edit.BucketsOff
	current.VPN.BucketWarnings = edit.BucketWarnings
	return current
}

// Validate new conflicts before replacing a working configuration. Old
// incompatible lists must still be editable one entry at a time.
func checkNewProcessRules(previous, next Config) error {
	st := app.S()
	if st.DirectAll || next.TrafficMode == TrafficModeDirect || !(st.ZapretEnabled || st.Zapret2Enabled) || pausedZapretScope(next) {
		return nil
	}
	if pausedZapretScope(previous) {
		if err := zapretConflict(next); err != nil {
			return fmt.Errorf("Правила не изменены. Добавление сайта возобновит работу Zapret. %w", err)
		}
	}
	if next.TrafficMode == TrafficModeVPN {
		domains, ips := zapretScopeContent(next)
		if err := zapret.CheckProposedScope(len(domains) > 0, len(ips) > 0); err != nil {
			return fmt.Errorf("Правила не изменены. %w", err)
		}
	}
	b := next.activeBuckets()
	if !hasProtectedProcess(b) || managedVPNProcessProtection(next) {
		return nil
	}
	old := previous.activeBuckets()
	for _, pair := range [][2]string{{old.Direct, b.Direct}, {old.VPN, b.VPN}} {
		existing := make(map[string]bool)
		for _, line := range splitLines(pair[0]) {
			existing[strings.ToLower(bucketBase(line))] = true
		}
		for _, line := range splitLines(pair[1]) {
			if rule, ok := bucketEntry(line, "DIRECT"); ok && strings.HasPrefix(rule, "PROCESS-NAME,") &&
				!existing[strings.ToLower(bucketBase(line))] {
				return fmt.Errorf("Маршрут для %s не изменён. %w", bucketBase(line), zapretConflict(next))
			}
		}
	}
	return nil
}

// VPNSetBuckets saves the three routing lists and their disabled entries.
func VPNSetBuckets(ctx context.Context, b, off VPNBuckets) error {
	return VPNSetBucketsChecked(ctx, b, off, nil)
}

func VPNSetBucketsChecked(ctx context.Context, b, off VPNBuckets, expected *VPNRuleExpectation) error {
	clean, warnings := validateBuckets(b)
	mu.Lock()
	c := Load()
	mu.Unlock()
	c.VPN.Buckets = clean
	c.VPN.BucketsOff = validateBucketsOff(clean, off)
	c.VPN.BucketWarnings = warnings
	return applyWithRuleExpectation(ctx, c, nil, expected, true)
}

// VPNSetAuto validates and saves the auto-update interval.
func VPNSetAuto(v string) error {
	switch v {
	case "", "6h", "12h", "24h":
	default:
		return fmt.Errorf("интервал автообновления: выкл, 6, 12 или 24 часа")
	}
	mu.Lock()
	c := Load()
	c.VPN.AutoUpdate = v
	err := save(c)
	mu.Unlock()
	return err
}

// VPNSetAutoExclude saves countries skipped by the auto-selection group.
func VPNSetAutoExclude(ctx context.Context, codes []string) error {
	seen := map[string]bool{}
	clean := make([]string, 0, len(codes))
	for _, raw := range codes {
		code := strings.ToUpper(strings.TrimSpace(raw))
		if code == "" {
			continue
		}
		if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
			return fmt.Errorf("неверный код страны: %s", raw)
		}
		if seen[code] {
			continue
		}
		seen[code] = true
		clean = append(clean, code)
	}
	mu.Lock()
	c := Load()
	mu.Unlock()
	good, kept := 0, 0
	for _, r := range collectVPN(c) {
		if r.Cfg == "" {
			continue
		}
		good++
		if !seen[strings.ToUpper(r.Node.Country.Code)] {
			kept++
		}
	}
	if good > 0 && kept == 0 {
		return fmt.Errorf("нельзя исключить все страны из автовыбора")
	}
	c.VPN.AutoExclude = clean
	return apply(ctx, c, nil)
}

// ---------------- auto-update (Tick hook) ----------------

var vpnAutoBusy atomic.Bool

// vpnTick is called from routing.Tick every minute; the heavy work runs
// in a goroutine so the core scheduler loop never blocks on the network.
func vpnTick(ctx context.Context, now time.Time) {
	c := Load()
	if !c.VPN.Enabled || c.VPN.AutoUpdate == "" || !Installed() {
		return
	}
	iv := map[string]time.Duration{"6h": 6 * time.Hour, "12h": 12 * time.Hour, "24h": 24 * time.Hour}[c.VPN.AutoUpdate]
	if iv == 0 || (c.VPN.LastAuto > 0 && now.Sub(time.Unix(c.VPN.LastAuto, 0)) < iv) {
		return
	}
	hasURL := false
	for _, s := range c.VPN.Subs {
		if s.Enabled && s.URL != "" {
			hasURL = true
		}
	}
	if !hasURL {
		return
	}
	if !vpnAutoBusy.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer vpnAutoBusy.Store(false)
		vpnAutoRun(ctx, now)
	}()
}

// vpnAutoRun refreshes every enabled URL subscription. Downloads
// take minutes, so results are staged onto one fresh load and saved
// onto ANOTHER (bughunt 1.3.9/1): the old code saved the snapshot
// taken before the downloads, silently rolling back any panel edit
// made meanwhile — a subscription the user had just deleted came
// back from the dead. LastAuto advances only when at least one
// download succeeded (bughunt 1.3.9/2): a provider outage at
// auto-update time used to postpone the next try by the full
// 6/12/24 h interval; a total failure now retries in 15 minutes.
func vpnAutoRun(ctx context.Context, now time.Time) {
	mu.Lock()
	snap := Load()
	mu.Unlock()
	type fetchResult struct {
		id, url string
		body    string
		info    VPNSub
		err     error
	}
	var results []fetchResult
	attempted, succeeded := 0, 0
	for _, s := range snap.VPN.Subs {
		if !s.Enabled || s.URL == "" {
			continue
		}
		attempted++
		body, info, err := fetchSubSay(ctx, s.URL, nil)
		if err == nil {
			succeeded++
		}
		results = append(results, fetchResult{s.ID, s.URL, body, info, err})
	}
	// Stage onto a fresh load (no lock held: staging validates with
	// mihomo and can take seconds per subscription).
	work := Load()
	changed := false
	for _, r := range results {
		sub := subByID(work, r.id)
		if sub == nil || sub.URL != r.url {
			continue // deleted or re-pointed in the panel meanwhile
		}
		if r.err != nil {
			sub.setErr(r.err)
			continue
		}
		sub.Up, sub.Down, sub.Total, sub.Expire = r.info.Up, r.info.Down, r.info.Total, r.info.Expire
		oldBytes := app.ReadText(vpnCachePath(sub.ID))
		if _, err := stageSub(work, sub, r.body); err != nil {
			continue // LastError set by stageSub; old cache untouched
		}
		if app.ReadText(vpnCachePath(sub.ID)) != oldBytes {
			changed = true
		}
	}
	// Save onto the freshest load, copying only this run's own fields —
	// the window left for a lost update is the seconds of staging,
	// not the minutes of downloading.
	mu.Lock()
	c := Load()
	for _, r := range results {
		dst := subByID(c, r.id)
		src := subByID(work, r.id)
		if dst == nil || src == nil || dst.URL != r.url {
			continue
		}
		dst.Up, dst.Down, dst.Total, dst.Expire = src.Up, src.Down, src.Total, src.Expire
		dst.Kind, dst.Nodes, dst.Skipped = src.Kind, src.Nodes, src.Skipped
		dst.UpdatedAt, dst.LastError = src.UpdatedAt, src.LastError
	}
	switch {
	case attempted == 0 || succeeded > 0:
		c.VPN.LastAuto = now.Unix()
	default: // every download failed — retry in 15 minutes
		iv := map[string]time.Duration{"6h": 6 * time.Hour, "12h": 12 * time.Hour, "24h": 24 * time.Hour}[c.VPN.AutoUpdate]
		if iv > 15*time.Minute {
			c.VPN.LastAuto = now.Add(15*time.Minute - iv).Unix()
		} else {
			c.VPN.LastAuto = now.Unix()
		}
	}
	_ = save(c)
	mu.Unlock()
	// Refresh packet filters even when mihomo is stopped. Preserve
	// the user's stopped routing state.
	if changed {
		if err := refreshForeignPolicyForced(false, true); err != nil {
			app.Logf("routing: обновление исключений после подписки: %v", err)
		}
	}
}

// ---------------- traffic mode (1.3.9) ----------------

// The three default-route categories from the VPN page. Buckets and
// sections are explicit lists and outrank the mode; the mode is only
// the fallthrough for everything else (Generate's MATCH rule plus
// the Zapret engines' state, which the web layer applies — it owns
// both packages).
const (
	TrafficModeVPN    = "vpn"
	TrafficModeDirect = "direct"
	TrafficModeZapret = "zapret"
)

// protectedVPNTarget is shared by generation and explanation. Loss of
// endpoints is a denial, never permission to bypass the protected bucket.
func protectedVPNTarget(live bool) string {
	if live {
		return vpnGroup
	}
	return "REJECT"
}

func requiresVPNPolicy(c Config) bool {
	if c.TrafficMode == TrafficModeDirect {
		return false
	}
	rules, _ := bucketRules(c.activeBuckets().VPN, "REJECT")
	return c.TrafficMode == TrafficModeVPN || c.Standalone() && c.Astra.QUICVPN || len(rules) != 0
}

// CheckTrafficMode validates a mode switch without changing
// anything, so the caller can refuse BEFORE touching Zapret's state.
func CheckTrafficMode(mode string) error {
	c, err := loadChecked()
	if err != nil {
		return err
	}
	return checkTrafficMode(c, mode)
}

func checkTrafficMode(c Config, mode string) error {
	if c.Standalone() {
		return errors.New("Режим не изменён. Сейчас маршрутами управляет ASTRA. Вернуть обычные маршруты можно в разделе «Система → ASTRA для Windows»")
	}
	switch mode {
	case TrafficModeVPN, TrafficModeDirect, TrafficModeZapret:
	default:
		return fmt.Errorf("неизвестный режим трафика")
	}
	if mode == TrafficModeDirect {
		return nil
	}
	st := app.S()
	if st.DirectAll {
		return errors.New("Режим не изменён. На главной странице включено «Всё напрямую». Этот переключатель приостанавливает и VPN, и Zapret")
	}
	if mode == TrafficModeVPN {
		if c.Mixomo.Enabled {
			return errors.New("Режим не изменён. Маршруты задаёт файл Mixomo. Включите встроенный VPN в разделе «VPN и маршруты», чтобы перейти к управляемым маршрутам")
		}
		if !c.VPN.Enabled {
			return errors.New("Режим не изменён. Включите VPN в разделе «VPN и маршруты», чтобы использовать выбранный сервер")
		}
		if vpnGoodNodes(c) == 0 {
			return errors.New("Режим не изменён. В активных подписках нет доступных серверов VPN. Проверьте подписки")
		}
	}
	changed := c.TrafficMode != mode
	c.TrafficMode = mode
	if err := zapret.CheckSavedCompatibility(); err != nil {
		return fmt.Errorf("Режим не изменён. %w", err)
	}
	if mode == TrafficModeZapret || (st.ZapretEnabled || st.Zapret2Enabled) && !pausedZapretScope(c) {
		if err := zapretConflict(c); err != nil {
			return fmt.Errorf("Режим не изменён. %w", err)
		}
		if changed && mode == TrafficModeVPN {
			domains, ips := zapretScopeContent(c)
			if err := zapret.CheckProposedScope(len(domains) > 0, len(ips) > 0); err != nil {
				return fmt.Errorf("Режим не изменён. %w", err)
			}
		}
	}
	return nil
}

func describeTrafficModeApply(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("Режим сохранён. Применить полностью не удалось: %w", err)
}

// SetTrafficMode persists the mode and restarts the engine so the
// new MATCH rule takes effect. The Zapret half of the switch is the
// caller's job (web layer).
func SetTrafficMode(mode string, parent ...context.Context) error {
	ctx := routingContext(parent...)
	routingApplyMu.Lock()
	defer routingApplyMu.Unlock()
	previous, err := loadChecked()
	if err != nil {
		return err
	}
	if err := checkTrafficMode(previous, mode); err != nil {
		return err
	}
	next := previous
	next.TrafficMode = mode
	if mode != TrafficModeDirect && previous.TrafficMode != mode {
		if requiresVPNPolicy(next) && !Installed() {
			return errors.New("Режим не изменён. Для правил VPN нужен Mihomo. Установите его в разделе «VPN и маршруты»")
		}
		st := app.S()
		if (mode == TrafficModeZapret || !pausedZapretScope(next)) &&
			(st.ZapretEnabled && !zapret.Installed() || st.Zapret2Enabled && !zapret.Installed2()) {
			return errors.New("Режим не изменён. Выбранный движок Zapret не установлен. Проверьте его установку на странице Zapret")
		}
		if mode == TrafficModeZapret && !zapret.Installed() && !zapret.Installed2() {
			return errors.New("Режим не изменён. Установите Zapret или Zapret2, чтобы использовать этот маршрут")
		}
		if err := bucketDNSPrecheck(ctx, previous, next); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Keep concurrent server selections. Validate before closing the gate,
	// and stop the old strategy before changing the persisted scope.
	mu.Lock()
	c, err := loadChecked()
	if err == nil {
		err = checkTrafficMode(c, mode)
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = zapret.QuiesceRoutingPolicy(errRoutingPending)
	}
	if err == nil && c.TrafficMode != mode {
		c.TrafficMode = mode
		err = save(c)
		if err != nil {
			zapret.SetRoutingPolicyError(err)
		}
	}
	mu.Unlock()
	if err != nil {
		return err
	}
	// A repeated click still rebuilds damaged lists and rechecks the
	// strategy. Keep the existing TUN when its generated config matches.
	return describeTrafficModeApply(restartWithSnapshot(RefreshForeign(), true, false, ctx))
}

// ---------------- status for the page ----------------

type VPNNodeView struct {
	Name    string  `json:"name"`
	Cfg     string  `json:"cfg,omitempty"`
	SubID   string  `json:"sub_id"`
	Sub     string  `json:"sub"`
	Country Country `json:"country"`
	Bad     string  `json:"bad,omitempty"`
	Delay   int     `json:"delay"`  // ms, 0 = unknown/dead
	Pinged  bool    `json:"pinged"` // a ping run exists to judge by
	Active  bool    `json:"active"`
}

type VPNStatusInfo struct {
	Installed      bool          `json:"installed"`
	Running        bool          `json:"running"`
	Reconnecting   bool          `json:"reconnecting"`
	Ready          bool          `json:"ready"` // the controller answers, not just the process (1.3.17)
	Mode           string        `json:"mode"`
	MixomoOn       bool          `json:"mixomo_on"`
	DirectAll      bool          `json:"direct_all"`
	Enabled        bool          `json:"enabled"`
	ActiveLabel    string        `json:"active_label"` // "" = auto
	SelectionLost  bool          `json:"selection_lost"`
	AutoUpdate     string        `json:"auto_update"`
	Buckets        VPNBuckets    `json:"buckets"`
	BucketsOff     VPNBuckets    `json:"buckets_off"`
	BucketWarnings []string      `json:"bucket_warnings,omitempty"`
	AutoExclude    []string      `json:"auto_exclude"`
	Subs           []VPNSub      `json:"subs"`
	Nodes          []VPNNodeView `json:"nodes"`
	BestDelay      int           `json:"best_delay"`
	PingedAt       int64         `json:"pinged_at"`
	// Foreign VPNs (1.3.6): detection snapshot + peace flag for the page.
	Foreign    ForeignSnapshot `json:"foreign"`
	ForeignOff bool            `json:"foreign_off"`
	// Traffic mode (1.3.9): the chosen default-route category and
	// whether a Zapret engine is really up, so the page can warn
	// when the chosen mode cannot currently do its job.
	TrafficMode      string `json:"traffic_mode"`
	AstraQUICVPN     bool   `json:"astra_quic_vpn,omitempty"`
	ZapretOn         bool   `json:"zapret_on"`
	ZapretSuppressed bool   `json:"zapret_suppressed"`
	ZapretEmptyScope bool   `json:"zapret_empty_scope"`
	ZapretPreference bool   `json:"zapret_preference"`
}

func VPNStatus() VPNStatusInfo {
	saved := Load()
	c := saved.effectiveDesktop()
	s := app.S()
	engine := osx.ProcStatus(procName)
	st := VPNStatusInfo{
		Installed: Installed(), Running: engine.Running,
		Reconnecting: engine.Managed && !engine.Running,
		Ready:        engine.Running && ctrlReady(),
		Mode:         c.mode(), MixomoOn: c.Mixomo.Enabled, DirectAll: s.DirectAll,
		Enabled: c.VPN.Enabled, AutoUpdate: c.VPN.AutoUpdate, Buckets: saved.VPN.Buckets,
		BucketsOff:     c.VPN.BucketsOff,
		BucketWarnings: c.VPN.BucketWarnings,
		AutoExclude:    c.VPN.AutoExclude,
		Subs:           c.VPN.Subs,
		Foreign:        LoadForeignSnapshot(), ForeignOff: c.ForeignVPNOff,
		TrafficMode:      c.TrafficMode,
		AstraQUICVPN:     c.Standalone() && c.Astra.QUICVPN,
		ZapretSuppressed: c.Standalone() || c.TrafficMode == TrafficModeDirect || s.DirectAll,
		ZapretEmptyScope: !c.Standalone() && !s.DirectAll && pausedZapretScope(c),
		ZapretPreference: s.ZapretEnabled || s.Zapret2Enabled,
		ZapretOn: (s.ZapretEnabled && osx.ProcRunning(zapret.ProcName)) ||
			(s.Zapret2Enabled && osx.ProcRunning(zapret.Proc2Name)),
	}
	if st.Subs == nil {
		st.Subs = []VPNSub{}
	}
	if st.AutoExclude == nil {
		st.AutoExclude = []string{}
	}
	refs := collectVPN(c)
	delays, at := lastPing()
	st.PingedAt = at
	active := activeCfg(c, refs)
	if c.VPN.ActiveSub != "" {
		if sub := subByID(c, c.VPN.ActiveSub); sub != nil {
			st.ActiveLabel = sub.Name + " · " + c.VPN.ActiveName
		}
		st.SelectionLost = active == ""
	}
	excluded := autoExcludedSet(c)
	for _, r := range refs {
		nv := VPNNodeView{Name: r.Node.Name, Cfg: r.Cfg, SubID: r.SubID, Sub: r.Sub,
			Country: r.Node.Country, Bad: r.Node.Bad, Active: r.Cfg != "" && r.Cfg == active}
		if delay, measured := delays[r.Cfg]; at > 0 && r.Cfg != "" && measured {
			nv.Pinged = true
			nv.Delay = delay
			if nv.Delay > 0 && !excluded[strings.ToUpper(r.Node.Country.Code)] && (st.BestDelay == 0 || nv.Delay < st.BestDelay) {
				st.BestDelay = nv.Delay
			}
		}
		st.Nodes = append(st.Nodes, nv)
	}
	if st.Nodes == nil {
		st.Nodes = []VPNNodeView{}
	}
	return st
}
