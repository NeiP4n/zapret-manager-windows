package awg

import (
	"context"
	"fmt"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

// WARP autofix (router: awgfix, _awf_*): a watched WARP tunnel that stops
// handshaking is repaired on an interval — a new entry point is probed, from
// the 3rd attempt with fresh keys; after 4 attempts the tunnel is left alone
// until «Попробовать снова». State lives in state\awgfix.* like the router's
// $ZM_STATE_DIR files: mode, skip (per-tunnel off), state (since/tries/last),
// log (journal, last 20 lines).

const (
	fixMaxTries = 4 // AWF_TRIES
	fixKeysFrom = 3 // attempts 1–2 keep the keys, 3+ re-register
	fixAliveSec = 300
	fixLogKeep  = 20
	fixLogShow  = 5
)

func fixModePath() string  { return app.P("state", "awgfix.mode") }
func fixSkipPath() string  { return app.P("state", "awgfix.skip") }
func fixStatePath() string { return app.P("state", "awgfix.state") }
func fixLogPath() string   { return app.P("state", "awgfix.log") }
func fixLastPath() string  { return app.P("state", "awgfix.last") }
func fixNoNetPath() string { return app.P("state", "awgfix.nonet") }

// FixMode is the check interval: "off", "5", "15" or "30" minutes. The
// router's legacy 60/180 values fold into 30, like _awf_min.
func FixMode() string {
	switch strings.TrimSpace(app.ReadText(fixModePath())) {
	case "5":
		return "5"
	case "15":
		return "15"
	case "30", "60", "180":
		return "30"
	}
	return "off"
}

func fixMinutes() (int, bool) {
	m := FixMode()
	if m == "off" {
		return 0, false
	}
	n, _ := strconv.Atoi(m)
	return n, n > 0
}

// FixSetMode switches the autofix interval (router: _awf_set). Enabling kicks
// a check right away, like the router does.
func FixSetMode(mode string) error {
	switch mode {
	case "off":
		app.Remove(fixModePath(), fixStatePath(), fixLastPath(), fixNoNetPath())
	case "5", "15", "30":
		if err := app.WriteText(fixModePath(), mode+"\n"); err != nil {
			return err
		}
		go FixTick(context.Background())
	default:
		return fmt.Errorf("неверный интервал")
	}
	return nil
}

// ---------------- skip list (per-tunnel toggle) ----------------

func fixSkipList() []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(app.ReadText(fixSkipPath()), "\r", ""), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func fixSkipped(name string) bool {
	for _, n := range fixSkipList() {
		if n == name {
			return true
		}
	}
	return false
}

// FixSetSkip turns the autofix of one WARP tunnel off or back on (router:
// _awf_skip). Turning it off also forgets the tunnel's failure state.
func FixSetSkip(name string, off bool) error {
	watched := false
	for _, n := range fixWatched() {
		if n == name {
			watched = true
		}
	}
	if !watched {
		return fmt.Errorf("нет такого туннеля WARP")
	}
	var out []string
	for _, n := range fixSkipList() {
		if n != name {
			out = append(out, n)
		}
	}
	if off {
		out = append(out, name)
		fixClear(name)
	}
	if len(out) == 0 {
		app.Remove(fixSkipPath())
	} else if err := app.WriteText(fixSkipPath(), strings.Join(out, "\n")+"\n"); err != nil {
		return err
	}
	return nil
}

// ---------------- failure state ----------------

type fixEntry struct {
	Name  string
	Since int64
	Tries int
	Last  int64
	Why   string
}

func fixAll() []fixEntry {
	var out []fixEntry
	for _, l := range strings.Split(strings.ReplaceAll(app.ReadText(fixStatePath()), "\r", ""), "\n") {
		f := strings.Fields(l)
		if len(f) == 0 {
			continue
		}
		e := fixEntry{Name: f[0], Why: "dead"}
		if len(f) > 1 {
			e.Since, _ = strconv.ParseInt(f[1], 10, 64)
		}
		if len(f) > 2 {
			e.Tries, _ = strconv.Atoi(f[2])
		}
		if len(f) > 3 {
			e.Last, _ = strconv.ParseInt(f[3], 10, 64)
		}
		if len(f) > 4 {
			e.Why = f[4]
		}
		out = append(out, e)
	}
	return out
}

func fixGet(name string) (fixEntry, bool) {
	for _, e := range fixAll() {
		if e.Name == name {
			return e, true
		}
	}
	return fixEntry{}, false
}

func fixPut(e fixEntry) {
	var lines []string
	for _, x := range fixAll() {
		if x.Name != e.Name {
			lines = append(lines, fixLine(x))
		}
	}
	lines = append(lines, fixLine(e))
	_ = app.WriteText(fixStatePath(), strings.Join(lines, "\n")+"\n")
}

func fixLine(e fixEntry) string {
	why := e.Why
	if why == "" {
		why = "dead"
	}
	return fmt.Sprintf("%s %d %d %d %s", e.Name, e.Since, e.Tries, e.Last, why)
}

func fixClear(name string) {
	var lines []string
	for _, x := range fixAll() {
		if x.Name != name {
			lines = append(lines, fixLine(x))
		}
	}
	if len(lines) == 0 {
		app.Remove(fixStatePath())
	} else {
		_ = app.WriteText(fixStatePath(), strings.Join(lines, "\n")+"\n")
	}
}

// FixReset zeroes the attempt counters (router: fix_reset) so tunnels whose
// attempts ran out are tried again, and kicks a check.
func FixReset() {
	for _, e := range fixAll() {
		e.Tries, e.Last = 0, 0
		fixPut(e)
	}
	fixSay("попытки сброшены вручную")
	go FixTick(context.Background())
}

// ---------------- journal ----------------

type FixLogEntry struct {
	T    int64  `json:"t"`
	Text string `json:"text"`
}

func fixLogAll() []FixLogEntry {
	var out []FixLogEntry
	for _, l := range strings.Split(strings.ReplaceAll(app.ReadText(fixLogPath()), "\r", ""), "\n") {
		ts, text, ok := strings.Cut(l, "|")
		if !ok {
			continue
		}
		n, _ := strconv.ParseInt(ts, 10, 64)
		out = append(out, FixLogEntry{T: n, Text: text})
	}
	return out
}

func fixSay(format string, a ...any) {
	text := fmt.Sprintf(format, a...)
	lines := fixLogAll()
	lines = append(lines, FixLogEntry{T: time.Now().Unix(), Text: text})
	if len(lines) > fixLogKeep {
		lines = lines[len(lines)-fixLogKeep:]
	}
	var b strings.Builder
	for _, e := range lines {
		fmt.Fprintf(&b, "%d|%s\n", e.T, strings.ReplaceAll(e.Text, "\n", " "))
	}
	_ = app.WriteText(fixLogPath(), b.String())
	app.Logf("Автопочинка WARP: %s", text)
}

// ---------------- watching ----------------

// isWarpConf reports whether a tunnel config belongs to Cloudflare WARP: the
// panel's own «warp» tunnel or any config whose peer is the WARP server key
// (the router identifies WARP interfaces by AWG_WARP_PEER the same way).
func isWarpConf(name, conf string) bool {
	return name == WarpName || field(conf, "PublicKey") == WarpPeer
}

func fixWatched() []string {
	files, _ := os.ReadDir(Dir())
	var out []string
	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".conf") {
			continue
		}
		name := strings.TrimSuffix(f.Name(), ".conf")
		if isWarpConf(name, app.ReadText(confPath(name))) {
			out = append(out, name)
		}
	}
	return out
}

