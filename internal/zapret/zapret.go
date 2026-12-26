// Package zapret manages winws.exe (the Windows build of nfqws) and its strategy — the Windows
// counterpart of the router's /etc/init.d/zapret + NFQWS_OPT handling in backend.sh.
package zapret

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

const (
	ProcName      = "winws"
	DefaultTag    = "v72.13"
	FlowsealZip   = "https://github.com/Flowseal/zapret-discord-youtube/archive/refs/heads/main.zip"
	FlowsealRaw   = "https://github.com/Flowseal/zapret-discord-youtube/raw/refs/heads/main/bin"
	ExcludeURL    = "https://raw.githubusercontent.com/StressOzz/Zapret-Manager/refs/heads/main/zapret-hosts-user-exclude.txt"
	YoutubeStrURL = "https://raw.githubusercontent.com/StressOzz/Zapret-Manager/refs/heads/main/files/StrYoutube"
	GVideoStrURL  = "https://raw.githubusercontent.com/StressOzz/Zapret-Manager/refs/heads/main/files/StrGVideo"
	VStrURL       = "https://raw.githubusercontent.com/StressOzz/Zapret-Manager/refs/heads/main/files/StrV"
	DvStrURL      = "https://raw.githubusercontent.com/StressOzz/Zapret-Manager/refs/heads/main/files/StrDiscord"
	// Flowseal strategies now ship as an archive inside the original's repo (the
	// router's FLOWSEAL_ZIP / FLOWSEAL_ZIP_ALT); the Flowseal repo zip stays as
	// the fallback source (FlowsealZip).
	FlowsealZipMain = "https://github.com/StressOzz/Zapret-Manager/raw/refs/heads/main/files/Flowseal_str.zip"
	FlowsealZipAlt  = "https://raw.githubusercontent.com/StressOzz/Zapret-Manager/refs/heads/main/files/Flowseal_str.zip"
	RknURL          = "https://raw.githubusercontent.com/IndeecFOX/zapret4rocket/refs/heads/master/extra_strats/TCP/RKN/List.txt"
)

// Mu serialises every change of the strategy / ports (the router relies on one rpcd call at a time).
var Mu sync.Mutex

var (
	ErrNotInstalled = errors.New("Zapret не установлен")
	ErrNochange     = errors.New("включено «Не изменять стратегию» (#nochange) — панель её не меняет. Выключите этот переключатель в «Редактировать текущую стратегию», чтобы разрешить изменения")
	ErrLayout       = errors.New("блок стратегий записан не так, как его пишет панель, — изменение не применено")
)

func WinwsExe() string     { return filepath.Join(app.BinZapret, "winws.exe") }
func Installed() bool      { return app.Exists(WinwsExe()) || (app.Dev && app.Exists(bodyPath())) }
func bodyPath() string     { return app.P("state", "strategy.txt") }
func flowsealFile() string { return app.P("state", "flowseal_strategies.txt") }
func youtubeFile() string  { return app.P("state", "youtube_strategies.txt") }
func gvideoFile() string   { return app.P("state", "gvideo_strategies.txt") }
func vFile() string        { return app.P("state", "v_strategies.txt") }
func dvFile() string       { return app.P("state", "discord_strategies.txt") }
func ListPath(rel string) string {
	return filepath.Join(app.Base, filepath.FromSlash(rel))
}

// LoadBody returns the current strategy lines.
func LoadBody() []string { return Lines(app.ReadText(bodyPath())) }

func SaveBody(body []string) error { return app.WriteText(bodyPath(), Join(body)+"\n") }

// Guard refuses changes when the strategy carries #nochange.
func Guard() error {
	if Nochange(app.ReadText(bodyPath())) {
		return ErrNochange
	}
	return nil
}

// ---------------- ports (router: option NFQWS_PORTS_TCP / NFQWS_PORTS_UDP) ----------------

