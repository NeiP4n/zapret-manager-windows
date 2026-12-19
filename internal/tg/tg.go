// Package tg manages Telegram WebSocket proxies (router page "TG WS Proxy"): the Go port
// (SOCKS5 or MTProto) and the Rust port (MTProto, FakeTLS) — both ship Windows builds.
package tg

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/sysinfo"
)

type Variant struct {
	ID      string
	Title   string
	Repo    string
	Asset   string // release asset (with {v} placeholder where needed)
	Exe     string
	Default int
	Zip     bool
}

var Variants = []Variant{
	{ID: "go", Title: "TG WS Proxy (Go)", Repo: "d0mhate/-tg-ws-proxy-Manager-go", Asset: "tg-ws-proxy-windows-amd64.exe", Exe: "tg-ws-proxy-go.exe", Default: 1080},
	{ID: "rs", Title: "TG WS Proxy (Rust, MTProto)", Repo: "valnesfjord/tg-ws-proxy-rs", Asset: "tg-ws-proxy-x86_64-pc-windows-gnu.zip", Exe: "tg-ws-proxy-rs.exe", Default: 1443, Zip: true},
}

type Config struct {
	Installed  bool   `json:"installed"`
	Enabled    bool   `json:"enabled"`
	Version    string `json:"version"`
	Mode       string `json:"mode"` // go: socks5|mtproto
	Port       int    `json:"port"`
	LAN        bool   `json:"lan"` // listen on 0.0.0.0 for phones / other PCs
	Secret     string `json:"secret"`
	User       string `json:"user"`
	Pass       string `json:"pass"`
	FakeTLS    string `json:"faketls"`    // rs: --listen-faketls-domain
	CFDefault  bool   `json:"cf_default"` // legacy: migrated into Extra on load (P8)
	AutoMin    int    `json:"auto_min"`   // periodic restart, minutes (0 = off)
	LastAutoAt int64  `json:"last_auto"`
	// P8: «параметры после порта» — free launch args appended after the managed
	// ones (original: tg_args_set). ExtraInit marks Extra as deliberately set so
	// an empty value is not re-derived from the legacy CFDefault switch.
	Extra     string `json:"extra"`
	ExtraInit bool   `json:"extra_init"`
	// P8: SOCKS5 listener inside the Rust proxy (original: tg_socks_set, rs ≥ 2.6.0).
	SocksOn   bool `json:"socks_on"`
	SocksLAN  bool `json:"socks_lan"` // host = LAN IP; false = 127.0.0.1 only
	SocksPort int  `json:"socks_port"`
	// P8: «Из интернета» — second link with an external host + WAN firewall rule
	// (original: tg_ext_set; only for MTProto proxies).
	ExtHost string `json:"ext_host"`
	ExtOpen bool   `json:"ext_open"`
}

// Default launch args (original: TG_ARGS_DEF_GO / TG_ARGS_DEF_RS). The rs set
// gained --cf-disable-tls in the original's 5.089; that flag exists only in
// tg-ws-proxy-rs 2.4.2+, so the pre-2.4.2 default keeps the old set.
const (
	ArgsDefGo = "--cf-proxy --cf-proxy-first --cf-balance"
	ArgsDefRS = "--default-domains --cf-balance --cf-priority --cf-disable-tls"
	ArgsOldRS = "--default-domains --cf-balance --cf-priority"

	rsTLSOffMin = "2.4.2" // --cf-disable-tls appeared in tg-ws-proxy-rs 2.4.2
	rsSocksMin  = "2.6.0" // --socks-enabled appeared in tg-ws-proxy-rs 2.6.0
)

// verGE reports whether dotted version v >= min (empty v is never >=).
func verGE(v, min string) bool {
	parse := func(s string) []int {
		var out []int
		for _, p := range strings.Split(strings.TrimPrefix(s, "v"), ".") {
			n, _ := strconv.Atoi(p)
			out = append(out, n)
		}
		return out
	}
	a, b := parse(v), parse(min)
	if v == "" {
		return false
	}
	for i := 0; i < len(b); i++ {
		x, y := 0, b[i]
		if i < len(a) {
			x = a[i]
		}
		if x != y {
			return x > y
		}
	}
	return true
}

// defArgsRS is the rs default arg set for a binary of the given version.
func defArgsRS(version string) string {
	if version == "" || verGE(version, rsTLSOffMin) {
		return ArgsDefRS
	}
	return ArgsOldRS
}