// fixAlive mirrors _awf_alive without the through-tunnel ping (Windows cannot
// bind a probe to one tunnel): the tunnel is up and its latest handshake is
// fresh.
func fixAlive(t Tunnel, now time.Time) bool {
	return t.Running && t.Handshake > 0 && now.Unix()-t.Handshake < fixAliveSec
}

// fixDue is the per-tunnel repair gate from _awf_tick: attempts left, the
// outage and the previous attempt both older than the interval.
func fixDue(e fixEntry, now time.Time, limMin int) bool {
	if e.Tries >= fixMaxTries {
		return false
	}
	lim := int64(limMin) * 60
	if now.Unix()-e.Since < lim {
		return false
	}
	if e.Last > 0 && now.Unix()-e.Last < lim {
		return false
	}
	return true
}

var fixTickBusy atomic.Bool

// FixTick is the scheduler entry (router: cron fix_tick every 5 minutes; here
// the core scheduler calls it every minute and the interval gates the work).
func FixTick(ctx context.Context) {
	if !fixTickBusy.CompareAndSwap(false, true) {
		return
	}
	defer fixTickBusy.Store(false)
	lim, ok := fixMinutes()
	if !ok {
		return
	}
	_ = app.WriteText(fixLastPath(), strconv.FormatInt(time.Now().Unix(), 10))
	if !ClientInstalled() {
		return
	}
	if _, busy := app.BusyJob(); busy {
		return // a panel operation is running — do not fight over the tunnels
	}
	now := time.Now()
	tuns := map[string]Tunnel{}
	for _, t := range Tunnels() {
		tuns[t.Name] = t
	}
	var pick string
	any, allDead := false, true
	for _, name := range fixWatched() {
		if fixSkipped(name) {
			continue
		}
		t, ok := tuns[name]
		if !ok || !t.Running {
			fixClear(name) // tunnel off or gone — nothing to repair
			continue
		}
		any = true
		if fixAlive(t, now) {
			allDead = false
			if _, has := fixGet(name); has {
				fixClear(name)
				fixSay("%s снова работает", name)
			}
			continue
		}
		e, has := fixGet(name)
		if !has {
			e = fixEntry{Name: name, Why: "dead", Since: now.Unix()}
			// a handshake that died a while ago means the outage is older
			// than «now» (router: since = now - handshake age)
			if age := now.Unix() - t.Handshake; t.Handshake > 0 && age >= fixAliveSec && age < 86400 {
				e.Since = now.Unix() - age
			}
			fixPut(e)
		}
		if pick == "" && fixDue(e, now, lim) {
			pick = name
		}
	}
	if pick == "" || !any {
		return
	}
	if allDead && !fixNetOK(ctx) {
		if !app.Exists(fixNoNetPath()) {
			app.Touch(fixNoNetPath())
			fixSay("нет интернета у компьютера — починка отложена")
		}
		return
	}
	app.Remove(fixNoNetPath())
	e, _ := fixGet(pick)
	prev := e
	e.Tries++
	e.Last = now.Unix()
	fixPut(e)
	if _, err := app.StartGroupedJobContext(ctx, MutationJob, "Автопочинка WARP", func(j *app.Job) error { return fixOne(j, pick) }); err != nil {
		fixPut(prev) // could not start — do not burn the attempt
	}
}