func splitPorts(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func portsAdd(cur, add string) string {
	have := map[string]bool{}
	list := splitPorts(cur)
	for _, p := range list {
		have[p] = true
	}
	for _, p := range splitPorts(add) {
		if !have[p] {
			list = append(list, p)
			have[p] = true
		}
	}
	return strings.Join(list, ",")
}

func portsRemove(cur, rm string) string {
	drop := map[string]bool{}
	for _, p := range splitPorts(rm) {
		drop[p] = true
	}
	var out []string
	for _, p := range splitPorts(cur) {
		if !drop[p] {
			out = append(out, p)
		}
	}
	return strings.Join(out, ",")
}

func AddPorts(tcp, udp string) {
	app.Update(func(s *app.Settings) {
		if tcp != "" {
			s.PortsTCP = portsAdd(s.PortsTCP, tcp)
		}
		if udp != "" {
			s.PortsUDP = portsAdd(s.PortsUDP, udp)
		}
	})
}

func RemovePorts(tcp, udp string) {
	app.Update(func(s *app.Settings) {
		if tcp != "" {
			s.PortsTCP = portsRemove(s.PortsTCP, tcp)
		}
		if udp != "" {
			s.PortsUDP = portsRemove(s.PortsUDP, udp)
		}
	})
}

// ---------------- winws process ----------------

var placeholderRx = regexp.MustCompile(`<HOSTLIST(_NOAUTO)?>`)

// MissingFilesError reports strategy file references that do not exist on
// disk. Setters reject such a strategy before saving it, and Restart refuses
// to launch winws with it — a missing fake/hostlist file otherwise kills
// winws instantly with an empty log (the Flowseal sferum case).
type MissingFilesError struct{ Files []string }

func (e *MissingFilesError) Error() string {
	return "Не хватает файлов для стратегии: " + strings.Join(e.Files, ", ") +
		" — движок не запущен. Помогает: скачать стратегии Flowseal на вкладке Zapret или переустановить Zapret"
}

// missingArgFiles returns the sorted base names of files referenced by args
// that do not exist. Validator boundary: only absolute paths under app.Base
// are checked — the buildArgs output carries Base-absolute paths exclusively
// from file references (FK/LS resolution and <HOSTLIST> substitution), so
// the boundary is both complete and free of false positives. Paths outside
// Base are never looked at and never block a start.
func missingArgFiles(args []string) []string {
	base := app.Base
	if !strings.HasSuffix(base, string(filepath.Separator)) {
		base += string(filepath.Separator)
	}
	seen := map[string]bool{}
	var missing []string
	for _, a := range args {
		i := strings.Index(a, "=")
		if i < 0 {
			continue
		}
		v := strings.TrimPrefix(a[i+1:], "@")
		if !filepath.IsAbs(v) || !strings.HasPrefix(v, base) {
			continue
		}
		if _, err := os.Stat(v); err != nil && !seen[v] {
			seen[v] = true
			missing = append(missing, filepath.Base(v))
		}
	}
	sort.Strings(missing)
	return missing
}

// validateArgs is the single gate both strategy application and engine start
// run candidates through.
func validateArgs(args []string) error {
	if m := missingArgFiles(args); len(m) > 0 {
		return &MissingFilesError{Files: m}
	}
	return nil
}

// BuildArgs turns settings + strategy into the winws command line.
func BuildArgs() ([]string, error) { return buildArgs(LoadBody()) }

func strategyArgs(body []string) []string {
	var bodyArgs []string
	for _, l := range body {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		for _, f := range splitStrategyArgs(t) {
			if placeholderRx.MatchString(f) {
				bodyArgs = append(bodyArgs, "--hostlist="+ListPath(UserList), "--hostlist-exclude="+ListPath(ExcludeList))
				continue
			}
			bodyArgs = append(bodyArgs, absPathArg(f))
		}
	}
	return bodyArgs
}

func buildArgs(body []string) ([]string, error) {
	if err := checkScope(); err != nil {
		return nil, err
	}
	s := app.S()
	var args []string
	if s.PortsTCP != "" {
		args = append(args, "--wf-tcp="+s.PortsTCP)
	}
	if s.PortsUDP != "" {
		args = append(args, "--wf-udp="+s.PortsUDP)
	}
	if len(args) == 0 {
		return nil, fmt.Errorf("не заданы порты TCP/UDP для перехвата")
	}
	if s.DisableIPv6 {
		args = append(args, "--wf-l3=ipv4")
	}
	ipsetArg, err := foreignIpsetArg()
	if err != nil {
		return nil, err
	}
	bodyArgs := strategyArgs(body)
	n := len(bodyArgs)
	// Traffic-mode scope (1.3.17): in the «Только VPN» / «Напрямую»
	// modes the strategy first shrinks to the «Через Zapret» bucket.
	if err := applyScope(&bodyArgs); err != nil {
		return nil, err
	}
	// The tunnel exclusion lands in EVERY section (1.3.17), so it is
	// inserted over the whole body stream, where section boundaries
	// (the --new tokens) are visible — per line they are not.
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
		return nil, fmt.Errorf("стратегия пуста — выберите стратегию")
	}
	return args, nil
}

