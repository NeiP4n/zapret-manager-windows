package zapret

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

// Zapret2 = winws2 with lua desync programs (bol-van/zapret2). Like on the router it is an
// alternative to Zapret, not an add-on: both grab the same traffic through WinDivert.

const (
	Proc2Name   = "winws2"
	Default2Tag = "v1.0.8"
)

var default2Opt = []string{
	"--filter-tcp=80 --filter-l7=http <HOSTLIST> --payload=http_req --lua-desync=fake:blob=fake_default_http:tcp_md5 --lua-desync=multisplit:pos=method+2 --new",
	"--filter-tcp=443 --filter-l7=tls <HOSTLIST> --payload=tls_client_hello --lua-desync=fake:blob=fake_default_tls:tcp_md5:tcp_seq=-10000 --lua-desync=multidisorder:pos=1,midsld --new",
	"--filter-udp=443 --filter-l7=quic <HOSTLIST_NOAUTO> --payload=quic_initial --lua-desync=fake:blob=fake_default_quic:repeats=6",
}

func Winws2Exe() string  { return filepath.Join(app.BinZapret2, "winws2.exe") }
func Installed2() bool   { return app.Exists(Winws2Exe()) || (app.Dev && app.Exists(body2Path())) }
func body2Path() string  { return app.P("state", "strategy2.txt") }
func Opt2Get() string    { return app.ReadText(body2Path()) }
func ports2Path() string { return app.P("state", "zapret2_ports.json") }

// Ports2 mirrors the Zapret ports model (П4): the effective ports follow
// the strategy2 profiles unless the user switches to manual mode; the user's
// own ports are captured once and kept across strategies.
type Ports2 struct {
	TCP    string `json:"tcp"`
	UDP    string `json:"udp"`
	Manual bool   `json:"manual"`
	OwnTCP string `json:"own_tcp"`
	OwnUDP string `json:"own_udp"`
	OwnSet bool   `json:"own_set"`
}

var ports2KV = app.NewKV("zapret2_ports")

func loadPorts2() Ports2 {
	p := Ports2{TCP: "80,443", UDP: "443"}
	ports2KV.Load(&p)
	return p
}

func GetPorts2() Ports2 { return loadPorts2() }

func ownPorts2(p Ports2, stTCP, stUDP string) (string, string) {
	if p.OwnSet && !p.Manual {
		return normPorts(p.OwnTCP), normPorts(p.OwnUDP)
	}
	return diffPorts(p.TCP, stTCP), diffPorts(p.UDP, stUDP)
}

// SyncPorts2 reconciles the effective Zapret2 ports with the strategy2
// profiles (the П4 sync, second contour). Reports whether they changed.
func SyncPorts2() bool {
	p := loadPorts2()
	if p.Manual {
		return false
	}
	body := Lines(Opt2Get())
	if len(body) == 0 {
		return false
	}
	stTCP, stUDP, wildT, wildU := scanBodyPorts(body)
	ownTCP, ownUDP := ownPorts2(p, stTCP, stUDP)
	np := p
	changed := false
	if !np.OwnSet {
		np.OwnTCP, np.OwnUDP, np.OwnSet = ownTCP, ownUDP, true
	}
	if !wildT {
		if tgt := unionPorts(stTCP, ownTCP); tgt != "" && tgt != normPorts(np.TCP) {
			np.TCP, changed = tgt, true
		}
	}
	if !wildU {
		if tgt := unionPorts(stUDP, ownUDP); tgt != "" && tgt != normPorts(np.UDP) {
			np.UDP, changed = tgt, true
		}
	}
	if changed || !p.OwnSet {
		_ = ports2KV.Save(&np)
	}
	return changed
}

// Ports2Info is the panel view of the Zapret2 ports (same shape as PortsInfo).
func Ports2Info() PortsInfo {
	p := loadPorts2()
	body := Lines(Opt2Get())
	stTCP, stUDP, wildT, wildU := scanBodyPorts(body)
	ownTCP, ownUDP := ownPorts2(p, stTCP, stUDP)
	pi := PortsInfo{
		Installed: Installed2(),
		Sync:      !p.Manual,
		Opt:       len(body) > 0,
		TCP:       p.TCP, UDP: p.UDP,
		STCP: stTCP, SUDP: stUDP,
		OwnTCP: ownTCP, OwnUDP: ownUDP,
		WildTCP: wildT, WildUDP: wildU,
		DefTCP: defPortsTCP, DefUDP: defPortsUDP,
	}
	if !wildT {
		pi.MissTCP = diffPorts(stTCP, p.TCP)
		pi.ExtraTCP = diffPorts(p.TCP, stTCP)
		pi.TTCP = unionPorts(stTCP, ownTCP)
	}
	if !wildU {
		pi.MissUDP = diffPorts(stUDP, p.UDP)
		pi.ExtraUDP = diffPorts(p.UDP, stUDP)
		pi.TUDP = unionPorts(stUDP, ownUDP)
	}
	if pi.TTCP == "" {
		pi.TTCP = normPorts(p.TCP)
	}
	if pi.TUDP == "" {
		pi.TUDP = normPorts(p.UDP)
	}
	pi.Pending = pi.Sync && (pi.TTCP != normPorts(p.TCP) || pi.TUDP != normPorts(p.UDP))
	return pi
}

