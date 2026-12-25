// Package awg is the "AmneziaWG" page: the AmneziaWG for Windows client, tunnel services, and
// free Cloudflare WARP keys with AmneziaWG obfuscation (shared WARP.conf with Mixomo / Steer).
package awg

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

const (
	clientRepo = "amnezia-vpn/amneziawg-windows-client"
	WarpName   = "warp"
	// WarpPeer is the well-known Cloudflare WARP server key (router:
	// AWG_WARP_PEER) — any tunnel whose peer matches is a WARP tunnel.
	WarpPeer = "bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo="
)

var (
	apis = []string{
		"https://api.cloudflareclient.com/v0a4005/reg",
		"https://api.cloudflareclient.com/v0i1909051800/reg",
		"https://api.cloudflareclient.com/v0a2158/reg",
		"https://api.cloudflareclient.com/v0a1922/reg",
		"https://edge-client-api.vercel.app/v0a4005/reg",
	}
	cfVer     = "a-6.11-2223"
	Endpoints = []string{"engage.cloudflareclient.com:4500", "engage.cloudflareclient.com:2408", "162.159.192.1:2408",
		"162.159.193.1:2408", "162.159.195.1:2408", "188.114.97.1:2408", "188.114.98.1:500", "188.114.99.1:4500"}
	I1Kinds  = []string{"quic", "quic2", "dns", "stun", "icloud", "sip", "none"}
	nameRx   = regexp.MustCompile(`^[A-Za-z0-9_=+.-]{1,32}$`)
	i1Hosts  = []string{"www.apple.com", "www.google.com", "www.microsoft.com", "cdn.jsdelivr.net"}
	progDirs = []string{`C:\Program Files\AmneziaWG`, `C:\Program Files (x86)\AmneziaWG`}
)

func Dir() string { return app.P("awg") }

func confPath(name string) string { return filepath.Join(Dir(), name+".conf") }

// WarpConf is the shared WARP configuration path (router: /root/WARP.conf).
func WarpConf() string { return confPath(WarpName) }

func clientExe() string {
	for _, d := range progDirs {
		if p := filepath.Join(d, "amneziawg.exe"); app.Exists(p) {
			return p
		}
	}
	return ""
}

func awgExe() string {
	for _, d := range progDirs {
		if p := filepath.Join(d, "awg.exe"); app.Exists(p) {
			return p
		}
	}
	return ""
}

func ClientInstalled() bool { return clientExe() != "" || app.Dev }

func serviceName(name string) string { return "AmneziaWGTunnel$" + name }

// ---------------- client install ----------------

func InstallClient(j *app.Job) error {
	if runtime.GOOS != "windows" && !app.Dev {
		return fmt.Errorf("только для Windows")
	}
	j.Say("==> Узнаём последнюю версию AmneziaWG для Windows")
	tag := app.LatestTag(j.Ctx(), clientRepo)
	if tag == "" {
		return fmt.Errorf("не удалось узнать версию — проверьте доступ к GitHub")
	}
	ver := strings.TrimPrefix(tag, "v")
	msi := fmt.Sprintf("amneziawg-amd64-%s.msi", ver)
	url := fmt.Sprintf("%s/%s/releases/download/%s/%s", app.GHMain, clientRepo, tag, msi)
	dst := filepath.Join(app.TmpDir, msi)
	j.Say("==> Скачиваем %s", msi)
	if err := app.Download(j.Ctx(), url, dst, 4, j); err != nil {
		return err
	}
	defer os.Remove(dst)
	j.Say("==> Устанавливаем (msiexec, без окон)")
	if out, err := osx.Run(j.Ctx(), 5*time.Minute, "msiexec", "/i", dst, "/qn", "/norestart"); err != nil {
		return fmt.Errorf("msiexec: %v %s", err, out)
	}
	if !ClientInstalled() {
		return fmt.Errorf("установщик завершился, но amneziawg.exe не найден")
	}
	j.Say("==> Готово, AmneziaWG %s установлен", ver)
	return nil
}