// splitStrategyArgs tokenizes one strategy line, honoring double quotes so
// paths with spaces stay one argv entry (exec.Command needs no shell).
func splitStrategyArgs(s string) []string {
	var out []string
	var cur strings.Builder
	quoted := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
		case !quoted && (r == ' ' || r == '\t'):
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	flush()
	return out
}

func absPathArg(a string) string {
	i := strings.Index(a, "=")
	if i < 0 {
		return a
	}
	v := a[i+1:]
	at := ""
	if strings.HasPrefix(v, "@") {
		at, v = "@", v[1:]
	}
	if strings.HasPrefix(v, FK) || strings.HasPrefix(v, LS) {
		return a[:i+1] + at + ListPath(v)
	}
	return a
}

// Restart applies the configuration: (re)start winws if enabled, otherwise stop it.
func Restart() (retErr error) {
	routingPolicyStartMu.Lock()
	defer routingPolicyStartMu.Unlock()
	return restartLocked()
}

func restartLocked() error {
	if err := CheckSavedCompatibility(); err != nil {
		return errors.Join(err, stopBothChecked())
	}
	if app.S().DirectAll { // «Всё напрямую» (П11): settings stay, the process doesn't
		return stopRestartProcess(ProcName)
	}
	if !Installed() {
		return stopRestartProcess(ProcName)
	}
	SyncPorts() // router: _zp_sync inside zapret_restart — ports follow the strategy
	if !app.S().ZapretEnabled {
		return stopRestartProcess(ProcName)
	}
	if err := checkLaunchPolicy(); err != nil {
		stopErr := stopRestartProcess(ProcName)
		if errors.Is(err, errScopeEmpty) || errors.Is(err, errDirectTrafficMode) {
			return stopErr
		}
		stopOnPolicyFailure(err)
		return errors.Join(err, stopErr)
	}
	args, err := BuildArgs()
	if err != nil {
		stopErr := stopRestartProcess(ProcName)
		if errors.Is(err, errScopeEmpty) {
			// A scoped mode with no eligible destinations is a normal pause.
			return stopErr
		}
		stopOnPolicyFailure(err)
		return errors.Join(err, stopErr)
	}
	if err := validateArgs(args); err != nil {
		// Never keep the previous strategy after a failed apply.
		stopErr := stopRestartProcess(ProcName)
		app.Logf("winws не запущен: %v", err)
		return errors.Join(err, stopErr)
	}
	err = startRoutingProcess(guardedRoutingSpec(osx.ProcSpec{Name: ProcName, Exe: WinwsExe(), Args: args, Dir: app.BinZapret, Restart: true}, false))
	if err != nil {
		stopErr := stopRestartProcess(ProcName)
		stopOnPolicyFailure(err)
		return errors.Join(err, stopErr)
	}
	if err == nil {
		time.Sleep(700 * time.Millisecond)
		if st := osx.ProcStatus(ProcName); !st.Running && !app.Dev {
			err := crashErr("winws", "zapret", ProcName, WinwsExe())
			return errors.Join(err, stopRestartProcess(ProcName))
		}
	}
	return err
}

func SetEnabled(on bool) error {
	routingPolicyStartMu.Lock()
	defer routingPolicyStartMu.Unlock()
	if !on {
		app.Update(func(s *app.Settings) { s.ZapretEnabled = false })
		return osx.ProcStopChecked(ProcName)
	}
	s := app.S()
	if s.DirectAll {
		return app.ErrDirectAll
	}
	s.ZapretEnabled = true
	if err := savedCompatibility(s); err != nil {
		return err
	}
	if err := checkLaunchPolicy(); err != nil {
		stopOnPolicyFailure(err)
		return err
	}
	if !Installed() {
		return ErrNotInstalled
	}
	app.Update(func(s *app.Settings) { s.ZapretEnabled = true })
	return restartLocked()
}

// ---------------- status ----------------