// fixNetOK is the router's «the box itself has internet» gate: a direct TCP
// dial outside any tunnel state.
func fixNetOK(ctx context.Context) bool {
	d := net.Dialer{Timeout: 3 * time.Second}
	for _, addr := range []string{"1.1.1.1:443", "8.8.8.8:443"} {
		c, err := d.DialContext(ctx, "tcp", addr)
		if err == nil {
			c.Close()
			return true
		}
	}
	return false
}

// ---------------- the repair itself ----------------

var fixRunning atomic.Value // string: tunnel being repaired now

func setConfField(conf, key, val string) string {
	rx := regexp.MustCompile(`(?mi)^\s*` + regexp.QuoteMeta(key) + `\s*=.*$`)
	if rx.MatchString(conf) {
		return rx.ReplaceAllString(conf, key+" = "+val)
	}
	if i := strings.Index(conf, "[Peer]"); i >= 0 {
		j := strings.Index(conf[i:], "\n")
		if j >= 0 {
			return conf[:i+j+1] + key + " = " + val + "\n" + conf[i+j+1:]
		}
	}
	return strings.TrimRight(conf, "\n") + "\n" + key + " = " + val + "\n"
}

func applyKeys(conf string, k *Keys) string {
	addr := k.V4
	if k.V6 != "" {
		addr += ", " + k.V6
	}
	conf = setConfField(conf, "PrivateKey", k.Priv)
	conf = setConfField(conf, "Address", addr)
	conf = setConfField(conf, "PublicKey", k.Peer)
	return conf
}