func RemoveClient(j *app.Job) error {
	for _, t := range Tunnels() {
		j.Say("==> Останавливаем туннель %s", t.Name)
		_ = Stop(t.Name)
	}
	j.Say("==> Удаляем AmneziaWG")
	out, err := osx.PS(j.Ctx(), 5*time.Minute, `$p=Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*','HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*' -EA SilentlyContinue | ?{$_.DisplayName -like 'AmneziaWG*'}; foreach($x in $p){ Start-Process msiexec.exe -ArgumentList '/x',$x.PSChildName,'/qn','/norestart' -Wait }`)
	if err != nil {
		return fmt.Errorf("%v %s", err, out)
	}
	j.Say("==> Готово (сохранённые конфиги остались в %s)", Dir())
	return nil
}

// ---------------- tunnels ----------------

type Tunnel struct {
	ConfigError string `json:"config_error,omitempty"`
	Name        string `json:"name"`
	Running     bool   `json:"running"`
	Address     string `json:"address"`
	Endpoint    string `json:"endpoint"`
	Allowed     string `json:"allowed"`
	FullRoute   bool   `json:"full_route"`
	Handshake   int64  `json:"handshake"`
	Obfs        bool   `json:"obfs"`
	Warp        bool   `json:"warp"`
	WarpPeer    bool   `json:"warp_peer"`
}

func field(conf, key string) string {
	rx := regexp.MustCompile(`(?mi)^\s*` + regexp.QuoteMeta(key) + `\s*=\s*(.+?)\s*$`)
	if m := rx.FindStringSubmatch(conf); m != nil {
		return m[1]
	}
	return ""
}

// Tunnels reads current handshakes for operations that require fresh state.
func Tunnels() []Tunnel { return tunnels(handshake) }

// StatusTunnels rate-limits the external handshake command used by the dashboard.
func StatusTunnels() []Tunnel { return tunnels(statusHandshakes.get) }

func tunnels(readHandshake func(string) int64) []Tunnel {
	files, _ := filepath.Glob(filepath.Join(Dir(), "*.conf"))
	sort.Strings(files)
	var out []Tunnel
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".conf")
		raw, readErr := os.ReadFile(f)
		c := string(raw)
		t := Tunnel{Name: name, Address: field(c, "Address"), Endpoint: field(c, "Endpoint"), Allowed: field(c, "AllowedIPs"),
			Obfs: field(c, "Jc") != "", Warp: name == WarpName, WarpPeer: field(c, "PublicKey") == WarpPeer}
		if readErr != nil {
			t.ConfigError = "Не удалось прочитать конфигурацию туннеля"
		} else {
			t.ConfigError = tunnelConfigError(c)
		}
		if t.ConfigError != "" {
			// The filename and service state are independent of file contents.
			t = Tunnel{Name: name, Warp: name == WarpName, ConfigError: t.ConfigError}
		}
		t.FullRoute = strings.Contains(t.Allowed, "0.0.0.0/0")
		t.Running = osx.ServiceState(serviceName(name)) == "running" || (app.Dev && devTunnelRunning(name))
		if t.Running {
			t.Handshake = readHandshake(name)
		}
		out = append(out, t)
	}
	return out
}

var devUp sync.Map

func devTunnelRunning(name string) bool {
	v, _ := devUp.Load(name)
	return v == true
}

func handshake(name string) int64 {
	exe := awgExe()
	if exe == "" {
		return 0
	}
	out, err := osx.Run(nil, 10*time.Second, exe, "show", name, "latest-handshakes")
	if err != nil {
		return 0
	}
	f := strings.Fields(out)
	if len(f) >= 2 {
		n, _ := strconv.ParseInt(f[len(f)-1], 10, 64)
		return n
	}
	return 0
}

func GetConf(name string) (string, error) {
	if !nameRx.MatchString(name) {
		return "", fmt.Errorf("недопустимое имя туннеля")
	}
	return app.ReadText(confPath(name)), nil
}