type Status struct {
	Installed       bool          `json:"installed"`
	Running         bool          `json:"running"`
	Enabled         bool          `json:"enabled"`
	Version         string        `json:"version"`
	DefenderBlocked bool          `json:"defender_blocked"`
	Strategy        string        `json:"strategy"`
	Flowseal        string        `json:"flowseal"`
	YvOff           bool          `json:"yv_off"`
	DvOff           bool          `json:"dv_off"`
	QuicYT          bool          `json:"quic_yt"`
	Expert          bool          `json:"expert"`
	Rkn             bool          `json:"rkn"`
	RknOn           bool          `json:"rkn_on"`
	RknFits         bool          `json:"rkn_fits"`
	RknCount        int           `json:"rkn_count"`
	Wssize          bool          `json:"wssize"`
	Gv              string        `json:"gv"`        // googlevideo block in the body: "7" or ""
	GvWant          string        `json:"gv_want"`   // selected gVideo number (Settings), "" = off
	GvList          string        `json:"gv_list"`   // available gVideo numbers, space-separated
	Ipid            bool          `json:"ipid"`      // YouTube profile in the body carries --ip-id=zero
	IpidWant        string        `json:"ipid_want"` // standing ipid selection (Settings): "", "on" or "off"
	Nochange        bool          `json:"nochange"`
	PortsTCP        string        `json:"ports_tcp"`
	PortsUDP        string        `json:"ports_udp"`
	IPv6            bool          `json:"ipv6"`
	TsWarning       bool          `json:"ts_warning"`
	Proc            osx.ProcState `json:"proc"`
	Conflicts       []Conflict    `json:"conflicts"`
	Zapret2         bool          `json:"zapret2_installed"`
}

func GetStatus() Status {
	s := app.S()
	body := LoadBody()
	text := Join(body)
	st := Status{
		Installed: Installed(), Enabled: s.ZapretEnabled, Version: s.ZapretVersion,
		Strategy: Name(body), Flowseal: s.FlowsealName, YvOff: s.YvOff, DvOff: s.DvOff,
		QuicYT: hasLine(body, "--filter-udp=443"), Expert: s.Expert, Rkn: s.RknOn,
		RknOn: rknOn(body), Wssize: hasLine(body, wssLine), Nochange: Nochange(text),
		PortsTCP: s.PortsTCP, PortsUDP: s.PortsUDP, IPv6: !s.DisableIPv6,
		TsWarning: strings.Contains(text, "=ts"), Proc: osx.ProcStatus(ProcName),
		DefenderBlocked: DefenderBlocked(),
	}
	if n := gvideoCur(body); n > 0 {
		st.Gv = strconv.Itoa(n)
	}
	if s.GVideo > 0 {
		st.GvWant = strconv.Itoa(s.GVideo)
	}
	var ids []string
	for _, n := range GVideoIDs() {
		ids = append(ids, strconv.Itoa(n))
	}
	st.GvList = strings.Join(ids, " ")
	st.Ipid = ipidOn(body)
	st.IpidWant = s.Ipid
	st.Running = st.Proc.Running
	st.RknFits = st.RknOn || hasLine(body, exclHL)
	st.RknCount = countLines(ListPath(RknList))
	st.Conflicts = Conflicts()
	st.Zapret2 = app.Exists(filepath.Join(app.BinZapret2, "winws2.exe"))
	return st
}

// Conflict is another DPI tool that grabs WinDivert and breaks winws (Windows analogue of the
// TUI warning about byedpi / youtubeUnblock on the router).
type Conflict struct {
	Kind string `json:"kind"` // process | service
	Name string `json:"name"`
	PIDs []int  `json:"pids,omitempty"`
	Text string `json:"text"`
}

// foreignServices are services other zapret builds install (Flowseal service.bat, GoodbyeDPI).
var foreignServices = []string{"zapret", "zapret2", "winws", "GoodbyeDPI", "goodbyedpi"}