type Status2 struct {
	Installed       bool          `json:"installed"`
	Running         bool          `json:"running"`
	Enabled         bool          `json:"enabled"`
	Version         string        `json:"version"`
	DefenderBlocked bool          `json:"defender_blocked"`
	Zapret          bool          `json:"zapret_installed"`
	Expert          bool          `json:"expert"`
	Flowseal2       string        `json:"flowseal2"`
	YoutubeWS       string        `json:"youtube_ws"`
	Ports           Ports2        `json:"ports"`
	Proc            osx.ProcState `json:"proc"`
}

func GetStatus2() Status2 {
	s := app.S()
	st := Status2{Installed: Installed2(), Enabled: s.Zapret2Enabled, Version: s.Zapret2Version,
		Zapret: Installed(), Expert: s.Expert, Ports: GetPorts2(), Proc: osx.ProcStatus(Proc2Name),
		Flowseal2: s.Flowseal2Name, YoutubeWS: YoutubeWSMode(),
		DefenderBlocked: DefenderBlocked2()}
	st.Running = st.Proc.Running
	return st
}

func strategyArgs2(wsMode string, wsOn bool) []string {
	var bodyArgs []string
	bodyLines := Lines(Opt2Get())
	if wsOn {
		bodyLines = append([]string{youtubeWSProfile(wsMode)}, bodyLines...)
	}
	for _, l := range bodyLines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "#") {
			continue
		}
		t = strings.ReplaceAll(t, "<HOSTLIST_NOAUTO>", "--hostlist-exclude="+ExcludeList)
		t = strings.ReplaceAll(t, "<HOSTLIST>", "--hostlist-exclude="+ExcludeList)
		for _, f := range strings.Fields(t) {
			bodyArgs = append(bodyArgs, absPathArg(strings.ReplaceAll(f, `"`, "")))
		}
	}
	return bodyArgs
}

func build2Args() ([]string, error) {
	if err := checkScope(); err != nil {
		return nil, err
	}
	p := GetPorts2()
	lua := filepath.Join(app.BinZapret2, "lua")
	args := []string{}
	// winws2 (zapret2) has no nfqws1-style --wf-tcp/--wf-udp: the bare names
	// are ambiguous abbreviations (wf-tcp-in/-out/-empty) and winws2 exits at
	// once with "ambiguous option -- wf-tcp". Proven live on v1.0.8.
	if p.TCP != "" {
		args = append(args, "--wf-tcp-out="+p.TCP)
	}
	if p.UDP != "" {
		args = append(args, "--wf-udp-out="+p.UDP)
	}
	if app.S().DisableIPv6 {
		args = append(args, "--wf-l3=ipv4")
	}
	// Youtube WS (Flowseal 2.0.0): global wssize options + the two wssize
	// lua inits; the GooglevideoWS profile itself is prepended to the body
	// lines below. Without the delivered lua files the mode is inert.
	wsMode := YoutubeWSMode()
	wsOn := wsMode != "off" && youtubeWSReady()
	if wsOn {
		args = append(args, youtubeWSGlobals(wsMode)...)
	}
	for _, f := range []string{"zapret-lib.lua", "zapret-antidpi.lua", "zapret-auto.lua"} {
		args = append(args, "--lua-init=@"+filepath.Join(lua, f))
	}
	if wsOn {
		for _, f := range []string{"wssize-compensate.lua", "wssize-retry.lua"} {
			args = append(args, "--lua-init=@"+filepath.Join(lua, f))
		}
	}
	args = append(args, blobArgs()...)
	ipsetArg, err := foreignIpsetArg()
	if err != nil {
		return nil, err
	}
	bodyArgs := strategyArgs2(wsMode, wsOn)
	n := len(bodyArgs)
	// Traffic-mode scope (1.3.17): same shrink as the winws1 contour.
	if err := applyScope(&bodyArgs); err != nil {
		return nil, err
	}
	// The tunnel exclusion lands in EVERY section (1.3.17): inserted
	// over the whole body stream, where the --new boundaries are
	// visible — per line they are not.
	if ipsetArg != "" {
		bodyArgs = insertExcludeEverywhere(bodyArgs, ipsetArg)
	}
	// Partial overlaps need negative selectors in both modes.
	arg, ok, err := vpnHostlistExcludeArg()
	if err != nil {
		return nil, err
	}
	if ok {
		bodyArgs = insertHostlistExcludeEverywhere(bodyArgs, arg)
	}
	args = append(args, bodyArgs...)
	if n == 0 {
		return nil, fmt.Errorf("стратегия Zapret2 пуста")
	}
	return args, nil
}