// SaveConf validates and stores a tunnel; a running tunnel is restarted with the new config.
// Per-tunnel operation lock: manual edits, GenerateWarp and autofix
// otherwise overwrite each other's config mid-probe.
var tunnelMus sync.Map

func lockTunnel(name string) func() {
	m, _ := tunnelMus.LoadOrStore(name, &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func SaveConf(name, conf string) error {
	defer lockTunnel(name)()
	return saveConfLocked(name, conf)
}

func saveConfLocked(name, conf string) error {
	if !nameRx.MatchString(name) {
		return fmt.Errorf("имя туннеля: латиница, цифры, _ . - (до 32 символов)")
	}
	conf = strings.ReplaceAll(conf, "\r", "")
	if !strings.Contains(conf, "[Interface]") || !strings.Contains(conf, "[Peer]") || field(conf, "PrivateKey") == "" || field(conf, "PublicKey") == "" {
		return fmt.Errorf("вставьте конфигурацию с секциями [Interface] (PrivateKey, Address) и [Peer] (PublicKey, Endpoint)")
	}
	_ = os.MkdirAll(Dir(), 0o700)
	old, _ := os.ReadFile(confPath(name))
	running := osx.ServiceState(serviceName(name)) == "running"
	if err := writeConfAtomic(confPath(name), []byte(strings.ReplaceAll(strings.TrimSpace(conf), "\n", "\r\n")+"\r\n")); err != nil {
		return err
	}
	if running {
		if err := stopLocked(name); err != nil {
			return err
		}
		if err := startLocked(name); err != nil {
			// Roll back: a failed restart must not leave the tunnel
			// down on a config that never came up.
			if len(old) > 0 {
				_ = writeConfAtomic(confPath(name), old)
				_ = startLocked(name)
			}
			return err
		}
	}
	return nil
}

// writeConfAtomic replaces a tunnel config (contains the private
// key) via temp+rename at 0600: a crash never leaves a truncated
// config, and the secret never sits in a world-readable temp file.
func writeConfAtomic(p string, data []byte) error {
	rb := make([]byte, 8)
	if _, err := rand.Read(rb); err != nil {
		return err
	}
	tmp := p + ".zmtmp-" + hex.EncodeToString(rb)
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	for i := 0; i < 50; i++ {
		if err = os.Rename(tmp, p); err == nil {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return err
}

func Start(name string) error {
	defer lockTunnel(name)()
	return startLocked(name)
}

func startLocked(name string) (retErr error) {
	statusHandshakes.forget(name)
	defer statusHandshakes.forget(name)
	if app.S().DirectAll {
		return app.ErrDirectAll
	}
	if !nameRx.MatchString(name) || !app.Exists(confPath(name)) {
		return fmt.Errorf("туннель не найден")
	}
	if app.Dev {
		devUp.Store(name, true)
		return nil
	}
	exe := clientExe()
	if exe == "" {
		return fmt.Errorf("AmneziaWG не установлен — сначала установите клиент")
	}
	if osx.ServiceState(serviceName(name)) != "" {
		_, _ = osx.Run(nil, 30*time.Second, exe, "/uninstalltunnelservice", name)
		time.Sleep(time.Second)
	}
	out, err := osx.Run(nil, 60*time.Second, exe, "/installtunnelservice", confPath(name))
	if err != nil {
		return fmt.Errorf("не удалось поднять туннель: %v %s", err, out)
	}
	return nil
}

func Stop(name string) error {
	defer lockTunnel(name)()
	return stopLocked(name)
}

func stopLocked(name string) (retErr error) {
	statusHandshakes.forget(name)
	defer statusHandshakes.forget(name)
	if app.Dev {
		devUp.Delete(name)
		return nil
	}
	exe := clientExe()
	if exe == "" {
		return nil
	}
	_, err := osx.Run(nil, 60*time.Second, exe, "/uninstalltunnelservice", name)
	return err
}

// RunningTunnelNames selects the tunnels a shutdown must stop. Pure.
func RunningTunnelNames(ts []Tunnel) []string {
	var out []string
	for _, t := range ts {
		if t.Running {
			out = append(out, t.Name)
		}
	}
	return out
}

// StopAllRunning stops every running tunnel and returns the names it
// stopped (1.3.7, H4). Until 1.3.7 only the console host's exit path
// stopped tunnels; a service stop — including «Выключить всё» in
// service mode — left them routing traffic while the user believed
// everything was off. core.Shutdown owns the stop now, for every
// host; tunnels are started manually, so nothing restarts them
// behind the user's back either.
func StopAllRunning() []string {
	names := RunningTunnelNames(Tunnels())
	for _, n := range names {
		if err := Stop(n); err != nil {
			app.Logf("shutdown: туннель %s: %v", n, err)
		}
	}
	return names
}

func Delete(name string) error {
	defer lockTunnel(name)()
	if !nameRx.MatchString(name) {
		return fmt.Errorf("недопустимое имя")
	}
	_ = stopLocked(name)
	app.Remove(confPath(name))
	return nil
}

// SetFullRoute switches a tunnel between "весь интернет в туннель" and only its own subnet.
func SetFullRoute(name string, on bool) error {
	c, err := GetConf(name)
	if err != nil || c == "" {
		return fmt.Errorf("туннель не найден")
	}
	allowed := "0.0.0.0/0, ::/0"
	if !on {
		addr := strings.Split(field(c, "Address"), ",")[0]
		ip := strings.TrimSpace(strings.Split(addr, "/")[0])
		allowed = ip + "/32"
		if pi := net.ParseIP(ip); pi != nil && pi.To4() != nil {
			allowed = pi.Mask(net.CIDRMask(24, 32)).String() + "/24"
		}
	}
	rx := regexp.MustCompile(`(?mi)^\s*AllowedIPs\s*=.*$`)
	return SaveConf(name, rx.ReplaceAllString(c, "AllowedIPs = "+allowed))
}

// ---------------- WARP ----------------

type Keys struct {
	Priv, Pub, Peer, V4, V6 string
}

func genKey() (priv, pub string, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return
	}
	b[0] &= 248
	b[31] &= 127
	b[31] |= 64
	k, err := ecdh.X25519().NewPrivateKey(b)
	if err != nil {
		return
	}
	return base64.StdEncoding.EncodeToString(b), base64.StdEncoding.EncodeToString(k.PublicKey().Bytes()), nil
}

// Register gets a free WARP account from Cloudflare (or the community relay) — _awg_cf_register.
func Register(ctx context.Context, say func(string, ...any)) (*Keys, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	priv, pub, err := genKey()
	if err != nil {
		return nil, err
	}
	dead := map[string]bool{}
	cl := &http.Client{Timeout: 25 * time.Second}
	for _, api := range apis {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		host := strings.SplitN(strings.TrimPrefix(api, "https://"), "/", 2)[0]
		if dead[host] {
			continue
		}
		body := fmt.Sprintf(`{"key":"%s","install_id":"","fcm_token":"","tos":"%s","type":"Android","model":"","locale":"en_US"}`,
			pub, time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
		req, _ := http.NewRequestWithContext(ctx, "POST", api, bytes.NewReader([]byte(body)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "okhttp/3.12.1")
		req.Header.Set("CF-Client-Version", cfVer)
		resp, err := cl.Do(req)
		if err != nil {
			if cancelled := ctx.Err(); cancelled != nil {
				return nil, cancelled
			}
			say("   %s: нет связи", host)
			dead[host] = true
			continue
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode != 200 && resp.StatusCode != 201 {
			say("   %s: ответ %d", host, resp.StatusCode)
			continue
		}
		var r struct {
			ID     string `json:"id"`
			Token  string `json:"token"`
			Config struct {
				Peers []struct {
					PublicKey string `json:"public_key"`
				} `json:"peers"`
				Interface struct {
					Addresses struct{ V4, V6 string } `json:"addresses"`
				} `json:"interface"`
			} `json:"config"`
			Result *json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(data, &r); err != nil {
			continue
		}
		if r.Result != nil {
			_ = json.Unmarshal(*r.Result, &r)
		}
		if len(r.Config.Peers) == 0 || r.Config.Interface.Addresses.V4 == "" {
			say("   %s: в ответе нет ключа сервера", host)
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if r.ID != "" && r.Token != "" {
			req, _ := http.NewRequestWithContext(ctx, "PATCH", api+"/"+r.ID, bytes.NewReader([]byte(`{"warp_enabled":true}`)))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("User-Agent", "okhttp/3.12.1")
			req.Header.Set("CF-Client-Version", cfVer)
			req.Header.Set("Authorization", "Bearer "+r.Token)
			if resp, err := cl.Do(req); err == nil {
				resp.Body.Close()
				if resp.StatusCode/100 != 2 {
					say("   %s: ключ выдан, но WARP не включился (%d)", host, resp.StatusCode)
					dead[host] = true
					continue
				}
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		say("   ключи выданы (%s)", host)
		return &Keys{Priv: priv, Pub: pub, Peer: r.Config.Peers[0].PublicKey, V4: r.Config.Interface.Addresses.V4, V6: r.Config.Interface.Addresses.V6}, nil
	}
	return nil, fmt.Errorf("ключи WARP не получены — ни один источник не ответил")
}

func rnd(a, b int) int {
	n, _ := rand.Int(rand.Reader, big.NewInt(int64(b-a+1)))
	return a + int(n.Int64())
}

func rstr(n int) string {
	const al = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, n)
	for i := range b {
		b[i] = al[rnd(0, len(al)-1)]
	}
	return string(b)
}

// I1 builds the AmneziaWG 1.5 "special junk" signature packet (_awg_i1).
func I1(kind string) string {
	host := i1Hosts[rnd(0, len(i1Hosts)-1)]
	switch kind {
	case "quic":
		return i1Quic
	case "quic2":
		return i1Quic2
	case "icloud":
		return i1ICloud
	case "dns":
		q := ""
		for _, l := range strings.Split(host, ".") {
			q += fmt.Sprintf("%02x", len(l)) + hex.EncodeToString([]byte(l))
		}
		p := rnd(60, 180)
		return fmt.Sprintf("<r 2><b 0x01000001000000000001%s0000010001000029100000000000%04x000c%04x><r %d>", q, p+4, p, p)
	case "stun":
		s := rnd(4, 8) * 4
		return fmt.Sprintf("<b 0x0001%04x2112a442><r 12><b 0x8022%04x%s>", s+4, s, hex.EncodeToString([]byte(rstr(s))))
	case "sip":
		msg := strings.Join([]string{
			"OPTIONS sip:" + host + " SIP/2.0",
			fmt.Sprintf("Via: SIP/2.0/UDP 192.168.%d.%d:5060;branch=z9hG4bK%s", rnd(0, 255), rnd(2, 254), rstr(10)),
			fmt.Sprintf("From: <sip:%s@%s>;tag=%d", rstr(8), host, rnd(100000, 999999)),
			"To: <sip:" + host + ">", "Call-ID: " + rstr(16) + "@" + host, fmt.Sprintf("CSeq: %d OPTIONS", rnd(1000, 9999)),
			"Max-Forwards: 70", "User-Agent: PJSIP/2.13", "Content-Length: 0", "", ""}, "\r\n")
		return "<b 0x" + hex.EncodeToString([]byte(msg)) + ">"
	}
	return ""
}

// sipPair builds the SIP-call masking pair (router: AWG_SIP_I1/AWG_SIP_I2):
// an INVITE as I1 and its «100 Trying» answer as I2, sharing Via branch,
// Call-ID and CSeq so the two signature packets look like one call.
func sipPair() (i1, i2 string) {
	host := i1Hosts[rnd(0, len(i1Hosts)-1)]
	user, from := rstr(8), rstr(8)
	branch := "z9hG4bK" + rstr(10)
	tag := rnd(100000, 999999)
	callID := rstr(16) + "@" + host
	cseq := rnd(1000, 9999)
	via := fmt.Sprintf("SIP/2.0/UDP 192.168.%d.%d:5060;branch=%s", rnd(0, 255), rnd(2, 254), branch)
	fromLine := fmt.Sprintf("From: <sip:%s@%s>;tag=%d", from, host, tag)
	invite := strings.Join([]string{
		"INVITE sip:" + user + "@" + host + " SIP/2.0",
		"Via: " + via,
		fromLine,
		"To: <sip:" + user + "@" + host + ">",
		"Call-ID: " + callID,
		fmt.Sprintf("CSeq: %d INVITE", cseq),
		"Max-Forwards: 70", "User-Agent: PJSIP/2.13", "Content-Length: 0", "", ""}, "\r\n")
	trying := strings.Join([]string{
		"SIP/2.0 100 Trying",
		"Via: " + via,
		"To: <sip:" + user + "@" + host + ">",
		fromLine,
		"Call-ID: " + callID,
		fmt.Sprintf("CSeq: %d INVITE", cseq),
		"Content-Length: 0", "", ""}, "\r\n")
	return "<b 0x" + hex.EncodeToString([]byte(invite)) + ">", "<b 0x" + hex.EncodeToString([]byte(trying)) + ">"
}

// WarpConfText renders a WARP config with the router's obfuscation defaults.
func WarpConfText(k *Keys, endpoint, i1 string, full bool) string {
	return warpConfText(k, endpoint, i1, "", full)
}

// warpConfText is WarpConfText with an optional second signature packet:
// with I2 set (SIP masking) the config also gains RandomTrailers and
// DisableCookies, like the router's _awg_write_sip_conf.
func warpConfText(k *Keys, endpoint, i1, i2 string, full bool) string {
	addr := k.V4
	if k.V6 != "" {
		addr += ", " + k.V6
	}
	allowed := "0.0.0.0/0, ::/0"
	if !full {
		allowed = "162.159.0.0/16, 188.114.96.0/22"
	}
	lines := []string{"[Interface]", "PrivateKey = " + k.Priv, "Address = " + addr, "DNS = 1.1.1.1, 1.0.0.1", "MTU = 1280",
		"S1 = 0", "S2 = 0", "Jc = 4", "Jmin = 40", "Jmax = 70", "H1 = 1", "H2 = 2", "H3 = 3", "H4 = 4"}
	if i1 != "" {
		lines = append(lines, "I1 = "+i1)
	}
	if i2 != "" {
		lines = append(lines, "I2 = "+i2, "RandomTrailers = on", "DisableCookies = on")
	}
	lines = append(lines, "", "[Peer]", "PublicKey = "+k.Peer, "AllowedIPs = "+allowed, "Endpoint = "+endpoint, "PersistentKeepalive = 25")
	return strings.Join(lines, "\n") + "\n"
}

type WarpOpts struct {
	Endpoint string `json:"endpoint"` // "" / "auto" = probe
	I1       string `json:"i1"`
	Full     bool   `json:"full"`
	NewKeys  bool   `json:"new_keys"`
}

func keysFromConf(c string) *Keys {
	if c == "" || field(c, "PrivateKey") == "" {
		return nil
	}
	addr := strings.Split(field(c, "Address"), ",")
	k := &Keys{Priv: field(c, "PrivateKey"), Peer: field(c, "PublicKey"), V4: strings.TrimSpace(addr[0])}
	if len(addr) > 1 {
		k.V6 = strings.TrimSpace(addr[1])
	}
	return k
}

// probeHandshakeFresh checks the observation used by manual endpoint probing.
func probeHandshakeFresh(current, previous int64, start, now time.Time) bool {
	return current > 0 && current > previous && current >= start.Unix() && current <= now.Unix()
}

// GenerateWarp creates/refreshes WARP.conf and (optionally) probes endpoints by bringing the
// tunnel up and waiting for a handshake (_awg_try).
func GenerateWarp(j *app.Job, o WarpOpts) error {
	defer lockTunnel(WarpName)()
	if o.I1 == "" {
		o.I1 = "quic"
	}
	if err := j.Ctx().Err(); err != nil {
		return err
	}
	original, err := readWarpFile(WarpConf())
	if err != nil {
		return fmt.Errorf("чтение WARP.conf: %w", err)
	}
	eps := []string{o.Endpoint}
	if o.Endpoint == "" || o.Endpoint == "auto" {
		eps = Endpoints
	}
	for _, ep := range eps {
		host, port, e := net.SplitHostPort(ep)
		n, pe := strconv.Atoi(port)
		if e != nil || pe != nil || host == "" || n < 1 || n > 65535 || strings.ContainsAny(host, " \r\n\t#;") {
			return fmt.Errorf("недопустимая точка входа WARP (ожидается адрес:порт)")
		}
	}
	probe := len(eps) > 1 && ClientInstalled() && !app.Dev
	ops, err := warpTrialBackend(original, j.Say)
	if err != nil {
		return fmt.Errorf("подготовка приватных файлов WARP: %w", err)
	}
	state, err := ops.state()
	if err != nil {
		return fmt.Errorf("чтение состояния WARP: %w", err)
	}
	if state != "running" && state != "absent" {
		return fmt.Errorf("служба в состоянии %s — безопасный автоподбор не начат", state)
	}
	if state == "running" && (!validWarpConf(original.data) || clientExe() == "") {
		return fmt.Errorf("исходная конфигурация или клиент отсутствует; безопасный откат невозможен")
	}
	if (probe || state == "running") && app.S().DirectAll {
		return app.ErrDirectAll
	}
	k := keysFromConf(string(original.data))
	if k == nil || o.NewKeys {
		j.Say("==> Получаем ключи WARP")
		if k, err = Register(j.Ctx(), j.Say); err != nil {
			return err
		}
	} else {
		j.Say("==> Ключи WARP уже есть — оставляем их")
	}
	if err = j.Ctx().Err(); err != nil {
		return err
	}
	if k == nil || k.Priv == "" || k.Peer == "" {
		return fmt.Errorf("некорректные ключи WARP")
	}
	i1, i2 := I1(o.I1), ""
	if o.I1 == "sip" {
		i1, i2 = sipPair()
		j.Say("==> Маскировка SIP: пара пакетов INVITE/100 Trying, RandomTrailers и DisableCookies (старые версии AmneziaWG эти параметры просто пропустят)")
	}
	currentState, e := ops.state()
	if e != nil {
		return fmt.Errorf("чтение состояния WARP после подготовки: %w", e)
	}
	if currentState != state {
		return fmt.Errorf("состояние службы изменилось во время подготовки; повторите операцию")
	}

	ep, err := runWarpTrial(j.Ctx(), original, eps, func(ep string) []byte {
		conf := strings.ReplaceAll(warpConfText(k, ep, i1, i2, o.Full), "\r", "")
		return []byte(strings.ReplaceAll(strings.TrimSpace(conf), "\n", "\r\n") + "\r\n")
	}, probe, ops)
	if err != nil {
		return err
	}
	if probe {
		j.Say("   ✓ новое рукопожатие — используем %s", ep)
	} else {
		j.Say("==> WARP.conf сохранён (точка входа %s)", ep)

	}
	return nil
}

type StatusInfo struct {
	Client    bool     `json:"client"`
	Tunnels   []Tunnel `json:"tunnels"`
	Warp      bool     `json:"warp"`
	Endpoints []string `json:"endpoints"`
	I1Kinds   []string `json:"i1_kinds"`
	Dir       string   `json:"dir"`
	Fix       FixInfo  `json:"fix"`
}

func Status() StatusInfo {
	return StatusInfo{Client: ClientInstalled(), Tunnels: StatusTunnels(), Warp: app.Exists(WarpConf()),
		Endpoints: Endpoints, I1Kinds: I1Kinds, Dir: Dir(), Fix: FixStatus()}
}