func Conflicts() []Conflict {
	var out []Conflict
	ps := osx.Processes()
	ours := map[int]bool{}
	for _, name := range []string{ProcName, Proc2Name} {
		if st := osx.ProcStatus(name); st.Running && st.PID > 0 {
			ours[st.PID] = true
		}
	}
	for _, exe := range []string{"winws.exe", "winws2.exe", "goodbyedpi.exe"} {
		var pids []int
		for _, pid := range ps[exe] {
			if !ours[pid] {
				pids = append(pids, pid)
			}
		}
		if len(pids) > 0 {
			t := "запущен сторонний " + exe + " (другая сборка zapret — Flowseal, zapret-win-bundle и т.п.)"
			if exe == "goodbyedpi.exe" {
				t = "запущен GoodbyeDPI — он конфликтует с winws"
			}
			out = append(out, Conflict{Kind: "process", Name: exe, PIDs: pids, Text: t})
		}
	}
	for _, svc := range foreignServices {
		if st := osx.ServiceState(svc); st == "running" {
			out = append(out, Conflict{Kind: "service", Name: svc, Text: "работает служба «" + svc + "» от другого zapret / GoodbyeDPI"})
		}
	}
	return out
}

// FixConflicts stops foreign zapret/GoodbyeDPI: services are stopped and set to manual start
// (disabled, not deleted — the user can turn them back on), processes are killed.
func FixConflicts() ([]string, error) {
	var done []string
	for _, c := range Conflicts() {
		switch c.Kind {
		case "service":
			if err := osx.ServiceDisable(c.Name); err != nil {
				return done, fmt.Errorf("не удалось остановить службу %s: %v", c.Name, err)
			}
			done = append(done, "служба «"+c.Name+"» остановлена и выключена из автозапуска")
		case "process":
			for _, pid := range c.PIDs {
				osx.KillPID(pid)
			}
			done = append(done, c.Name+" остановлен")
		}
	}
	time.Sleep(time.Second)
	osx.UnloadWinDivert()
	if left := Conflicts(); len(left) > 0 {
		return done, fmt.Errorf("остались: %s", left[0].Text)
	}
	if app.S().ZapretEnabled {
		if err := Restart(); err != nil {
			return done, err
		}
	}
	return done, nil
}

func countLines(p string) int {
	n := 0
	for _, l := range strings.Split(app.ReadText(p), "\n") {
		t := strings.TrimSpace(l)
		if t != "" && !strings.HasPrefix(t, "#") {
			n++
		}
	}
	return n
}

// ---------------- install / remove ----------------

// Install downloads the latest bol-van/zapret release and installs the Windows binaries
// (router: _do_install_zapret_core with remittor/zapret-openwrt packages).
func Install(j *app.Job) error {
	ctx := j.Ctx()
	j.Say("==> Определяем версию Zapret")
	tag := app.LatestTag(ctx, "bol-van/zapret")
	if tag == "" {
		j.Say("!! Не удалось определить версию, использую %s", DefaultTag)
		tag = DefaultTag
	}
	url := fmt.Sprintf("%s/bol-van/zapret/releases/download/%s/zapret-%s.zip", app.GHMain, tag, tag)
	zip := filepath.Join(app.TmpDir, "zapret.zip")
	j.Say("==> Скачиваем %s", url)
	if err := app.Download(ctx, url, zip, 5, j); err != nil {
		if defenderBlockedErr(err) {
			return defenderJobErr(j, "zapret", err)
		}
		return fmt.Errorf("не удалось скачать архив — проверьте соединение с GitHub или смените зеркало в «Системе»")
	}
	defer os.Remove(zip)
	if err := validateZapretZip(zip); err != nil {
		return err
	}

	if Installed() {
		j.Say("==> Останавливаем текущий Zapret")
	}
	osx.ProcStop(ProcName)
	osx.UnloadWinDivert()

	j.Say("==> Распаковываем winws и fake-файлы")
	n, err := app.Unzip(zip, app.Base, func(name string) string {
		parts := strings.SplitN(name, "/", 2)
		if len(parts) < 2 {
			return ""
		}
		rel := parts[1]
		switch {
		case strings.HasPrefix(rel, "binaries/windows-x86_64/"):
			return "bin/zapret/" + strings.TrimPrefix(rel, "binaries/windows-x86_64/")
		case strings.HasPrefix(rel, "files/fake/"):
			return rel
		}
		return ""
	})
	if err != nil {
		if defenderBlockedErr(err) {
			return defenderJobErr(j, "zapret", err)
		}
		return fmt.Errorf("ошибка распаковки: %v", err)
	}
	setDefenderFlag("zapret", false) // файлы на диске — блокировка установки позади
	if !app.Exists(WinwsExe()) && !app.Dev {
		return fmt.Errorf("в архиве нет winws.exe (распаковано файлов: %d)", n)
	}
	j.Say("   ✓ Файлов: %d", n)
	AddFlowFakes(ctx, j)

	j.Say("==> Готовим списки доменов")
	ensureLists(ctx, j)

	ver := strings.TrimPrefix(tag, "v")
	app.Update(func(s *app.Settings) { s.ZapretVersion = ver; s.ZapretEnabled = true })
	if len(LoadBody()) == 0 {
		j.Say("==> Стратегии ещё нет — применяем базовую v7")
		if err := SetV(7); err != nil {
			j.Say("!! %v", err)
		}
	}
	j.Say("==> Запускаем winws")
	if err := Restart(); err != nil {
		return err
	}
	j.Say("==> Готово, Zapret установлен (%s)", ver)
	return nil
}