// fixOne repairs one tunnel (router: do_awg_fix): optionally fresh keys (from
// the 3rd attempt), then every entry point is probed with a real tunnel start
// and a handshake wait; if none works, the previous config is restored.
func fixOne(j *app.Job, name string) error {
	defer lockTunnel(name)()
	wasRunning := osx.ServiceState(serviceName(name)) == "running"
	fixRunning.Store(name)
	defer fixRunning.Store("")
	e, _ := fixGet(name)
	tries := e.Tries
	keys := tries >= fixKeysFrom
	mins := 0
	if e.Since > 0 {
		mins = int((time.Now().Unix() - e.Since) / 60)
	}
	what := "подбираем точку входа"
	if keys {
		what = "получаем новые ключи и подбираем точку входа"
	}
	j.Say("==> Автопочинка: %s не работает %d мин — %s (попытка %d из %d)", name, mins, what, tries, fixMaxTries)
	fixSay("%s не работает %d мин — %s (попытка %d из %d)", name, mins, what, tries, fixMaxTries)

	old := app.ReadText(confPath(name))
	if old == "" {
		return fmt.Errorf("конфигурация туннеля %s не найдена", name)
	}
	base := old
	keysOK := false
	if keys {
		j.Say("==> Получаем новые ключи WARP")
		if nk, err := Register(j.Ctx(), j.Say); err != nil {
			j.Say("   !! новые ключи получить не удалось: %v", err)
			fixSay("%s: новые ключи получить не удалось (%v) — продолжаем со старыми ключами", name, err)
		} else {
			base = applyKeys(old, nk)
			keysOK = true
			j.Say("   ✓ новые ключи получены")
		}
	}
	cur := field(old, "Endpoint")
	var eps []string
	for _, ep := range Endpoints {
		if ep != cur {
			eps = append(eps, ep)
		}
	}
	if cur != "" {
		eps = append(eps, cur) // the current one is retried last
	}
	for _, ep := range eps {
		if j.Stopped() {
			break
		}
		j.Say("==> Пробуем точку входа %s", ep)
		if err := saveConfLocked(name, setConfField(base, "Endpoint", ep)); err != nil {
			j.Say("   !! %v", err)
			continue
		}
		start := time.Now()
		ok := false
		for i := 0; i < 30 && !j.Stopped(); i++ {
			time.Sleep(2 * time.Second)
			if hs := handshake(name); hs > 0 && hs >= start.Unix()-2 {
				ok = true
				break
			}
		}
		if ok {
			fixClear(name)
			msg := fmt.Sprintf("%s не работал %d мин — подобрана точка %s", name, mins, ep)
			if keysOK {
				msg += ", новые ключи"
			}
			fixSay("%s", msg)
			j.Say("==> ✓ %s", msg)
			return nil
		}
		j.Say("   нет рукопожатия")
	}
	if err := saveConfLocked(name, old); err != nil {
		j.Say("   !! откат конфига не удался: %v", err)
	} else if wasRunning && !j.Stopped() && osx.ServiceState(serviceName(name)) != "running" {
		// saveConfLocked only restarts a running service; if the
		// probe left it stopped, restore means starting it again.
		_ = startLocked(name)
	}
	lim, _ := fixMinutes()
	if tries >= fixMaxTries {
		fixSay("%s: %d попытки не помогли — автопочинка для него остановлена до «Попробовать снова»", name, fixMaxTries)
	} else {
		fixSay("%s: новая настройка не заработала — вернули прежнюю, повторим через %d мин", name, lim)
	}
	return fmt.Errorf("автопочинка %s: рабочая точка входа не нашлась — возвращена прежняя настройка", name)
}

// ---------------- status for the panel ----------------

type FixDead struct {
	Name  string `json:"name"`
	Since int64  `json:"since"`
	Tries int    `json:"tries"`
	Last  int64  `json:"last"`
	Why   string `json:"why"`
}

type FixInfo struct {
	Mode      string        `json:"mode"`
	Max       int           `json:"max"`
	LastCheck int64         `json:"last_check"`
	Fixing    string        `json:"fixing"`
	Skip      []string      `json:"skip"`
	Dead      []FixDead     `json:"dead"`
	Log       []FixLogEntry `json:"log"`
}

func FixStatus() FixInfo {
	st := FixInfo{Mode: FixMode(), Max: fixMaxTries, Skip: fixSkipList(), Dead: []FixDead{}, Log: []FixLogEntry{}}
	if st.Skip == nil {
		st.Skip = []string{}
	}
	if v := strings.TrimSpace(app.ReadText(fixLastPath())); v != "" {
		st.LastCheck, _ = strconv.ParseInt(v, 10, 64)
	}
	if v, ok := fixRunning.Load().(string); ok {
		st.Fixing = v
	}
	for _, e := range fixAll() {
		st.Dead = append(st.Dead, FixDead{Name: e.Name, Since: e.Since, Tries: e.Tries, Last: e.Last, Why: e.Why})
	}
	log := fixLogAll()
	if len(log) > fixLogShow {
		log = log[len(log)-fixLogShow:]
	}
	st.Log = append(st.Log, log...)
	return st
}
