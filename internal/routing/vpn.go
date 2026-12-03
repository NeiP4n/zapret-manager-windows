package routing

import (
	"context"
	"encoding/json"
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
	// BucketWarnings holds the unrecognized lines of the last bucket save
	// so the page can show them after the apply job finishes.
	BucketWarnings []string `json:"bucket_warnings,omitempty"`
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
func vpnProxiesGroups(c Config, caches map[string][]ParsedNode) (proxies []M, groups []M, names []string) {
	refs := collectFrom(c, caches)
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
	}
	if len(names) == 0 {
		return proxies, nil, names
	}
	groups = []M{
		{"name": vpnAutoGroup, "type": "url-test", "proxies": names,
			"url": "https://www.gstatic.com/generate_204", "interval": 300, "tolerance": 50, "lazy": false},
		{"name": vpnGroup, "type": "select", "proxies": append(append([]string{vpnAutoGroup}, names...), "DIRECT")},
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

// fetchFail is one failed fetchSub attempt; next=true means another
// identity (or one retry of the same one, for transport failures) may
// still succeed.
type fetchFail struct {
	next bool
	err  error
}

func (f *fetchFail) Error() string { return f.err.Error() }

// fetchSubOnce makes a single download attempt with one User-Agent.
func fetchSubOnce(ctx context.Context, rawurl, ua string) (string, VPNSub, error) {
	var info VPNSub
	req, err := http.NewRequestWithContext(ctx, "GET", rawurl, nil)
	if err != nil {
		return "", info, &fetchFail{err: err}
	}
	req.Header.Set("User-Agent", ua)
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		// *url.Error embeds the full URL — keep only the cause.
		cause := err
		if ue, ok := err.(*url.Error); ok {
			cause = ue.Err
		}
		return "", info, &fetchFail{next: true, err: fmt.Errorf("соединение не удалось: %v", cause)}
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", info, &fetchFail{next: true, err: fmt.Errorf("провайдер подписки ответил HTTP %d", resp.StatusCode)}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, (8<<20)+1))
	if err != nil {
		return "", info, &fetchFail{next: true, err: fmt.Errorf("сервер оборвал загрузку: %v", err)}
	}
	if len(b) > 8<<20 {
		return "", info, fmt.Errorf("подписка слишком большая (больше 8 МБ)")
	}
	head := strings.ToLower(string(b[:min(len(b), 512)]))
	if strings.Contains(head, "<html") || strings.Contains(head, "<!doctype") {
		return "", info, &fetchFail{next: true, err: fmt.Errorf("по ссылке пришла веб-страница, а не подписка")}
	}
	info.Up, info.Down, info.Total, info.Expire = parseSubInfo(resp.Header.Get("subscription-userinfo"))
	return strings.ReplaceAll(string(b), "\r", ""), info, nil
}

// fetchSub downloads a subscription, walking the User-Agent cascade with
// a retry per identity on transport failures (providers answer Clash
// YAML to a clash UA; those who don't send base64 — the parser takes
// both) and reads the subscription-userinfo header. Every error it
// returns is scrubbed of the URL: the token never reaches a log or
// LastError. Only http(s); the URL is the user's own, from his panel.
func fetchSub(ctx context.Context, rawurl string) (string, VPNSub, error) {
	var info VPNSub
	u, err := url.Parse(rawurl)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", info, fmt.Errorf("ссылка на подписку должна начинаться с http(s)://")
	}
	if app.Offline {
		return "", info, fmt.Errorf("нет сети (включён offline-режим)")
	}
	cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	var last error
	for _, ua := range subUserAgents {
		for try := 0; try < 2; try++ {
			body, got, err := fetchSubOnce(cctx, rawurl, ua)
			if err == nil {
				return body, got, nil
			}
			last = err
			ff, ok := err.(*fetchFail)
			if !ok || !ff.next {
				return "", info, fmt.Errorf("%s: %v", maskSubURL(rawurl), scrubSubURL(err.Error(), rawurl))
			}
			// A server that answered (HTTP status, web page) will not
			// change its mind for the same identity — move on. A
			// transport failure (EOF, reset) earns one retry first.
			if !strings.HasPrefix(ff.err.Error(), "соединение не удалось") && !strings.HasPrefix(ff.err.Error(), "сервер оборвал") {
				break
			}
			if try == 0 {
				select {
				case <-cctx.Done():
					return "", info, fmt.Errorf("не удалось скачать подписку (%s): превышено время ожидания", maskSubURL(rawurl))
				case <-time.After(600 * time.Millisecond):
				}
			}
		}
	}
	return "", info, fmt.Errorf("не удалось скачать подписку (%s): %v", maskSubURL(rawurl), scrubSubURL(last.Error(), rawurl))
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
		b, info, err := fetchSub(ctx, content)
		if err != nil {
			return VPNSub{}, err
		}
		body = b
		sub.Up, sub.Down, sub.Total, sub.Expire = info.Up, info.Down, info.Total, info.Expire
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

// VPNUpdate refetches a URL subscription (manual «Обновить»).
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
	body, info, err := fetchSub(ctx, sub.URL)
	if err != nil {
		sub.setErr(err)
		mu.Lock()
		_ = save(c)
		mu.Unlock()
		return err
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
			body, info, err := fetchSub(ctx, rawurl)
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
	if on {
		if !Installed() {
			return fmt.Errorf("сначала установите Mihomo — кнопка на карточке движка выше")
		}
		if app.S().DirectAll {
			return app.ErrDirectAll
		}
	}
	mu.Lock()
	c := Load()
	mu.Unlock()
	if on && c.Mixomo.Enabled {
		c.Mixomo.Enabled = false
		say("==> Mixomo выключен: у движка один режим, теперь это VPN и секции")
	}
	c.VPN.Enabled = on
	return apply(ctx, c, say)
}

// VPNSelect stores the chosen node ({sub, name} identity) and applies it
// to the running engine when there is one. "" selects auto.
func VPNSelect(cfgName string) error {
	mu.Lock()
	c := Load()
	mu.Unlock()
	if cfgName == "" || cfgName == vpnAutoGroup {
		c.VPN.ActiveSub, c.VPN.ActiveName = "", ""
		mu.Lock()
		if err := save(c); err != nil {
			mu.Unlock()
			return err
		}
		mu.Unlock()
		if c.VPN.Enabled && Status().Running {
			_ = Select(vpnGroup, vpnAutoGroup)
		}
		return nil
	}
	for _, r := range collectVPN(c) {
		if r.Cfg == cfgName {
			c.VPN.ActiveSub, c.VPN.ActiveName = r.SubID, r.Node.Name
			mu.Lock()
			err := save(c)
			mu.Unlock()
			if err != nil {
				return err
			}
			// While the switch is off the stored pair is enough: it is
			// applied when VPN is enabled, and a running engine may be
			// serving a Mixomo config with no VPN group to select in.
			if c.VPN.Enabled && Status().Running {
				return Select(vpnGroup, cfgName)
			}
			return nil
		}
	}
	return fmt.Errorf("сервер не найден — обновите страницу")
}

// ---------------- ping ----------------

var (
	pingMu   sync.Mutex
	pingAt   int64
	pingRes  map[string]int
	pingOnce sync.Once
)

// VPNPing delay-tests every VPN node at once through the mihomo
// controller (it probes the group members in parallel itself).
func VPNPing() (map[string]int, error) {
	groups, err := Groups()
	if err != nil {
		return nil, fmt.Errorf("движок не запущен — включите VPN и дождитесь запуска")
	}
	found := false
	for _, g := range groups {
		if g.Name == vpnGroup {
			found = true
		}
	}
	if !found {
		return nil, fmt.Errorf("группа VPN не запущена — включите VPN и дождитесь запуска движка")
	}
	d, err := TestDelay(vpnAutoGroup)
	if err != nil {
		return nil, err
	}
	pingMu.Lock()
	pingRes, pingAt = d, time.Now().Unix()
	pingMu.Unlock()
	return d, nil
}

func lastPing() (map[string]int, int64) {
	pingMu.Lock()
	defer pingMu.Unlock()
	return pingRes, pingAt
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
	if strings.HasSuffix(strings.ToLower(l), ".exe") {
		base := l
		if i := max(strings.LastIndex(base, `\`), strings.LastIndex(base, "/")); i >= 0 {
			base = base[i+1:]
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

// VPNSetBuckets saves the three routing lists and applies them; the
// unrecognized lines are kept in the config for the page to display.
func VPNSetBuckets(ctx context.Context, b VPNBuckets) error {
	clean, warnings := validateBuckets(b)
	mu.Lock()
	c := Load()
	mu.Unlock()
	c.VPN.Buckets = clean
	c.VPN.BucketWarnings = warnings
	return apply(ctx, c, nil)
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

func vpnAutoRun(ctx context.Context, now time.Time) {
	mu.Lock()
	c := Load()
	mu.Unlock()
	changed := false
	for i := range c.VPN.Subs {
		sub := &c.VPN.Subs[i]
		if !sub.Enabled || sub.URL == "" {
			continue
		}
		body, info, err := fetchSub(ctx, sub.URL)
		if err != nil {
			sub.setErr(err)
			continue
		}
		sub.Up, sub.Down, sub.Total, sub.Expire = info.Up, info.Down, info.Total, info.Expire
		oldBytes := app.ReadText(vpnCachePath(sub.ID))
		undo, err := stageSub(c, sub, body)
		if err != nil {
			continue // LastError set by stageSub; old cache untouched
		}
		_ = undo
		if app.ReadText(vpnCachePath(sub.ID)) != oldBytes {
			changed = true
		}
	}
	mu.Lock()
	c.VPN.LastAuto = now.Unix()
	_ = save(c)
	mu.Unlock()
	// Restart only a running engine: an auto-update must not resurrect
	// one the user stopped by hand.
	if changed && osx.ProcStatus(procName).Running {
		_ = Restart()
	}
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
	Mode           string        `json:"mode"`
	MixomoOn       bool          `json:"mixomo_on"`
	DirectAll      bool          `json:"direct_all"`
	Enabled        bool          `json:"enabled"`
	ActiveLabel    string        `json:"active_label"` // "" = auto
	SelectionLost  bool          `json:"selection_lost"`
	AutoUpdate     string        `json:"auto_update"`
	Buckets        VPNBuckets    `json:"buckets"`
	BucketWarnings []string      `json:"bucket_warnings,omitempty"`
	Subs           []VPNSub      `json:"subs"`
	Nodes          []VPNNodeView `json:"nodes"`
	BestDelay      int           `json:"best_delay"`
	PingedAt       int64         `json:"pinged_at"`
	// Foreign VPNs (1.3.6): detection snapshot + peace flag for the page.
	Foreign    ForeignSnapshot `json:"foreign"`
	ForeignOff bool            `json:"foreign_off"`
}

func VPNStatus() VPNStatusInfo {
	MaybeRefreshForeign() // page-open detection point (Р-4), throttled
	c := Load()
	st := VPNStatusInfo{
		Installed: Installed(), Running: osx.ProcStatus(procName).Running,
		Mode: c.mode(), MixomoOn: c.Mixomo.Enabled, DirectAll: app.S().DirectAll,
		Enabled: c.VPN.Enabled, AutoUpdate: c.VPN.AutoUpdate, Buckets: c.VPN.Buckets,
		BucketWarnings: c.VPN.BucketWarnings,
		Subs:           c.VPN.Subs,
		Foreign:        LoadForeignSnapshot(), ForeignOff: c.ForeignVPNOff,
	}
	if st.Subs == nil {
		st.Subs = []VPNSub{}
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
	for _, r := range refs {
		nv := VPNNodeView{Name: r.Node.Name, Cfg: r.Cfg, SubID: r.SubID, Sub: r.Sub,
			Country: r.Node.Country, Bad: r.Node.Bad, Active: r.Cfg != "" && r.Cfg == active}
		if at > 0 && r.Cfg != "" {
			nv.Pinged = true
			nv.Delay = delays[r.Cfg]
			if nv.Delay > 0 && (st.BestDelay == 0 || nv.Delay < st.BestDelay) {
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