// defArgs is the default «параметры после порта» set for a variant.
func defArgs(v Variant, c *Config) string {
	if v.ID == "rs" {
		return defArgsRS(c.Version)
	}
	return ArgsDefGo
}

// socksCapable: the rs binary can run the SOCKS5 listener (version known-good
// or unknown — a recorded version below 2.6.0 is the only hard no).
func socksCapable(c *Config) bool {
	return c.Version == "" || verGE(c.Version, rsSocksMin)
}

var (
	kv = app.NewKV("tg")
	mu sync.Mutex
)

type state map[string]*Config

func load() state {
	s := state{}
	kv.Load(&s)
	for _, v := range Variants {
		if s[v.ID] == nil {
			s[v.ID] = &Config{Port: v.Default, Mode: "socks5"}
		}
		if s[v.ID].Port == 0 {
			s[v.ID].Port = v.Default
		}
		migrate(s[v.ID], v)
	}
	return s
}

// migrate brings a stored config to the P8 shape (in memory; persisted on the
// next save). Legacy CFDefault=true becomes the variant's default Extra set —
// the original keeps those flags inside the launch args. An rs config still
// holding the OLD default set gains --cf-disable-tls once the binary is new
// enough (original: tg_args_migrate); on an older binary it stays as is.
func migrate(c *Config, v Variant) {
	if !c.ExtraInit {
		if c.CFDefault {
			c.Extra = defArgs(v, c)
		}
		c.ExtraInit = true
	}
	if v.ID == "rs" && c.Extra == ArgsOldRS && (c.Version == "" || verGE(c.Version, rsTLSOffMin)) {
		c.Extra = ArgsDefRS
	}
	if c.SocksPort == 0 {
		c.SocksPort = 1080
	}
}

func save(s state) { _ = kv.Save(s) }

func variant(id string) (Variant, error) {
	for _, v := range Variants {
		if v.ID == id {
			return v, nil
		}
	}
	return Variant{}, fmt.Errorf("неизвестный вариант прокси")
}

func dir() string               { return filepath.Join(app.ToolsDir, "tg") }
func exePath(v Variant) string  { return filepath.Join(dir(), v.Exe) }
func procName(v Variant) string { return "tg-" + v.ID }
func fwName(v Variant) string   { return "ZM TG Proxy " + v.ID }
func installed(v Variant) bool  { return app.Exists(exePath(v)) || (app.Dev && load()[v.ID].Installed) }

func newSecret() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// effExternal: the proxy listens on all interfaces and gets a firewall rule —
// for LAN clients or for the «Из интернета» scenario.
func effExternal(c *Config) bool { return c.LAN || c.ExtOpen }

func socksHost(c *Config) string {
	if c.SocksLAN {
		if ip := sysinfo.LanIP(); ip != "" {
			return ip
		}
	}
	return "127.0.0.1"
}

func args(v Variant, c *Config) []string {
	host := "127.0.0.1"
	if effExternal(c) {
		host = "0.0.0.0"
	}
	a := []string{"--host", host, "--port", strconv.Itoa(c.Port)}
	switch v.ID {
	case "go":
		a = append(a, "--mode", c.Mode)
		if c.Mode == "mtproto" {
			a = append(a, "--secret", c.Secret, "--link-ip", linkIP(c))
		} else if c.User != "" {
			a = append(a, "--username", c.User, "--password", c.Pass)
		}
	case "rs":
		a = append(a, "--secret", c.Secret, "--link-ip", linkIP(c))
		if c.FakeTLS != "" {
			a = append(a, "--listen-faketls-domain", c.FakeTLS)
		}
		if c.SocksOn && socksCapable(c) {
			a = append(a, "--socks-enabled", "--socks-host", socksHost(c), "--socks-port", strconv.Itoa(c.SocksPort))
		}
	}
	return append(a, extraArgs(v, c)...)
}

// extraArgs is the user's «параметры после порта», tokenized. On an rs binary
// older than 2.4.2 a stored --cf-disable-tls is dropped: that build would not
// start with an unknown flag (the original warns about the same case).
func extraArgs(v Variant, c *Config) []string {
	toks := strings.Fields(c.Extra)
	if v.ID == "rs" && c.Version != "" && !verGE(c.Version, rsTLSOffMin) {
		out := toks[:0]
		for _, t := range toks {
			if t != "--cf-disable-tls" {
				out = append(out, t)
			}
		}
		toks = out
	}
	return toks
}

