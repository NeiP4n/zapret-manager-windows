package routing

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

type StatusInfo struct {
	Error     string        `json:"error,omitempty"`
	Installed bool          `json:"installed"`
	UI        bool          `json:"ui"`
	UIURL     string        `json:"ui_url,omitempty"`
	Mode      string        `json:"mode"`
	Running   bool          `json:"running"`
	Ready     bool          `json:"ready"`
	Proc      osx.ProcState `json:"proc"`
	Config    Config        `json:"config"`
	Services  []Service     `json:"services"`
	Warp      int           `json:"warp_accounts"`
	Log       []string      `json:"log"`
	ListsAt   int64         `json:"lists_at"`
	// Foreign VPNs (1.3.6): the last detection snapshot and the peace flag.
	Foreign    ForeignSnapshot `json:"foreign"`
	ForeignOff bool            `json:"foreign_off"`
}

// EngineRunning reports whether the supervised mihomo process is
// up — the very fact Status().Running carries, without building the
// whole panel payload (foreign-VPN detection, the service list, the
// log tail). The tray control channel reads it on a deadline: its
// status must never pay for a detection scan (1.3.14).
func EngineRunning() bool { return osx.ProcStatus(procName).Running }

func Status() StatusInfo {
	c, loadErr := loadChecked()
	if c.Standalone() {
		c.VPN.Enabled = c.VPN.Enabled && c.Astra.QUICVPN
		c.TrafficMode = soloMode
	}
	st := StatusInfo{Installed: Installed(), UI: UIInstalled(), Mode: c.mode(), Proc: osx.ProcStatus(procName),
		Config: c, Services: allServices(), Warp: len(loadWarp()), Log: osx.TailLog(procName, 12), ListsAt: c.ListsAt,
		Foreign: LoadForeignSnapshot(), ForeignOff: c.ForeignVPNOff}
	st.Running = st.Proc.Running
	st.Config.Secret = ""
	if loadErr != nil {
		st.Error = "Не удалось прочитать настройки маршрутизации"
		return st
	}
	if st.Running {
		st.Ready = statusControllerReady(st.Proc)
	}
	if st.UI {
		st.UIURL = fmt.Sprintf("http://127.0.0.1:%d/ui/#/setup?hostname=127.0.0.1&port=%d&secret=%s", c.CtrlPort, c.CtrlPort, c.Secret)
	}
	return st
}

// apply saves config, refreshes missing lists and restarts the engine.
func apply(ctx context.Context, c Config, say func(string, ...any), bucketsOnly ...bool) error {
	return applyWithRuleExpectation(ctx, c, say, nil, bucketsOnly...)
}

func applyWithRuleExpectation(ctx context.Context, c Config, say func(string, ...any), expected *VPNRuleExpectation, bucketsOnly ...bool) error {
	return applyWithPreparation(ctx, c, say, expected, nil, bucketsOnly...)
}

type routingPreparation func(context.Context, Config) (Config, error)