func Restart2() error {
	routingPolicyStartMu.Lock()
	defer routingPolicyStartMu.Unlock()
	return restart2Locked()
}

func restart2Locked() error {
	if err := CheckSavedCompatibility(); err != nil {
		return errors.Join(err, stopBothChecked())
	}
	if app.S().DirectAll { // «Всё напрямую» (П11)
		return stopRestartProcess(Proc2Name)
	}
	s := app.S()
	SyncPorts2() // ports follow the strategy2 profiles, like in Zapret (П4)
	if !Installed2() || !s.Zapret2Enabled {
		return stopRestartProcess(Proc2Name)
	}
	if err := checkLaunchPolicy(); err != nil {
		stopErr := stopRestartProcess(Proc2Name)
		if errors.Is(err, errScopeEmpty) || errors.Is(err, errDirectTrafficMode) {
			return stopErr
		}
		stopOnPolicyFailure(err)
		return errors.Join(err, stopErr)
	}
	args, err := build2Args()
	if err != nil {
		stopErr := stopRestartProcess(Proc2Name)
		if errors.Is(err, errScopeEmpty) {
			// A scoped mode with no eligible destinations is a normal pause.
			return stopErr
		}
		stopOnPolicyFailure(err)
		return errors.Join(err, stopErr)
	}
	if err := startRoutingProcess(guardedRoutingSpec(osx.ProcSpec{Name: Proc2Name, Exe: Winws2Exe(), Args: args, Dir: app.BinZapret2, Restart: true}, true)); err != nil {
		stopErr := stopRestartProcess(Proc2Name)
		stopOnPolicyFailure(err)
		return errors.Join(err, stopErr)
	}
	time.Sleep(700 * time.Millisecond)
	if st := osx.ProcStatus(Proc2Name); !st.Running && !app.Dev {
		err := crashErr("winws2", "zapret2", Proc2Name, Winws2Exe())
		return errors.Join(err, stopRestartProcess(Proc2Name))
	}
	return nil
}

// SetEnabled2 starts/stops Zapret2. Zapret and Zapret2 can't run together unless expert mode.
func SetEnabled2(on bool) error {
	routingPolicyStartMu.Lock()
	defer routingPolicyStartMu.Unlock()
	if !on {
		app.Update(func(s *app.Settings) { s.Zapret2Enabled = false })
		return osx.ProcStopChecked(Proc2Name)
	}
	s := app.S()
	if s.DirectAll {
		return app.ErrDirectAll
	}
	s.Zapret2Enabled = true
	if err := savedCompatibility(s); err != nil {
		return err
	}
	if err := checkLaunchPolicy(); err != nil {
		stopOnPolicyFailure(err)
		return err
	}
	if !Installed2() {
		return fmt.Errorf("Zapret2 не установлен")
	}
	app.Update(func(s *app.Settings) { s.Zapret2Enabled = true })
	return restart2Locked()
}

func SetOpt2(content string) error {
	content = NormalizePaths(strings.ReplaceAll(content, "\r", ""))
	if !strings.Contains(content, "--") {
		return fmt.Errorf("в стратегии нет ни одного параметра --…")
	}
	backup2Body()
	if err := app.WriteText(body2Path(), strings.TrimSpace(content)+"\n"); err != nil {
		return err
	}
	return Restart2()
}