var extraTokRx = regexp.MustCompile(`^[A-Za-z0-9._:/,=@+%-]+$`)

// validateExtra normalizes and checks the free launch args (original:
// tg_args_set) — managed flags belong to the card's own fields, not here.
func validateExtra(id, s string) (string, error) {
	args := strings.Join(strings.Fields(s), " ")
	if len(args) > 512 {
		return "", fmt.Errorf("слишком длинно — не больше 512 знаков")
	}
	for _, t := range strings.Fields(args) {
		if !extraTokRx.MatchString(t) {
			return "", fmt.Errorf("«%s» — можно только буквы, цифры и . _ : / , = @ + %% -", t)
		}
		name := t
		if i := strings.IndexByte(name, '='); i >= 0 {
			name = name[:i]
		}
		switch name {
		case "--host", "-host", "--port", "-port", "--secret", "-secret", "--listen-faketls-domain":
			return "", fmt.Errorf("%s задаётся в «Порт и ключ» — уберите его отсюда", name)
		case "--socks-enabled", "--socks-host", "--socks-port":
			if id == "rs" {
				return "", fmt.Errorf("%s задаётся переключателем «SOCKS5» — уберите его отсюда", name)
			}
		}
	}
	return args, nil
}

func linkIP(c *Config) string {
	if effExternal(c) {
		return sysinfo.LanIP()
	}
	return "127.0.0.1"
}

// Link builds the tg:// link that adds the proxy to Telegram in one tap.
func Link(id string, c *Config) string { return linkWith(id, c, linkIP(c)) }

// ExtLink is the second, «Из интернета», link: same key, external host
// (original: the ext block of the TG page). Empty when no host is set or the
// proxy has no MTProto face (Go in SOCKS5 mode).
func ExtLink(id string, c *Config) string {
	if c.ExtHost == "" || (id == "go" && c.Mode != "mtproto") {
		return ""
	}
	return linkWith(id, c, c.ExtHost)
}

// SocksLink is the tg://socks link of the Rust proxy's SOCKS5 listener.
func SocksLink(id string, c *Config) string {
	if id != "rs" || !c.SocksOn {
		return ""
	}
	return fmt.Sprintf("tg://socks?server=%s&port=%d", socksHost(c), c.SocksPort)
}

func linkWith(id string, c *Config, ip string) string {
	if id == "go" && c.Mode != "mtproto" {
		l := fmt.Sprintf("tg://socks?server=%s&port=%d", ip, c.Port)
		if c.User != "" {
			l += "&user=" + c.User + "&pass=" + c.Pass
		}
		return l
	}
	sec := "dd" + c.Secret
	if id == "rs" && c.FakeTLS != "" {
		sec = "ee" + c.Secret + hex.EncodeToString([]byte(c.FakeTLS))
	}
	return fmt.Sprintf("tg://proxy?server=%s&port=%d&secret=%s", ip, c.Port, sec)
}

func start(v Variant, c *Config) (retErr error) {
	if !c.Enabled || app.S().DirectAll {
		osx.ProcStop(procName(v))
		osx.FirewallRemove(fwName(v))
		if c.Enabled {
			return app.ErrDirectAll
		}
		return nil
	}
	if c.Secret == "" {
		c.Secret = newSecret()
	}
	if effExternal(c) {
		if c.ExtOpen {
			_ = osx.FirewallAllowInboundAny(fwName(v), "TCP", strconv.Itoa(c.Port))
		} else {
			_ = osx.FirewallAllowInbound(fwName(v), "TCP", strconv.Itoa(c.Port))
		}
	} else {
		osx.FirewallRemove(fwName(v))
	}
	return osx.ProcStart(osx.ProcSpec{Name: procName(v), Exe: exePath(v), Args: args(v, c), Dir: dir(), Restart: true})
}