func applyWithPreparation(ctx context.Context, c Config, say func(string, ...any), expected *VPNRuleExpectation, prepare routingPreparation, bucketsOnly ...bool) (retErr error) {
	if err := ctx.Err(); err != nil {
		return err
	}
	routingApplyMu.Lock()
	defer routingApplyMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	fastBuckets := len(bucketsOnly) > 0 && bucketsOnly[0]
	mu.Lock()
	previous := Load()
	if fastBuckets {
		c = withRouteLists(previous, c.VPN)
		if err := checkNewProcessRules(previous, c); err != nil {
			mu.Unlock()
			return err
		}
	}
	mu.Unlock()
	if prepare != nil {
		var err error
		c, err = prepare(ctx, previous)
		if err != nil {
			return err
		}
	}
	if expected == nil && reflect.DeepEqual(previous, c) && EngineRunning() && zapret.RoutingPolicyHealthy() {
		return nil
	}
	if fastBuckets {
		if expected != nil && !expected.matches(previous.VPN.Buckets, previous.VPN.BucketsOff) {
			return fmt.Errorf("правила изменились; обновите список и повторите")
		}
		if err := bucketDNSPrecheck(ctx, previous, c); err != nil {
			return err
		}
	}
	// Bucket edits do not change service catalogs. The policy publisher checks
	// the resulting files and closes the packet gate before publishing changes.
	// Avoid stopping healthy engines before that comparison can be made.
	if !fastBuckets && prepare == nil {
		if err := zapret.QuiesceRoutingPolicy(errRoutingPending); err != nil {
			return err
		}
	}
	mu.Lock()
	if err := ctx.Err(); err != nil {
		mu.Unlock()
		return err
	}

	if prepare != nil && !reflect.DeepEqual(previous, Load()) {
		mu.Unlock()
		return fmt.Errorf("настройки маршрутизации изменились при проверке VPN; повторите")
	}
	// Do not write a stale whole Config for a bucket-only edit. Keep
	// concurrent settings and compare exactly under the same lock as save.
	if fastBuckets {
		latest := Load()
		if expected != nil && !expected.matches(latest.VPN.Buckets, latest.VPN.BucketsOff) {
			mu.Unlock()
			return fmt.Errorf("правила изменились; обновите список и повторите")
		}
		c = withRouteLists(latest, c.VPN)
		if err := checkNewProcessRules(latest, c); err != nil {
			mu.Unlock()
			return err
		}
	}

	err := save(c)
	mu.Unlock()
	if err != nil {
		// Prepared edits were checked without quiescing; a failed write
		// does not invalidate the already published runtime.
		if prepare == nil {
			zapret.SetRoutingPolicyError(err)
		}
		return err
	}
	// The desired configuration is now saved. If cancellation prevents
	// publication, keep the old packet policy from being treated as applied.
	defer func() {
		if retErr != nil && ctx.Err() != nil && zapret.RoutingPolicyHealthy() {
			zapret.SetRoutingPolicyError(retErr)
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if fastBuckets {
		return restartWithSnapshot(RefreshForeign(), true, false, ctx)
	}
	if !Installed() {
		return restartLocked(ctx)
	}
	if say == nil {
		say = func(string, ...any) {}
	}
	if err := UpdateLists(ctx, say, false); err != nil {
		say("!! %v", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return restartLocked(ctx)
}

// ---------------- Forkozz sections ----------------

func SaveSection(ctx context.Context, s Section) (Section, error) {
	mu.Lock()
	c := Load()
	mu.Unlock()
	if s.ID == "" {
		s.ID = newSectionID(c)
	}
	if err := s.Validate(); err != nil {
		return s, err
	}
	if err := validateChain(c, s); err != nil {
		return s, err
	}
	found := false
	for i := range c.Sections {
		if c.Sections[i].ID == s.ID {
			c.Sections[i] = s
			found = true
		}
	}
	if !found {
		if len(c.Sections) >= 20 {
			return s, fmt.Errorf("слишком много секций")
		}
		c.Sections = append(c.Sections, s)
	}
	return s, apply(ctx, c, nil)
}

func DeleteSection(ctx context.Context, id string) error {
	mu.Lock()
	c := Load()
	mu.Unlock()
	var out []Section
	for _, s := range c.Sections {
		if s.ID != id {
			out = append(out, s)
		}
	}
	c.Sections = out
	return apply(ctx, c, nil)
}

// MoveSection changes priority (rules are matched in section order).
func MoveSection(ctx context.Context, id string, dir int) error {
	mu.Lock()
	c := Load()
	mu.Unlock()
	for i := range c.Sections {
		if c.Sections[i].ID == id {
			k := i + dir
			if k < 0 || k >= len(c.Sections) {
				return nil
			}
			c.Sections[i], c.Sections[k] = c.Sections[k], c.Sections[i]
			break
		}
	}
	return apply(ctx, c, nil)
}

type Globals struct {
	Exclude   string `json:"exclude"`
	DNSMode   string `json:"dns_mode"`
	ListsIv   string `json:"lists_interval"`
	BlockQUIC bool   `json:"block_quic"`
}

func SetGlobals(ctx context.Context, g Globals) error {
	for _, x := range splitList(g.Exclude) {
		if net.ParseIP(strings.Split(x, "/")[0]) == nil && !domRx.MatchString(normDomain(x)) {
			return fmt.Errorf("исключения: не похоже на домен или адрес: %s", x)
		}
	}
	mu.Lock()
	c := Load()
	mu.Unlock()
	c.Exclude, c.BlockQUIC = g.Exclude, g.BlockQUIC
	if g.DNSMode == "fake-ip" || g.DNSMode == "redir-host" {
		c.DNSMode = g.DNSMode
	}
	switch g.ListsIv {
	case "1h", "3h", "12h", "1d", "3d", "night", "off":
		c.ListsIv = g.ListsIv
	}
	return apply(ctx, c, nil)
}

// validateChain checks an exit chain against the section list: the target
// must exist, must not be the section itself, and chains must not loop.
func validateChain(c Config, s Section) error {
	t := strings.TrimSpace(s.Chain)
	if t == "" {
		return nil
	}
	if s.Mode == "warp" {
		return fmt.Errorf("«%s»: секция WARP сама является выходом, цепочка ей не нужна", s.Name)
	}
	if t == "warp" {
		return nil
	}
	if t == s.ID {
		return fmt.Errorf("«%s»: секция не может выходить через саму себя", s.Name)
	}
	byID := map[string]Section{}
	for _, x := range c.Sections {
		byID[x.ID] = x
	}
	if _, ok := byID[t]; !ok {
		return fmt.Errorf("«%s»: секция для выхода «%s» не найдена", s.Name, t)
	}
	seen := map[string]bool{s.ID: true}
	for cur := t; ; {
		if seen[cur] {
			return fmt.Errorf("«%s»: цепочки выходов закольцевались", s.Name)
		}
		seen[cur] = true
		nt := strings.TrimSpace(byID[cur].Chain)
		if nt == "" || nt == "warp" {
			return nil
		}
		cur = nt
		if _, ok := byID[cur]; !ok {
			return nil // a dangling link further down is that section's problem
		}
	}
}

// ---------------- Steer ----------------

func SaveSteer(ctx context.Context, s Steer, say func(string, ...any)) error {
	if s.Tunnels < 1 || s.Tunnels > 3 {
		s.Tunnels = 2
	}
	for _, id := range s.Services {
		if _, ok := serviceByID(id); !ok {
			return fmt.Errorf("неизвестный сервис %s", id)
		}
	}
	for _, d := range splitList(s.Domains) {
		if !domRx.MatchString(normDomain(d)) {
			return fmt.Errorf("не похоже на домен: %s", d)
		}
	}
	if s.Enabled && !Installed() {
		return fmt.Errorf("сначала установите движок (Mihomo)")
	}
	if s.Enabled {
		if say == nil {
			say = func(string, ...any) {}
		}
		if err := EnsureWarp(ctx, s.Tunnels, false, say); err != nil {
			return err
		}
	}
	mu.Lock()
	c := Load()
	mu.Unlock()
	c.Steer = s
	return apply(ctx, c, say)
}

func RecreateWarp(ctx context.Context, say func(string, ...any)) error {
	c := Load()
	if err := EnsureWarp(ctx, c.Steer.Tunnels, true, say); err != nil {
		return err
	}
	return Restart()
}

// ---------------- Mixomo ----------------

func MixomoGet() string { return app.ReadText(MixomoConf()) }

func MixomoSet(text string) error {
	text = strings.ReplaceAll(text, "\r", "")
	if strings.TrimSpace(text) == "" {
		return fmt.Errorf("пустая конфигурация")
	}
	low := strings.ToLower(text)
	if !strings.Contains(low, "proxies") && !strings.Contains(low, "proxy-providers") && !strings.Contains(low, "rules") {
		return fmt.Errorf("не похоже на конфигурацию mihomo: нет proxies / proxy-providers / rules")
	}
	if !strings.Contains(low, "tun:") {
		text += "\n# добавлено Zapret Manager: без TUN трафик не перехватывается\ntun:\n  enable: true\n  stack: mixed\n  device: " + tunName + "\n  auto-route: true\n  auto-detect-interface: true\n  dns-hijack:\n    - any:53\n    - tcp://any:53\n"
	}
	_ = os.MkdirAll(Dir(), 0o755)
	old := MixomoGet()
	if err := app.WriteText(MixomoConf(), text); err != nil {
		return err
	}
	if Load().Mixomo.Enabled {
		if err := Restart(); err != nil {
			_ = app.WriteText(MixomoConf(), old)
			_ = Restart()
			return err
		}
	}
	return nil
}

// MixomoGenerate writes a config from the subscription + list preset (router Mixomo install).
func MixomoGenerate(ctx context.Context, m Mixomo, say func(string, ...any)) error {
	mu.Lock()
	c := Load()
	mu.Unlock()
	c.Mixomo.SubURL, c.Mixomo.Filter, c.Mixomo.ListPreset, c.Mixomo.WarpProxy = m.SubURL, m.Filter, m.ListPreset, m.WarpProxy
	if c.Mixomo.WarpProxy {
		if err := EnsureWarp(ctx, 1, false, say); err != nil {
			return err
		}
	}
	for _, id := range strings.Split(c.Mixomo.ListPreset, ",") {
		if s, ok := serviceByID(id); ok {
			if t, err := app.FetchText(ctx, s.Domains, 40*time.Second); err == nil {
				_ = os.MkdirAll(rulesDir(), 0o755)
				_ = app.WriteText(listFile(id), convertDomains(t))
			}
			if s.Subnets != "" {
				if t, err := app.FetchText(ctx, s.Subnets, 40*time.Second); err == nil {
					_ = app.WriteText(subnetFile(id), convertCIDR(t))
				}
			}
		}
	}
	b := jsonPretty(MixomoTemplate(c))
	if err := app.WriteText(MixomoConf(), b); err != nil {
		return err
	}
	c.Mixomo.Enabled = true
	c.VPN.Enabled = false // one engine mode at a time: Mixomo wins, VPN waits
	return apply(ctx, c, say)
}

func MixomoSettings(ctx context.Context, m Mixomo) error {
	mu.Lock()
	c := Load()
	mu.Unlock()
	if m.Enabled && !app.Exists(MixomoConf()) {
		return fmt.Errorf("нет конфигурации Mixomo — вставьте свою или создайте по подписке")
	}
	if m.AutoRestart != "" {
		var h, mm int
		if n, _ := fmt.Sscanf(m.AutoRestart, "%d:%d", &h, &mm); n != 2 || h > 23 || mm > 59 {
			return fmt.Errorf("время перезапуска — ЧЧ:ММ")
		}
	}
	c.Mixomo.Enabled, c.Mixomo.AutoRestart = m.Enabled, m.AutoRestart
	if m.Enabled {
		c.VPN.Enabled = false // one engine mode at a time: Mixomo wins, VPN waits
	}
	return apply(ctx, c, nil)
}

// SetSubscription replaces the subscription URL inside the stored Mixomo template.
func SetSubscription(ctx context.Context, u string) error {
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return fmt.Errorf("ссылка на подписку должна начинаться с http(s)://")
	}
	c := Load()
	m := c.Mixomo
	m.SubURL = u
	return MixomoGenerate(ctx, m, nil)
}

// ---------------- explain ----------------

type Explain struct {
	Target  string   `json:"target"`
	Program string   `json:"program,omitempty"`
	Route   string   `json:"route"`
	Reason  string   `json:"reason"`
	Matches []string `json:"matches,omitempty"`
	Winner  string   `json:"winner,omitempty"`
}

func fileHas(path, domain string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimPrefix(sc.Text(), "+.")
		if l == domain || strings.HasSuffix(domain, "."+l) {
			return true
		}
	}
	return false
}

func fileHasIP(path string, ip net.IP) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if _, n, err := net.ParseCIDR(strings.TrimSpace(sc.Text())); err == nil && n.Contains(ip) {
			return true
		}
	}
	return false
}

func matchCustom(list, domain string, ip net.IP) bool {
	for _, x := range splitList(list) {
		if ip != nil {
			if !strings.Contains(x, "/") {
				x += "/32"
			}
			if _, n, err := net.ParseCIDR(x); err == nil && n.Contains(ip) {
				return true
			}
			continue
		}
		d := normDomain(x)
		if domain == d || strings.HasSuffix(domain, "."+d) {
			return true
		}
	}
	return false
}

// bucketBase strips a path from a program name the way bucketEntry
// does: only the basename ever reaches a PROCESS-NAME rule.
func bucketBase(p string) string {
	p = strings.TrimSpace(p)
	if len(p) >= 2 && p[0] == '"' && p[len(p)-1] == '"' {
		p = p[1 : len(p)-1]
	}
	if i := max(strings.LastIndex(p, `\`), strings.LastIndex(p, "/")); i >= 0 {
		p = p[i+1:]
	}
	return p
}

// matchBucket reports whether the (site, program) pair hits a bucket,
// classifying lines with bucketEntry — the same classifier Generate
// compiles with (Р-7: the mirror must not drift into a second matcher).
func matchBucket(list, t string, ip net.IP, prog string) bool {
	for _, l := range processInputLines(list) {
		rule, ok := bucketEntry(l, "DIRECT")
		if !ok {
			continue
		}
		parts := strings.Split(rule, ",")
		switch {
		case strings.HasPrefix(rule, "PROCESS-NAME,"):
			if prog != "" && strings.EqualFold(parts[1], prog) {
				return true
			}
		case strings.HasPrefix(rule, "DOMAIN-SUFFIX,"):
			if t != "" && (t == parts[1] || strings.HasSuffix(t, "."+parts[1])) {
				return true
			}
		case strings.HasPrefix(rule, "IP-CIDR"):
			if ip != nil {
				if _, n, err := net.ParseCIDR(parts[1]); err == nil && n.Contains(ip) {
					return true
				}
			}
		}
	}
	return false
}

func bucketHasProg(list, prog string) bool {
	for _, l := range processInputLines(list) {
		if r, ok := bucketEntry(l, "DIRECT"); ok && strings.HasPrefix(r, "PROCESS-NAME,") &&
			strings.EqualFold(strings.Split(r, ",")[1], prog) {
			return true
		}
	}
	return false
}

// ExplainRoute tells where a site goes — Steer "куда пойдёт сайт" / Forkozz route check.
func ExplainRoute(target string) Explain { return ExplainRouteProg(target, "") }

// ExplainRouteProg mirrors Generate step for step (Р-7): global
// exclusions → private ranges → foreign-VPN rules (B2) → priority
// Zapret destinations → remaining buckets by bucketEntry →
// sections → Steer → default. Direct mode overrides all these routes. The program is optional; sections and Steer
// judge by address only, so a program-only query answers honestly that
// the rest depends on the destination.
func ExplainRouteProg(target, program string) Explain {
	return explainRouteConfig(Load(), LoadForeignSnapshot(), target, program)
}

// ExplainRoutePreview calculates both results from the same saved profile and
// detector snapshot. The proposed lists only replace fields in a local copy.
func ExplainRoutePreview(target, program string, draft *VPNRuleExpectation) (Explain, *Explain, error) {
	target, program = strings.TrimSpace(target), strings.TrimSpace(program)
	if len(target) > 254 || len(program) > 160 || (target == "" && program == "") ||
		strings.ContainsAny(target, "/\\@?#,\r\n") || strings.ContainsAny(program, "/\\@:#,\r\n") ||
		(target != "" && net.ParseIP(target) == nil && !domRx.MatchString(strings.ToLower(target))) ||
		(program != "" && !strings.HasSuffix(strings.ToLower(program), ".exe")) {
		return Explain{}, nil, fmt.Errorf("введите сайт, IP или имя приложения .exe")
	}
	c, snap := Load(), LoadForeignSnapshot()
	current := explainRouteConfig(c, snap, target, program)
	if draft == nil {
		return current, nil, nil
	}
	if err := ValidateProcessBuckets(draft.Buckets); err != nil {
		return current, nil, err
	}
	if err := ValidateProcessBuckets(draft.Off); err != nil {
		return current, nil, err
	}
	c.VPN.Buckets, _ = validateBuckets(draft.Buckets)
	c.VPN.BucketsOff = validateBucketsOff(c.VPN.Buckets, draft.Off)
	preview := explainRouteConfig(c, snap, target, program)
	return current, &preview, nil
}

func explainRouteConfig(c Config, snap ForeignSnapshot, target, program string) Explain {
	c = c.effectiveDesktop()
	t := normDomain(target)
	ip := net.ParseIP(t)
	prog := bucketBase(program)
	r := Explain{Target: t, Program: prog}

	bk := c.activeBuckets()
	for _, lane := range []struct{ id, entries string }{
		{"vpn", bk.VPN}, {"direct", bk.Direct}, {"zapret", bk.Zapret},
	} {
		if matchBucket(lane.entries, t, ip, prog) {
			r.Matches = append(r.Matches, lane.id)
		}
	}

	if c.TrafficMode == TrafficModeDirect {
		r.Route, r.Reason = "напрямую", "режим «Напрямую» — все списки маршрутизации и Zapret временно не применяются"
		return r
	}
	if c.mode() == "mixomo" {
		r.Route, r.Reason = "по правилам Mixomo", "используется своя конфигурация mihomo — смотрите её правила"
		return r
	}
	if err := validateProcessConfig(c); err != nil {
		r.Route, r.Reason = "ошибка", err.Error()
		return r
	}
	if t != "" && matchCustom(c.Exclude, t, ip) {
		r.Route, r.Reason = "напрямую", "адрес в исключениях — идёт мимо VPN"
		return r
	}
	if ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()) {
		r.Route, r.Reason = "напрямую", "приватный диапазон — всегда напрямую"
		return r
	}
	if prog != "" && !c.ForeignVPNOff {
		for _, exe := range snap.Exes {
			if strings.EqualFold(exe, prog) {
				r.Route = "напрямую"
				r.Reason = "другой VPN (" + foreignName(exe) + ") — всегда напрямую, автоматически"
				if c.VPN.Enabled && (bucketHasProg(bk.VPN, prog) || bucketHasProg(bk.Zapret, prog) || bucketHasProg(bk.Direct, prog)) {
					r.Reason += "; ваша строка в списке ниже не сработает — это правило стоит раньше списков"
				}
				return r
			}
		}
	}
	if prioritizeZapretBucket(c) && matchBucket(bk.Zapret, t, ip, "") {
		if matchBucket(bk.Direct, t, ip, "") {
			r.Winner = "direct"
			r.Route, r.Reason = "напрямую", "список «Напрямую» на странице VPN — без Zapret"
		} else {
			r.Winner = "zapret"
			r.Route, r.Reason = "Zapret", "список «Через Zapret» — приоритетный DIRECT; обработка при работающем движке и подходящей стратегии, не подтверждение прохождения пакетов"
		}
		return r
	}
	_, _, vpnGroupLive := vpnBucketSets(c)
	if matchBucket(bk.VPN, t, ip, prog) {
		r.Winner = "vpn"
		if protectedVPNTarget(vpnGroupLive) == "REJECT" {
			r.Route, r.Reason = "BLOCK", "список «Через VPN»: VPN выключен или серверов нет — REJECT в управляемой конфигурации, без DIRECT fallback"
		} else {
			r.Route, r.Reason = "VPN", "список «Через VPN» на странице VPN"
		}
		return r
	}
	if matchBucket(bk.Direct, t, ip, prog) {
		r.Winner = "direct"
		r.Route, r.Reason = "напрямую", "список «Напрямую» на странице VPN — без Zapret"
		return r
	}
	if matchBucket(bk.Zapret, t, ip, prog) {
		r.Winner = "zapret"
		if prog != "" && bucketHasProg(bk.Zapret, prog) && !matchBucket(bk.Zapret, t, ip, "") {
			r.Route, r.Reason = "напрямую", "список «Через Zapret»: PROCESS-NAME направляет программу напрямую, но winws не умеет выбирать её по имени"
			return r
		}
		r.Route, r.Reason = "Zapret", "список «Через Zapret» — план: DIRECT с обработкой только при включённом движке и валидном непустом scope; не подтверждение прохождения пакетов"
		return r
	}
	if c.mode() == "off" && c.TrafficMode == "" {
		r.Route, r.Reason = "напрямую", "маршрутизация выключена"
		return r
	}
	if t == "" {
		if explainDesktop(c, prog, vpnGroupLive, &r) {
			return r
		}
		switch {
		case c.TrafficMode == TrafficModeVPN && vpnGroupLive:
			r.Route, r.Reason = "VPN", "программа не попала ни в один список; режим трафика «Только VPN» — остальной трафик идёт через VPN"
		case c.TrafficMode == TrafficModeVPN:
			r.Route, r.Reason = "BLOCK", "режим «Только VPN»: VPN выключен или серверов нет — REJECT в управляемой конфигурации"
		case c.TrafficMode == TrafficModeZapret:
			r.Route, r.Reason = "Zapret", "программа не попала ни в один список; режим трафика «Только Zapret»"
		case c.TrafficMode == TrafficModeDirect:
			r.Route, r.Reason = "напрямую", "программа не попала ни в один список; режим трафика «Напрямую»"
		default:
			r.Route, r.Reason = "напрямую", "программа не попала ни в один список; секции и Steer смотрят на адрес назначения — проверьте конкретный сайт"
		}
		return r
	}
	check := func(services []string, domains, subnets string) string {
		if matchCustom(domains, t, ip) {
			return "свой список доменов"
		}
		if ip != nil && matchCustom(subnets, t, ip) {
			return "свои подсети"
		}
		for _, id := range services {
			s, _ := serviceByID(id)
			if ip == nil && fileHas(listFile(id), t) {
				return "список «" + s.Title + "»"
			}
			if ip != nil && fileHasIP(subnetFile(id), ip) {
				return "подсети «" + s.Title + "»"
			}
		}
		return ""
	}
	for _, s := range c.Sections {
		if !s.Enabled {
			continue
		}
		if why := check(s.Services, s.Domains, s.Subnets); why != "" {
			r.Route, r.Reason = "Forkozz «"+s.Name+"»", why
			return r
		}
	}
	if c.Steer.Enabled {
		if why := check(c.Steer.Services, c.Steer.Domains, ""); why != "" {
			r.Route, r.Reason = "Steer → WARP", why
			return r
		}
	}
	if explainDesktop(c, prog, vpnGroupLive, &r) {
		return r
	}
	switch {
	case c.TrafficMode == TrafficModeVPN && vpnGroupLive:
		r.Route, r.Reason = "VPN", "не попадает ни в один список; режим трафика «Только VPN» — всё остальное идёт через VPN"
	case c.TrafficMode == TrafficModeVPN:
		r.Route, r.Reason = "BLOCK", "режим «Только VPN»: VPN выключен или серверов нет — REJECT в управляемой конфигурации"
	case c.TrafficMode == TrafficModeZapret:
		r.Route, r.Reason = "Zapret", "не попадает ни в один список; режим трафика «Только Zapret» — напрямую, а Zapret обрабатывает трафик сам"
	case c.TrafficMode == TrafficModeDirect:
		r.Route, r.Reason = "напрямую", "не попадает ни в один список; режим трафика «Напрямую»"
	default:
		r.Route, r.Reason = "напрямую", "не попадает ни в один список"
	}
	return r
}

// ---------------- subscription info & check-all ----------------

// SubInfo is the traffic/expiry a subscription provider reports about
// itself (mihomo reads the subscription-userinfo response header).
type SubInfo struct {
	Provider string `json:"provider"`
	Section  string `json:"section"` // section ID, "mixomo" or ""
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
	Total    int64  `json:"total"`
	Expire   int64  `json:"expire"` // unix, 0 = unknown
}

// providerSection maps a mihomo provider name back to its owner:
// "<sectionID>-sub<i>" / "<sectionID>-links" belong to a section, the
// Mixomo template's provider is called "sub".
func providerSection(name string) string {
	if name == "sub" {
		return "mixomo"
	}
	if i := strings.LastIndex(name, "-sub"); i > 0 {
		rest := name[i+4:]
		digits := rest != ""
		for _, r := range rest {
			if r < '0' || r > '9' {
				digits = false
			}
		}
		if digits {
			return name[:i]
		}
	}
	if strings.HasSuffix(name, "-links") {
		return strings.TrimSuffix(name, "-links")
	}
	return ""
}

type providerDump struct {
	VehicleType string `json:"vehicleType"`
	UpdatedAt   string `json:"updatedAt"`
	Proxies     []struct {
		Name string `json:"name"`
	} `json:"proxies"`
	SubscriptionInfo *struct {
		Upload   int64 `json:"Upload"`
		Download int64 `json:"Download"`
		Total    int64 `json:"Total"`
		Expire   int64 `json:"Expire"`
	} `json:"subscriptionInfo"`
}

func dumpProviders() (map[string]providerDump, error) {
	var r struct {
		Providers map[string]providerDump `json:"providers"`
	}
	if err := api("GET", "/providers/proxies", nil, &r); err != nil {
		return nil, err
	}
	return r.Providers, nil
}

// SubInfos returns traffic/expiry for every subscription that reports it.
func SubInfos() ([]SubInfo, error) {
	pd, err := dumpProviders()
	if err != nil {
		return nil, err
	}
	var out []SubInfo
	for name, p := range pd {
		if p.SubscriptionInfo == nil {
			continue
		}
		si := p.SubscriptionInfo
		if si.Total == 0 && si.Expire == 0 && si.Upload == 0 && si.Download == 0 {
			continue
		}
		out = append(out, SubInfo{Provider: name, Section: providerSection(name),
			Upload: si.Upload, Download: si.Download, Total: si.Total, Expire: si.Expire})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Provider < out[j].Provider })
	return out, nil
}

type CheckGroup struct {
	Name  string `json:"name"`
	Now   string `json:"now"`
	Alive int    `json:"alive"`
	Total int    `json:"total"`
	Best  int    `json:"best"` // ms, 0 = nobody answered
}

type CheckProvider struct {
	Name    string   `json:"name"`
	Section string   `json:"section"`
	Nodes   int      `json:"nodes"`
	Info    *SubInfo `json:"info,omitempty"`
}

type CheckReport struct {
	At        int64           `json:"at"`
	Running   bool            `json:"running"`
	Groups    []CheckGroup    `json:"groups"`
	Providers []CheckProvider `json:"providers"`
	ListsAt   int64           `json:"lists_at"`
	Problems  []string        `json:"problems"`
}

// CheckAll is the panel's «Проверить всё» (router checkall, 5.099): every
// group is delay-tested, every provider is inspected, and the findings are
// returned as one grouped summary instead of a log tail.
func CheckAll() CheckReport {
	c := Load()
	rep := CheckReport{At: time.Now().Unix(), ListsAt: c.ListsAt}
	if !Installed() {
		rep.Problems = append(rep.Problems, "движок Mihomo не установлен")
		return rep
	}
	groups, err := Groups()
	if err != nil {
		rep.Problems = append(rep.Problems, "движок не запущен: "+err.Error())
		return rep
	}
	rep.Running = true
	var wg sync.WaitGroup
	var muRep sync.Mutex
	sem := make(chan struct{}, 6)
	for _, g := range groups {
		wg.Add(1)
		go func(g Group) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			cg := CheckGroup{Name: g.Name, Now: g.Now, Total: len(g.Nodes)}
			if delays, err := TestDelay(g.Name); err == nil {
				for _, d := range delays {
					if d > 0 {
						cg.Alive++
						if cg.Best == 0 || d < cg.Best {
							cg.Best = d
						}
					}
				}
			}
			muRep.Lock()
			rep.Groups = append(rep.Groups, cg)
			muRep.Unlock()
		}(g)
	}
	wg.Wait()
	sort.Slice(rep.Groups, func(i, j int) bool { return rep.Groups[i].Name < rep.Groups[j].Name })
	for _, cg := range rep.Groups {
		if cg.Total > 0 && cg.Alive == 0 {
			rep.Problems = append(rep.Problems, fmt.Sprintf("группа «%s»: все серверы недоступны", cg.Name))
		}
	}
	if pd, err := dumpProviders(); err == nil {
		names := make([]string, 0, len(pd))
		for name := range pd {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			p := pd[name]
			if p.VehicleType == "Compatible" {
				continue // internal group providers, not subscriptions
			}
			cp := CheckProvider{Name: name, Section: providerSection(name), Nodes: len(p.Proxies)}
			if p.SubscriptionInfo != nil {
				si := p.SubscriptionInfo
				cp.Info = &SubInfo{Provider: name, Section: cp.Section, Upload: si.Upload, Download: si.Download, Total: si.Total, Expire: si.Expire}
			}
			rep.Providers = append(rep.Providers, cp)
			if p.VehicleType == "HTTP" && cp.Nodes == 0 {
				rep.Problems = append(rep.Problems, fmt.Sprintf("подписка «%s» не дала ни одного сервера", name))
			}
		}
	}
	if c.ListsAt > 0 && time.Since(time.Unix(c.ListsAt, 0)) > 72*time.Hour {
		rep.Problems = append(rep.Problems, "списки сервисов не обновлялись больше трёх дней")
	}
	return rep
}

// ---------------- scheduler hooks ----------------

// nightDue reports whether the nightly list refresh (router: ночные
// обновления списков, 5.003) should run at `now`: inside the 03:00–05:00
// window and not yet done tonight.
func nightDue(c Config, now time.Time) bool {
	if now.Hour() < 3 || now.Hour() >= 5 {
		return false
	}
	tonight := time.Date(now.Year(), now.Month(), now.Day(), 3, 0, 0, 0, now.Location())
	return c.ListsAt < tonight.Unix()
}

// forceRetrySuppression is how long Tick holds off repeating a force list
// refresh after a failed one.
const forceRetrySuppression = time.Hour

// forceSuppressed reports whether the last force attempt failed recently
// enough that Tick must not hammer it again yet. A failed attempt is
// recognisable without a separate flag: ListsTryAt is newer than ListsAt
// (a fully successful force pass would have raised ListsAt to its own
// time). Once the failed attempt is older than the suppression window,
// retries resume on their own.
func forceSuppressed(c Config, now time.Time) bool {
	if c.ListsTryAt <= c.ListsAt || c.ListsTryAt == 0 {
		return false
	}
	return now.Sub(time.Unix(c.ListsTryAt, 0)) < forceRetrySuppression
}

// Tick refreshes lists by interval and performs the Mixomo daily restart.
func Tick(ctx context.Context, now time.Time) {
	vpnTick(ctx, now) // VPN subscription auto-update runs even in mode "off" (repair)
	foreignTick()     // foreign-VPN re-detection runs in every mode too (Р-9)
	c := Load()
	if c.mode() == "off" || !Installed() {
		return
	}
	iv := map[string]time.Duration{"1h": time.Hour, "3h": 3 * time.Hour, "12h": 12 * time.Hour, "1d": 24 * time.Hour, "3d": 72 * time.Hour}[c.ListsIv]
	due := iv > 0 && time.Since(time.Unix(c.ListsAt, 0)) > iv
	if c.ListsIv == "night" {
		due = nightDue(c, now)
	}
	if due && forceSuppressed(c, now) {
		due = false
	}
	if due && c.mode() == "generated" {
		if changed, err := updateLists(ctx, nil, true); err == nil && changed {
			_ = Restart()
		}
	}
	if c.Mixomo.Enabled && c.Mixomo.AutoRestart != "" && now.Format("15:04") == c.Mixomo.AutoRestart && c.Mixomo.LastRestart != now.Format("2006-01-02") {
		mu.Lock()
		c = Load()
		c.Mixomo.LastRestart = now.Format("2006-01-02")
		_ = save(c)
		mu.Unlock()
		_ = Restart()
	}
}

// SetEngine turns the whole engine on/off without losing settings.
func SetEngine(on bool) error {
	if on && app.S().DirectAll {
		return app.ErrDirectAll
	}
	if !on {
		Stop()
		return nil
	}
	return Restart()
}