// SetPorts2 applies a Zapret2 ports edit (the П4 editor, second contour):
// in sync mode tcp/udp are the user's own ports and the effective ones are
// re-derived from the strategy; in manual mode they are the effective ports.
// A failed start restores the previous ports.
func SetPorts2(mode, tcp, udp string) (PortsInfo, error) {
	if !Installed2() {
		return PortsInfo{}, fmt.Errorf("Zapret2 не установлен")
	}
	if mode != "sync" && mode != "manual" {
		return PortsInfo{}, fmt.Errorf("неизвестный режим")
	}
	ctcp, err := cleanPorts(tcp)
	if err != nil {
		return PortsInfo{}, fmt.Errorf("TCP: %w", err)
	}
	cudp, err := cleanPorts(udp)
	if err != nil {
		return PortsInfo{}, fmt.Errorf("UDP: %w", err)
	}
	if len(Lines(Opt2Get())) == 0 {
		return PortsInfo{}, fmt.Errorf("стратегия Zapret2 пуста")
	}
	old := loadPorts2()
	np := old
	changed := false
	if mode == "sync" {
		np.OwnTCP, np.OwnUDP, np.OwnSet = normPorts(ctcp), normPorts(cudp), true
		np.Manual = false
		if err := ports2KV.Save(&np); err != nil {
			return PortsInfo{}, err
		}
		changed = SyncPorts2()
	} else {
		if ctcp == "" && cudp == "" {
			return PortsInfo{}, fmt.Errorf("укажите хотя бы один порт TCP или UDP")
		}
		changed = normPorts(ctcp) != normPorts(old.TCP) || normPorts(cudp) != normPorts(old.UDP)
		np.Manual = true
		np.TCP, np.UDP = ctcp, cudp
		if err := ports2KV.Save(&np); err != nil {
			return PortsInfo{}, err
		}
	}
	if changed {
		if err := Restart2(); err != nil {
			_ = ports2KV.Save(&old)
			_ = Restart2()
			return PortsInfo{}, fmt.Errorf("Zapret2 не запустился с этими портами — прежние порты возвращены")
		}
	}
	return Ports2Info(), nil
}

func Install2(j *app.Job) error {
	ctx := j.Ctx()
	if Installed() && !app.S().Expert {
		return fmt.Errorf("установлен Zapret — он несовместим с Zapret2. Сначала удалите Zapret (или включите Expert mode)")
	}
	j.Say("==> Определяем версию Zapret2")
	tag := app.LatestTag(ctx, "bol-van/zapret2")
	if tag == "" {
		tag = Default2Tag
		j.Say("!! Не удалось определить версию, использую %s", tag)
	}
	url := fmt.Sprintf("%s/bol-van/zapret2/releases/download/%s/zapret2-%s.zip", app.GHMain, tag, tag)
	zp := filepath.Join(app.TmpDir, "zapret2.zip")
	j.Say("==> Скачиваем %s", url)
	if err := app.Download(ctx, url, zp, 5, j); err != nil {
		if defenderBlockedErr(err) {
			return defenderJobErr(j, "zapret2", err)
		}
		return fmt.Errorf("не удалось скачать архив Zapret2")
	}
	defer os.Remove(zp)
	osx.ProcStop(Proc2Name)
	j.Say("==> Распаковываем winws2, lua-скрипты и fake-файлы")
	n, err := app.Unzip(zp, app.Base, func(name string) string {
		parts := strings.SplitN(name, "/", 2)
		if len(parts) < 2 {
			return ""
		}
		rel := parts[1]
		switch {
		case strings.HasPrefix(rel, "binaries/windows-x86_64/"):
			return "bin/zapret2/" + strings.TrimPrefix(rel, "binaries/windows-x86_64/")
		case strings.HasPrefix(rel, "lua/"):
			return "bin/zapret2/" + rel
		case strings.HasPrefix(rel, "files/fake/"):
			if app.Exists(filepath.Join(app.Base, filepath.FromSlash(rel))) {
				return ""
			}
			return rel
		}
		return ""
	})
	if err != nil {
		if defenderBlockedErr(err) {
			return defenderJobErr(j, "zapret2", err)
		}
		return fmt.Errorf("ошибка распаковки: %v", err)
	}
	setDefenderFlag("zapret2", false) // файлы на диске — блокировка установки позади
	j.Say("   ✓ Файлов: %d", n)
	_ = os.MkdirAll(app.ListsDir, 0o755)
	if !app.Exists(ListPath(ExcludeList)) {
		_ = RefreshExclude(ctx)
	}
	if strings.TrimSpace(Opt2Get()) == "" {
		_ = app.WriteText(body2Path(), strings.Join(default2Opt, "\n")+"\n")
	}
	app.Update(func(s *app.Settings) { s.Zapret2Version = strings.TrimPrefix(tag, "v"); s.Zapret2Enabled = true })
	checkBlobs2(ctx, j.Say) // the router runs the same blob check at install
	j.Say("==> Запускаем winws2")
	if err := Restart2(); err != nil {
		return err
	}
	j.Say("==> Готово, Zapret2 установлен (%s)", tag)
	return nil
}

func Remove2(j *app.Job) error {
	j.Say("==> Останавливаем Zapret2")
	osx.ProcStop(Proc2Name)
	osx.UnloadWinDivert()
	app.Remove(app.BinZapret2, body2Path(), body2BakPath(), ports2Path())
	_ = os.MkdirAll(app.BinZapret2, 0o755)
	app.Update(func(s *app.Settings) { s.Zapret2Enabled, s.Zapret2Version = false, "" })
	j.Say("==> Готово, Zapret2 удалён")
	return nil
}