type ItemStatus struct {
	ID        string        `json:"id"`
	Title     string        `json:"title"`
	Config    Config        `json:"config"`
	Running   bool          `json:"running"`
	Link      string        `json:"link"`
	Latest    string        `json:"latest,omitempty"`
	Newer     bool          `json:"newer"`
	Proc      osx.ProcState `json:"proc"`
	Conflict  string        `json:"conflict,omitempty"`
	ArgsDef   string        `json:"args_def"`             // default «параметры после порта» for this binary
	SocksOK   bool          `json:"socks_ok"`             // rs binary supports the SOCKS5 listener
	SocksLink string        `json:"socks_link,omitempty"` // rs SOCKS5 link when enabled
	ExtLink   string        `json:"ext_link,omitempty"`   // «Из интернета» link when a host is set
}

func Status() []ItemStatus {
	mu.Lock()
	s := load()
	mu.Unlock()
	var out []ItemStatus
	for _, v := range Variants {
		c := s[v.ID]
		c.Installed = installed(v)
		st := ItemStatus{ID: v.ID, Title: v.Title, Config: *c, Proc: osx.ProcStatus(procName(v))}
		st.Running = st.Proc.Running
		st.Config.Pass = ""
		st.Config.Secret = ""
		st.ArgsDef = defArgs(v, c)
		if v.ID == "rs" {
			st.SocksOK = socksCapable(c)
		}
		if c.Installed {
			st.Link = Link(v.ID, c)
			st.SocksLink = SocksLink(v.ID, c)
			st.ExtLink = ExtLink(v.ID, c)
		}
		if lt := latestCached(v); lt != "" {
			st.Latest = lt
			st.Newer = c.Version != "" && strings.TrimPrefix(lt, "v") != strings.TrimPrefix(c.Version, "v")
		}
		for _, o := range Variants {
			if o.ID != v.ID && s[o.ID].Enabled && s[o.ID].Port == c.Port && installed(o) {
				st.Conflict = fmt.Sprintf("порт %d занят прокси «%s» — оба на одном порту не заработают", c.Port, o.Title)
			}
			if o.ID != v.ID && s[o.ID].SocksOn && s[o.ID].SocksPort == c.Port && installed(o) {
				st.Conflict = fmt.Sprintf("порт %d занят SOCKS5 прокси «%s» — оба на одном порту не заработают", c.Port, o.Title)
			}
		}
		if v.ID == "rs" && c.SocksOn {
			if c.SocksPort == c.Port {
				st.Conflict = fmt.Sprintf("порт %d SOCKS5 совпадает с портом MTProto этого прокси — нужен другой", c.SocksPort)
			}
			for _, o := range Variants {
				if o.ID != v.ID && s[o.ID].Enabled && s[o.ID].Port == c.SocksPort && installed(o) {
					st.Conflict = fmt.Sprintf("порт %d SOCKS5 занят прокси «%s» — нужен другой", c.SocksPort, o.Title)
				}
			}
		}
		out = append(out, st)
	}
	return out
}

var (
	latestMu sync.Mutex
	latestC  = map[string]string{}
	latestAt = map[string]time.Time{}
)

func latestCached(v Variant) string {
	latestMu.Lock()
	defer latestMu.Unlock()
	if time.Since(latestAt[v.ID]) < 6*time.Hour {
		return latestC[v.ID]
	}
	latestAt[v.ID] = time.Now()
	go func() {
		t := app.LatestTag(nil, v.Repo)
		latestMu.Lock()
		latestC[v.ID] = t
		latestMu.Unlock()
	}()
	return latestC[v.ID]
}

// Install downloads (or updates) a variant and starts it.
func Install(j *app.Job, id string) error {
	v, err := variant(id)
	if err != nil {
		return err
	}
	fresh := !installed(v)
	j.Say("==> Устанавливаем %s", v.Title)
	tag := app.LatestTag(j.Ctx(), v.Repo)
	if tag == "" {
		return fmt.Errorf("не удалось узнать последнюю версию %s", v.Repo)
	}
	j.Say("   ✓ Последняя версия: %s", tag)
	url := fmt.Sprintf("%s/%s/releases/download/%s/%s", app.GHMain, v.Repo, tag, v.Asset)
	_ = os.MkdirAll(dir(), 0o755)
	tmp := filepath.Join(app.TmpDir, v.Asset)
	j.Say("==> Скачиваем %s", v.Asset)
	if err := app.Download(j.Ctx(), url, tmp, 5, j); err != nil {
		return err
	}
	defer os.Remove(tmp)
	osx.ProcStop(procName(v))
	if v.Zip {
		if _, err := app.Unzip(tmp, dir(), func(n string) string {
			if strings.HasSuffix(strings.ToLower(n), ".exe") {
				return v.Exe
			}
			return ""
		}); err != nil {
			return err
		}
	} else if err := app.CopyFile(tmp, exePath(v)); err != nil {
		return err
	}
	mu.Lock()
	s := load()
	c := s[v.ID]
	c.Installed, c.Enabled, c.Version = true, true, tag
	if c.Secret == "" {
		c.Secret = newSecret()
	}
	// A fresh install starts with the original's default launch args; an rs
	// update moves a still-default old set onto the new one (tg_args_migrate).
	if fresh && !c.ExtraInit {
		c.Extra, c.ExtraInit = defArgs(v, c), true
	}
	if v.ID == "rs" && c.Extra == ArgsOldRS {
		c.Extra = defArgsRS(tag)
	}
	err = start(v, c)
	save(s)
	mu.Unlock()
	if err != nil {
		return err
	}
	j.Say("==> Готово, %s запущен на порту %d", v.Title, c.Port)
	return nil
}

func Remove(j *app.Job, id string) error {
	v, err := variant(id)
	if err != nil {
		return err
	}
	j.Say("==> Удаляем %s", v.Title)
	osx.ProcStop(procName(v))
	osx.FirewallRemove(fwName(v))
	app.Remove(exePath(v))
	mu.Lock()
	s := load()
	*s[v.ID] = Config{Port: v.Default, Mode: "socks5"}
	save(s)
	mu.Unlock()
	j.Say("==> Готово")
	return nil
}

// Action: start | stop | restart | regen (new secret).
func Action(id, action string) error {
	v, err := variant(id)
	if err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	s := load()
	c := s[v.ID]
	defer save(s)
	switch action {
	case "start", "restart":
		if app.S().DirectAll {
			return app.ErrDirectAll
		}
		c.Enabled = true
	case "stop":
		c.Enabled = false
	case "regen":
		c.Secret = newSecret()
	default:
		return fmt.Errorf("неизвестное действие")
	}
	return start(v, c)
}

var hostRx = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// Configure updates settings; fields not given keep their value.
func Configure(id string, in Config) error {
	v, err := variant(id)
	if err != nil {
		return err
	}
	if in.Port != 0 && (in.Port < 1 || in.Port > 65535) {
		return fmt.Errorf("неверный порт")
	}
	if in.Secret != "" && !regexp.MustCompile(`^[0-9a-fA-F]{32}$`).MatchString(in.Secret) {
		return fmt.Errorf("secret — 32 шестнадцатеричных символа")
	}
	if in.FakeTLS != "" && !hostRx.MatchString(strings.ToLower(in.FakeTLS)) {
		return fmt.Errorf("домен FakeTLS указан неверно")
	}
	if in.Mode != "" && in.Mode != "socks5" && in.Mode != "mtproto" {
		return fmt.Errorf("режим: socks5 или mtproto")
	}
	mu.Lock()
	defer mu.Unlock()
	s := load()
	c := s[v.ID]
	// P8 fields are validated before anything is applied.
	effMode := c.Mode
	if in.Mode != "" {
		effMode = in.Mode
	}
	if in.ExtraInit {
		ex, err := validateExtra(v.ID, in.Extra)
		if err != nil {
			return err
		}
		c.Extra, c.ExtraInit = ex, true
	}
	if v.ID == "rs" {
		if err := applySocks(s, c, in); err != nil {
			return err
		}
	}
	if err := applyExt(v, c, in, effMode); err != nil {
		return err
	}
	if in.Port != 0 {
		c.Port = in.Port
	}
	if in.Mode != "" {
		c.Mode = in.Mode
	}
	if in.Secret != "" {
		c.Secret = strings.ToLower(in.Secret)
	}
	c.LAN, c.FakeTLS, c.CFDefault, c.User = in.LAN, strings.ToLower(in.FakeTLS), in.CFDefault, in.User
	if in.Pass != "" || in.User == "" {
		c.Pass = in.Pass
	}
	if in.AutoMin >= 0 {
		c.AutoMin = in.AutoMin
	}
	save(s)
	if installed(v) {
		return start(v, c)
	}
	return nil
}

// applySocks validates and stores the rs SOCKS5 listener settings (original:
// tg_socks_set — modes off / local / lan, port checked against both proxies).
func applySocks(s state, c *Config, in Config) error {
	if !in.SocksOn {
		c.SocksOn = false
		return nil
	}
	if c.Version != "" && !verGE(c.Version, rsSocksMin) {
		return fmt.Errorf("SOCKS5 есть в Rust начиная с версии 2.6.0 — обновите прокси")
	}
	mainPort := c.Port
	if in.Port != 0 {
		mainPort = in.Port
	}
	p := in.SocksPort
	if p == 0 {
		p = autoSocksPort(s, mainPort)
	}
	if p < 1 || p > 65535 {
		return fmt.Errorf("Порт — число от 1 до 65535")
	}
	if p == mainPort {
		return fmt.Errorf("Порт %d уже у MTProto этого прокси — нужен другой", p)
	}
	for _, o := range Variants {
		if o.ID != "rs" && s[o.ID].Port == p {
			return fmt.Errorf("Порт %d уже у «%s» — выберите другой", p, o.Title)
		}
	}
	c.SocksOn, c.SocksLAN, c.SocksPort = true, in.SocksLAN, p
	return nil
}

// autoSocksPort picks the first free port from 1080 up (original UI behaviour).
// "Free" counts both proxies' MTProto ports and both SOCKS ports: a SOCKS
// listener of the other proxy is just as taken as its main port.
func autoSocksPort(s state, mainPort int) int {
	used := map[int]bool{mainPort: true}
	for _, o := range Variants {
		used[s[o.ID].Port] = true
		used[s[o.ID].SocksPort] = true
	}
	for p := 1080; p <= 1099; p++ {
		if !used[p] {
			return p
		}
	}
	return 1080
}

// applyExt validates and stores the «Из интернета» settings (original:
// tg_ext_set — MTProto proxies only, a host is required to open access).
func applyExt(v Variant, c *Config, in Config, effMode string) error {
	host := strings.ToLower(strings.TrimSpace(in.ExtHost))
	if host != "" {
		ip := net.ParseIP(host)
		if ip == nil && !hostRx.MatchString(host) {
			return fmt.Errorf("Адрес для ссылки — домен (например, myhome.ddns.net) или IPv4")
		}
		if ip != nil && ip.To4() == nil {
			return fmt.Errorf("Адрес для ссылки — домен (например, myhome.ddns.net) или IPv4")
		}
	}
	if in.ExtOpen {
		if host == "" {
			return fmt.Errorf("Укажите домен или внешний IP — без него ссылку из интернета не собрать")
		}
		if v.ID == "go" && effMode != "mtproto" {
			return fmt.Errorf("у этого прокси нет доступа из интернета")
		}
	}
	c.ExtHost, c.ExtOpen = host, in.ExtOpen
	return nil
}

// isGreyIP mirrors the original's _zm_ip_grey: private / CGNAT / link-local
// ranges that can never be reached from the internet directly.
func isGreyIP(s string) bool {
	ip := net.ParseIP(s)
	if ip == nil {
		return false
	}
	ip4 := ip.To4()
	if ip4 == nil {
		return false
	}
	switch {
	case ip4[0] == 10, ip4[0] == 127:
		return true
	case ip4[0] == 169 && ip4[1] == 254:
		return true
	case ip4[0] == 192 && ip4[1] == 168:
		return true
	case ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31:
		return true
	case ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127:
		return true
	}
	return false
}

var (
	wanMu sync.Mutex
	wanIP string
	wanAt time.Time
)

// publicIP is the address the internet sees (the router's WAN address when
// the PC sits behind NAT), cached for a few minutes.
func publicIP(ctx context.Context) string {
	wanMu.Lock()
	defer wanMu.Unlock()
	if time.Since(wanAt) < 5*time.Minute {
		return wanIP
	}
	wanAt = time.Now()
	t, err := app.FetchText(ctx, "https://api.ipify.org", 6*time.Second)
	if err == nil {
		if ip := net.ParseIP(strings.TrimSpace(t)); ip != nil && ip.To4() != nil {
			wanIP = ip.String()
		}
	}
	return wanIP
}

type ExtCheck struct {
	OK     bool     `json:"ok"`
	Host   string   `json:"host"`
	IPs    []string `json:"ips"`
	Match  bool     `json:"match"` // the host resolves to this machine's public address
	WAN    string   `json:"wan"`   // public address as seen from the internet
	Grey   bool     `json:"grey"`  // public address is grey (CGNAT) — unreachable
	NAT    bool     `json:"nat"`   // behind a home router: a port forward is needed
	Listen bool     `json:"listen"`
	Open   bool     `json:"open"`
	FWLive bool     `json:"fw_live"` // the «ZM » firewall rule is in place
	Port   int      `json:"port"`
}

// CheckExt runs the «Из интернета» diagnostics (original: tg_ext_check):
// resolve the host, compare with the public address, grey/NAT verdicts,
// whether the proxy listens and the firewall rule is in place.
func CheckExt(ctx context.Context, id, host string) (ExtCheck, error) {
	v, err := variant(id)
	if err != nil {
		return ExtCheck{}, err
	}
	if !installed(v) {
		return ExtCheck{}, fmt.Errorf("прокси не установлен")
	}
	mu.Lock()
	c := *load()[v.ID]
	mu.Unlock()
	host = strings.ToLower(strings.TrimSpace(host))
	out := ExtCheck{OK: true, Host: host, Port: c.Port, Open: c.ExtOpen}
	if host != "" {
		if ip := net.ParseIP(host); ip != nil && ip.To4() != nil {
			out.IPs = []string{ip.String()}
		} else if hostRx.MatchString(host) {
			rctx, cancel := context.WithTimeout(ctx, 6*time.Second)
			ips, lerr := net.DefaultResolver.LookupIP(rctx, "ip4", host)
			cancel()
			if lerr != nil {
				return ExtCheck{}, fmt.Errorf("Не удалось разрешить домен %s — проверьте написание и доступ к DNS", host)
			}
			for _, ip := range ips {
				if ip4 := ip.To4(); ip4 != nil && len(out.IPs) < 4 {
					out.IPs = append(out.IPs, ip4.String())
				}
			}
		} else {
			return ExtCheck{}, fmt.Errorf("Адрес не похож на домен или IPv4")
		}
	}
	out.WAN = publicIP(ctx)
	out.Grey = out.WAN != "" && isGreyIP(out.WAN)
	if lan := sysinfo.LanIP(); out.WAN != "" && lan != "" && out.WAN != lan {
		out.NAT = true
	}
	for _, s := range out.IPs {
		if s == out.WAN {
			out.Match = true
		}
	}
	st := osx.ProcStatus(procName(v))
	if st.Running {
		conn, derr := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(c.Port)), 700*time.Millisecond)
		if derr == nil {
			conn.Close()
			out.Listen = true
		}
	}
	out.FWLive = osx.FirewallRuleExists(fwName(v))
	return out, nil
}

// Boot starts enabled proxies when the service starts.
// Boot preserves best-effort service initialization. Backup restore uses
// BootChecked so a failed proxy start cannot be silently committed.
func Boot() {
	if err := BootChecked(); err != nil {
		app.Logf("tg boot: %v", err)
	}
}

// BootChecked reports every enabled proxy start failure to the caller.
func BootChecked() error {
	if app.S().DirectAll {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	s := load()
	var failures []error
	for _, v := range Variants {
		if c := s[v.ID]; c != nil && c.Enabled && installed(v) {
			if err := start(v, c); err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", v.ID, err))
			}
		}
	}
	return errors.Join(failures...)
}

// Tick restarts proxies on their own interval (router: tg_auto_tick).
func Tick() {
	if app.S().DirectAll { // «Всё напрямую» (П11)
		return
	}
	mu.Lock()
	defer mu.Unlock()
	s := load()
	changed := false
	for _, v := range Variants {
		c := s[v.ID]
		if !c.Enabled || c.AutoMin <= 0 || !installed(v) {
			continue
		}
		if time.Since(time.Unix(c.LastAutoAt, 0)) >= time.Duration(c.AutoMin)*time.Minute {
			c.LastAutoAt = time.Now().Unix()
			changed = true
			_ = start(v, c)
		}
	}
	if changed {
		save(s)
	}
}

func RestartAll() {
	mu.Lock()
	defer mu.Unlock()
	s := load()
	for _, v := range Variants {
		if c := s[v.ID]; c.Enabled && installed(v) {
			_ = start(v, c)
		}
	}
}

func StopAll() {
	for _, v := range Variants {
		osx.ProcStop(procName(v))
		osx.FirewallRemove(fwName(v))
	}
}