// validateZapretZip reads every entry Install would extract (CRC check)
// and requires winws.exe, before the running process is stopped or any
// live file is overwritten: a truncated archive must not destroy a
// working install.
func validateZapretZip(path string) error {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer zr.Close()
	found := false
	for _, f := range zr.File {
		parts := strings.SplitN(f.Name, "/", 2)
		if len(parts) < 2 {
			continue
		}
		rel := parts[1]
		if !strings.HasPrefix(rel, "binaries/windows-x86_64/") && !strings.HasPrefix(rel, "files/fake/") {
			continue
		}
		if rel == "binaries/windows-x86_64/winws.exe" {
			found = true
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		_, err = io.Copy(io.Discard, rc)
		rc.Close()
		if err != nil {
			return err
		}
	}
	if !found {
		return fmt.Errorf("zapret archive has no winws.exe")
	}
	return nil
}

// flowFakePair is one Flowseal payload delivery: Src is the file name in the
// Flowseal repo's bin/ (the FlowsealRaw source), Dst is the name strategies
// reference on disk in FakeDir. The two differ for the router's aliases —
// downloading "4pda.bin" from the repo would 404, the repo file is
// tls_clienthello_4pda_to.bin.
type flowFakePair struct{ Src, Dst string }

// flowsealPayloadPairs is THE canonical Flowseal payload set, computed from
// the existing sources (no third hand-written list): identity pairs for
// flowFakes and for the fsRefreshFakes names, plus the rename pairs the
// router uses. fsRefreshFakes keeps its own meaning inside DownloadFlowseal
// (which archive files may be overwritten); it is not a delivery list.
func flowsealPayloadPairs() []flowFakePair {
	seen := map[flowFakePair]bool{}
	var out []flowFakePair
	add := func(src, dst string) {
		p := flowFakePair{src, dst}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, f := range flowFakes {
		add(f, f)
	}
	refresh := make([]string, 0, len(fsRefreshFakes))
	for f := range fsRefreshFakes {
		refresh = append(refresh, f)
	}
	sort.Strings(refresh)
	for _, f := range refresh {
		add(f, f)
	}
	add("tls_clienthello_4pda_to.bin", "4pda.bin")
	add("tls_clienthello_max_ru.bin", "tls_clienthello_www_onetrust_com.bin")
	add("tls_clienthello_max_ru.bin", "tls_clienthello_max_ru.bin")
	add("tls_clienthello_4pda_to.bin", "tls_clienthello_4pda_to.bin")
	return out
}

// flowsealPayloadDst is the on-disk view of the pair set: the names the
// completeness test checks strategy references against.
func flowsealPayloadDst() map[string]bool {
	out := map[string]bool{}
	for _, p := range flowsealPayloadPairs() {
		out[p.Dst] = true
	}
	return out
}

// flowsealDeliverable reports whether name is a FakeDir payload this program
// itself can put on disk: the bol-van core supply (stun.bin and the google
// payloads — data.go references them as FK, the core install delivers them)
// or the Flowseal delivery set, MINUS the refresh-only names: an
// fsRefreshFakes name (e.g. tls_clienthello_www_sferum_ru.bin — the live bug)
// only lands on disk through an archive refresh, so on per-file installs
// nothing delivers it — exactly the gap the setter gate exists to catch.
func flowsealDeliverable(name string) bool {
	if fsRefreshFakes[name] {
		return false
	}
	switch name {
	case "stun.bin", "tls_clienthello_www_google_com.bin", "quic_initial_www_google_com.bin":
		return true
	}
	return flowsealPayloadDst()[name]
}

// AddFlowFakes fetches the extra fake payloads Flowseal strategies reference (do_add_fake_flow),
// plus the aliases the router uses (4pda.bin, tls_clienthello_www_onetrust_com.bin).
func AddFlowFakes(ctx context.Context, j *app.Job) {
	said := false
	for _, it := range flowsealPayloadPairs() {
		dst := filepath.Join(app.FakeDir, it.Dst)
		if app.Exists(dst) {
			continue
		}
		if !said && j != nil {
			j.Say("==> Скачиваем дополнительные fake-файлы")
			said = true
		}
		if err := app.Download(ctx, FlowsealRaw+"/"+it.Src, dst, 2, nil); err != nil && j != nil {
			j.Say("!! Не удалось загрузить файл %s", it.Src)
		}
	}
}

func ensureLists(ctx context.Context, j *app.Job) {
	_ = os.MkdirAll(app.ListsDir, 0o755)
	if !app.Exists(ListPath(UserList)) {
		_ = app.WriteText(ListPath(UserList), "")
	}
	if err := RefreshExclude(ctx); err != nil && j != nil {
		j.Say("!! Список исключений не скачался — оставлен прежний")
	}
	if !app.Exists(ListPath(ExcludeList)) {
		_ = app.WriteText(ListPath(ExcludeList), "")
	}
	AddGPDomains()
}

// Remove uninstalls Zapret completely (do_remove_zapret).
func Remove(j *app.Job) error {
	j.Say("==> Останавливаем Zapret")
	osx.ProcStop(ProcName)
	osx.UnloadWinDivert()
	j.Say("   ✓ winws остановлен, драйвер WinDivert выгружен")
	j.Say("==> Удаляем файлы, стратегии и списки")
	app.Remove(app.BinZapret, app.FakeDir, app.ListsDir, bodyPath(), flowsealFile(), youtubeFile(), gvideoFile(), vFile(), dvFile(), TestDir())
	app.Update(func(s *app.Settings) {
		s.ZapretEnabled, s.ZapretVersion, s.FlowsealName = false, "", ""
		s.YvOff, s.DvOff, s.RknOn, s.XtremeBackup = false, false, false, nil
		s.PortsTCP, s.PortsUDP = "80,443", "443"
		s.AutobestTime, s.ExclAuto = "", "off"
	})
	_ = os.MkdirAll(app.BinZapret, 0o755)
	_ = os.MkdirAll(app.FakeDir, 0o755)
	_ = os.MkdirAll(app.ListsDir, 0o755)
	j.Say("==> Готово, Zapret удалён полностью")
	return nil
}

// ---------------- lists helpers ----------------

// AddGPDomains merges Google Play / YouTube hosts into the google hostlist (_add_gp_domains).
func AddGPDomains() {
	p := ListPath(GoogleList)
	cur := app.ReadText(p)
	if Nochange(cur) {
		return
	}
	set := map[string]bool{}
	var out []string
	add := func(d string) {
		d = strings.TrimSpace(d)
		if d != "" && !set[d] {
			set[d] = true
			out = append(out, d)
		}
	}
	if strings.TrimSpace(cur) == "" {
		for _, d := range googleDefaults {
			add(d)
		}
	}
	for _, l := range strings.Split(cur, "\n") {
		add(l)
	}
	for _, d := range gpDomains {
		add(d)
	}
	sortStrings(out)
	_ = app.WriteText(p, strings.Join(out, "\n")+"\n")
}

// RefreshExclude re-downloads the exclusion list unless it is protected with #nochange.
func RefreshExclude(ctx context.Context) error {
	p := ListPath(ExcludeList)
	if Nochange(app.ReadText(p)) {
		return nil
	}
	t, err := app.FetchText(ctx, ExcludeURL, 25*time.Second)
	if err != nil || strings.TrimSpace(t) == "" {
		return fmt.Errorf("не скачался")
	}
	return app.WriteText(p, t)
}

func sortStrings(a []string) {
	for i := 1; i < len(a); i++ {
		for k := i; k > 0 && a[k] < a[k-1]; k-- {
			a[k], a[k-1] = a[k-1], a[k]
		}
	}
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }
