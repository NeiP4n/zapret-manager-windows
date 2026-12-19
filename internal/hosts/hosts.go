// Package hosts manages %SystemRoot%\System32\drivers\etc\hosts — the router panel's /etc/hosts
// presets (Instagram, AI services, Telegram Web…), GeoHide replacement, reset and raw editing.
package hosts

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

var Order = strings.Fields("nalog ntc instagram librusec ai twitch telegram spotify spotifyext rutor rutracker scell githubraw github tapeop finland")

var Titles = map[string]string{
	"nalog": "Налог (ЛК ФЛ, НПД)", "ntc": "ntc.party", "instagram": "Instagram и Facebook", "librusec": "lib.rus.ec",
	"ai": "ИИ-сервисы (ChatGPT, Gemini, Claude, Grok…)", "twitch": "Twitch", "telegram": "Telegram Web",
	"spotify": "Spotify", "spotifyext": "Spotify (расширенный)", "rutor": "rutor", "rutracker": "Rutracker",
	"scell": "Supercell (Brawl Stars, Clash…)", "githubraw": "githubusercontent.com", "github": "github.com",
	"tapeop": "tapeop.dev", "finland": "Discord Finland (голос)",
}

func Path() string {
	if runtime.GOOS == "windows" && os.Getenv("ZM_BASE") == "" {
		root := os.Getenv("SystemRoot")
		if root == "" {
			root = `C:\Windows`
		}
		return filepath.Join(root, "System32", "drivers", "etc", "hosts")
	}
	return app.P("dev-hosts")
}

const defaultHosts = `# Copyright (c) 1993-2009 Microsoft Corp.
#
# This is a sample HOSTS file used by Microsoft TCP/IP for Windows.
#
# localhost name resolution is handled within DNS itself.
#	127.0.0.1       localhost
#	::1             localhost
`

// blockLines returns the preset expanded to one "IP host" entry per line (Windows ignores
// names beyond the ninth on a single hosts line).
func blockLines(id string) ([]string, error) {
	var src []string
	if id == "finland" {
		src = append(src, "#Discord Finland")
		for i := 10000; i <= 10199; i++ {
			src = append(src, fmt.Sprintf("104.25.158.178 finland%d.discord.media", i))
		}
	} else {
		b, ok := blocks[id]
		if !ok {
			return nil, fmt.Errorf("неизвестный блок")
		}
		src = b
	}
	var out []string
	for _, l := range src {
		if strings.HasPrefix(l, "#") {
			out = append(out, l)
			continue
		}
		f := strings.Fields(l)
		for _, h := range f[1:] {
			out = append(out, f[0]+" "+h)
		}
	}
	return out, nil
}

func norm(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\r", "")), " ")
}

func readLines() []string {
	return strings.Split(strings.ReplaceAll(app.ReadText(Path()), "\r", ""), "\n")
}

func write(lines []string) error {
	text := strings.Join(lines, "\r\n")
	if !strings.HasSuffix(text, "\r\n") {
		text += "\r\n"
	}
	p := Path()
	if err := app.CopyFile(p, app.P("state", "hosts.bak")); err != nil {
		app.Logf("hosts: backup before write failed: %v", err)
	}
	// Atomic replace: a crash mid-write must not truncate hosts.
	if err := app.WriteFileAtomic(p, []byte(text)); err != nil {
		return fmt.Errorf("не удалось записать hosts (%v) — возможно, файл заблокирован антивирусом", err)
	}
	osx.FlushDNS()
	return nil
}

func blockEnabled(id string, have map[string]bool) bool {
	ls, err := blockLines(id)
	if err != nil {
		return false
	}
	total, found := 0, 0
	seen := map[string]bool{}
	for _, l := range ls {
		k := norm(l)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		total++
		if have[k] {
			found++
		}
	}
	return total > 0 && found == total
}

type Item struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Enabled bool   `json:"enabled"`
	Count   int    `json:"count"`
}

type StatusInfo struct {
	FileState string `json:"file_state"`
	Path      string `json:"path"`
	GeoHide   string `json:"geohide"`
	Auto      string `json:"auto"`
	AutoLast  int64  `json:"auto_last"`
	AutoErr   string `json:"auto_err"`
	Items     []Item `json:"items"`
	Lines     int    `json:"lines"`
	Size      int64  `json:"size"`
}

func Status() StatusInfo {
	st := StatusInfo{Path: Path(), FileState: "ok"}
	data, err := os.ReadFile(st.Path)
	if err != nil {
		data = nil
		st.FileState = "unreadable"
		if os.IsNotExist(err) {
			st.FileState = "missing"
		}
	}
	text := string(data)
	st.Size = int64(len(data))
	st.Lines = strings.Count(text, "\n")
	if text != "" && !strings.HasSuffix(text, "\n") {
		st.Lines++
	}
	have := map[string]bool{}
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		have[norm(l)] = true
	}
	st.GeoHide = srcOf(text)
	if as, ok := autoGet(); ok {
		st.Auto, st.AutoLast, st.AutoErr = as.Src, as.Last, as.Err
	}
	for _, id := range Order {
		ls, _ := blockLines(id)
		n := 0
		for _, l := range ls {
			if !strings.HasPrefix(l, "#") {
				n++
			}
		}
		st.Items = append(st.Items, Item{ID: id, Title: Titles[id], Enabled: blockEnabled(id, have), Count: n})
	}
	return st
}

// Toggle adds or removes a preset block (hosts_toggle).
func Toggle(id string) (bool, error) {
	mu.Lock()
	defer mu.Unlock()
	ls, err := blockLines(id)
	if err != nil {
		return false, err
	}
	cur := readLines()
	have := map[string]bool{}
	for _, l := range cur {
		have[norm(l)] = true
	}
	if blockEnabled(id, have) {
		drop := map[string]bool{}
		for _, l := range ls {
			drop[norm(l)] = true
		}
		// Lines shared with another enabled block stay: blocks
		// overlap (spotify/spotifyext, ai/spotify).
		for _, other := range enabledIDs(cur) {
			if other == id {
				continue
			}
			ols, err := blockLines(other)
			if err != nil {
				continue
			}
			for _, l := range ols {
				delete(drop, norm(l))
			}
		}
		var out []string
		for _, l := range cur {
			if !drop[norm(l)] {
				out = append(out, l)
			}
		}
		return false, write(trimTail(out))
	}
	out := trimTail(cur)
	for _, l := range ls {
		if !have[norm(l)] {
			out = append(out, l)
			have[norm(l)] = true
		}
	}
	return true, write(out)
}

// AddBlocks enables several presets at once (full install adds the router's default set).
func AddBlocks(ids []string) error {
	mu.Lock()
	defer mu.Unlock()
	cur := trimTail(readLines())
	have := map[string]bool{}
	for _, l := range cur {
		have[norm(l)] = true
	}
	for _, id := range ids {
		ls, err := blockLines(id)
		if err != nil {
			continue
		}
		for _, l := range ls {
			if !have[norm(l)] {
				cur = append(cur, l)
				have[norm(l)] = true
			}
		}
	}
	return write(cur)
}

func trimTail(ls []string) []string {
	for len(ls) > 0 && strings.TrimSpace(ls[len(ls)-1]) == "" {
		ls = ls[:len(ls)-1]
	}
	return ls
}

// ---- downloaded lists (GeoHide EU/US, dns.malw.link) and their daily auto-update ----
// Mirrors the router's hosts_replace_geohide / hosts_auto / hosts_auto_tick: a replace
// keeps the enabled preset blocks on top of the list; the daily auto-update also
// carries the user's own editor lines over to the fresh list.

var listURLs = map[string]string{
	"eu":   "https://raw.githubusercontent.com/Internet-Helper/GeoHideDNS/refs/heads/main/hosts/eu/hosts",
	"us":   "https://raw.githubusercontent.com/Internet-Helper/GeoHideDNS/refs/heads/main/hosts/us/hosts",
	"malw": "https://raw.githubusercontent.com/ImMALWARE/dns.malw.link/refs/heads/master/hosts",
}

func srcName(src string) string {
	switch src {
	case "eu":
		return "GeoHide EU"
	case "us":
		return "GeoHide US"
	case "malw":
		return "dns.malw.link"
	}
	return src
}

// srcOf detects which downloaded list a hosts text currently is (router: _hosts_src).
func srcOf(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r", ""), "\n")
	geo := false
	for _, l := range lines {
		if strings.HasPrefix(l, "### dns.malw.link: hosts file") {
			return "malw"
		}
		if strings.HasPrefix(l, "### geohide.ru: hosts file") {
			geo = true
		}
	}
	if !geo {
		return ""
	}
	for _, l := range lines {
		switch {
		case strings.Contains(l, "# Регион серверов: US"):
			return "us"
		case strings.Contains(l, "# Регион серверов: EU"):
			return "eu"
		case strings.Contains(l, "# Регион серверов: RU"):
			return "ru"
		}
	}
	return "unknown"
}

// validateList mirrors the router's sanity check: a real hosts list has at least
// 20 "IP hostname" lines; anything else is a broken download, not a list.
func validateList(text string) error {
	n := 0
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		f := strings.Fields(l)
		if len(f) >= 2 && net.ParseIP(f[0]) != nil {
			n++
		}
	}
	if n < 20 {
		return fmt.Errorf("скачался не файл hosts — попробуйте ещё раз позже")
	}
	return nil
}

func fetchList(ctx context.Context, region string) (string, error) {
	u, ok := listURLs[region]
	if !ok {
		return "", fmt.Errorf("неизвестный регион")
	}
	t, err := app.FetchText(ctx, u, 40*time.Second)
	if err != nil || strings.TrimSpace(t) == "" {
		if region == "malw" {
			return "", fmt.Errorf("не удалось скачать hosts dns.malw.link")
		}
		return "", fmt.Errorf("не удалось скачать GeoHide hosts")
	}
	if err := validateList(t); err != nil {
		return "", err
	}
	return t, nil
}

func basePath() string { return app.P("state", "hosts.base") }
func autoPath() string { return app.P("state", "hosts.auto") }

func readBase() (string, bool) {
	if !app.Exists(basePath()) {
		return "", false
	}
	return app.ReadText(basePath()), true
}

func baseSrc() string {
	t, ok := readBase()
	if !ok {
		return ""
	}
	return srcOf(t)
}

// autoState is the hosts.auto file: which list refreshes daily, when it last
// succeeded, the last error and the fixed minute of the ~04:MM run.
type autoState struct {
	Src  string
	Last int64
	Err  string
	Min  int
}

func autoGet() (autoState, bool) {
	var st autoState
	t := app.ReadText(autoPath())
	if t == "" {
		return st, false
	}
	for _, l := range strings.Split(strings.ReplaceAll(t, "\r", ""), "\n") {
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		switch k {
		case "src":
			st.Src = v
		case "last":
			st.Last, _ = strconv.ParseInt(v, 10, 64)
		case "err":
			st.Err = v
		case "min":
			st.Min, _ = strconv.Atoi(v)
		}
	}
	if st.Src == "" {
		return st, false
	}
	return st, true
}

func autoPut(st autoState) {
	errText := strings.ReplaceAll(st.Err, "\n", " ")
	if len(errText) > 200 {
		errText = errText[:200]
	}
	_ = app.WriteText(autoPath(), fmt.Sprintf("src=%s\nlast=%d\nerr=%s\nmin=%d\n", st.Src, st.Last, errText, st.Min))
}

func autoClear() { _ = os.Remove(autoPath()) }

func enabledIDs(lines []string) []string {
	have := map[string]bool{}
	for _, l := range lines {
		have[norm(l)] = true
	}
	var out []string
	for _, id := range Order {
		if blockEnabled(id, have) {
			out = append(out, id)
		}
	}
	return out
}

// presetNames collects the hostnames of the given preset blocks (router: _hosts_hostnames).
func presetNames(ids []string) map[string]bool {
	out := map[string]bool{}
	for _, id := range ids {
		ls, err := blockLines(id)
		if err != nil {
			continue
		}
		for _, l := range ls {
			if strings.HasPrefix(l, "#") {
				continue
			}
			for _, h := range strings.Fields(l)[1:] {
				out[strings.ToLower(h)] = true
			}
		}
	}
	return out
}

// unclaim strips the given hostnames from entry lines, so the preset blocks laid on
// top are the ones that win for those names (router: _hosts_unclaim).
func unclaim(lines []string, names map[string]bool) []string {
	if len(names) == 0 {
		return lines
	}
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		trim := strings.TrimSpace(l)
		if trim == "" || strings.HasPrefix(trim, "#") {
			out = append(out, l)
			continue
		}
		body, comment := l, ""
		if i := strings.Index(l, "#"); i >= 0 {
			body, comment = strings.TrimSpace(l[:i]), " "+strings.TrimSpace(l[i:])
		}
		f := strings.Fields(body)
		if len(f) < 2 {
			out = append(out, l)
			continue
		}
		kept := f[:1]
		dropped := false
		for _, h := range f[1:] {
			if names[strings.ToLower(h)] {
				dropped = true
			} else {
				kept = append(kept, h)
			}
		}
		if !dropped {
			out = append(out, l)
		} else if len(kept) > 1 {
			out = append(out, strings.Join(kept, " ")+comment)
		}
	}
	return out
}

// compose builds the live hosts content: the downloaded list, the enabled preset
// blocks on top of it and (for the auto-update) the user's own lines at the end.
func compose(listText string, on, extras []string) []string {
	lines := strings.Split(strings.ReplaceAll(listText, "\r", ""), "\n")
	lines = unclaim(lines, presetNames(on))
	have := map[string]bool{}
	for _, l := range lines {
		have[norm(l)] = true
	}
	for _, id := range Order {
		if !slices.Contains(on, id) {
			continue
		}
		ls, err := blockLines(id)
		if err != nil {
			continue
		}
		for _, l := range ls {
			if !have[norm(l)] {
				lines = append(lines, l)
				have[norm(l)] = true
			}
		}
	}
	for _, l := range extras {
		k := norm(l)
		if k == "" || strings.HasPrefix(k, "#") || have[k] {
			continue
		}
		have[k] = true
		lines = append(lines, k)
	}
	return trimTail(lines)
}

// extrasLines returns the user's own entries of the current hosts file: lines that
// are neither part of the stored downloaded list nor of any preset block
// (router: _hosts_extras).
func extrasLines(cur []string, baseText string) []string {
	known := map[string]bool{}
	for _, l := range strings.Split(strings.ReplaceAll(baseText, "\r", ""), "\n") {
		known[norm(l)] = true
	}
	for _, id := range Order {
		ls, err := blockLines(id)
		if err != nil {
			continue
		}
		for _, l := range ls {
			known[norm(l)] = true
		}
	}
	var out []string
	seen := map[string]bool{}
	for _, l := range cur {
		k := norm(l)
		if k == "" || strings.HasPrefix(k, "#") || known[k] || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out
}

// applyList installs a downloaded list: it becomes the stored base, the enabled
// preset blocks are laid on top and the result is written to hosts. A manual
// replace also moves a running auto-update to the new list (router behaviour).
func applyList(region, text string, extras []string) (int, error) {
	on := enabledIDs(readLines())
	if err := write(compose(text, on, extras)); err != nil {
		return 0, err
	}
	if err := app.WriteText(basePath(), text); err != nil {
		return 0, err
	}
	if st, ok := autoGet(); ok {
		st.Src, st.Last, st.Err = region, time.Now().Unix(), ""
		autoPut(st)
	}
	return len(on), nil
}

// ReplaceGeoHide replaces hosts entirely with a downloaded list (GeoHide EU/US or
// dns.malw.link); the enabled preset blocks survive on top of the list.
func ReplaceGeoHide(ctx context.Context, region string) error {
	t, err := fetchList(ctx, region)
	if err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	// Carry the user's own lines over the replacement, like AutoTick.
	baseText, _ := readBase()
	_, err = applyList(region, t, extrasLines(readLines(), baseText))
	return err
}

// SetAuto switches the daily refresh of the current list (router: hosts_auto).
func SetAuto(on bool) (StatusInfo, error) {
	mu.Lock()
	defer mu.Unlock()
	if !on {
		autoClear()
		return Status(), nil
	}
	src := srcOf(app.ReadText(Path()))
	if _, ok := listURLs[src]; !ok {
		return StatusInfo{}, fmt.Errorf("сначала замените hosts на один из готовых списков выше")
	}
	if baseSrc() != src {
		drop := map[string]bool{}
		for _, id := range Order {
			ls, err := blockLines(id)
			if err != nil {
				continue
			}
			for _, l := range ls {
				drop[norm(l)] = true
			}
		}
		var base []string
		for _, l := range readLines() {
			if !drop[norm(l)] {
				base = append(base, l)
			}
		}
		if err := app.WriteText(basePath(), strings.Join(trimTail(base), "\n")); err != nil {
			return StatusInfo{}, err
		}
	}
	st, _ := autoGet()
	st.Src, st.Err = src, ""
	st.Min = int(time.Now().Unix()/7%50) + 5
	autoPut(st)
	app.Logf("Hosts: список %s будет обновляться раз в сутки", srcName(src))
	return Status(), nil
}

// Due reports whether the daily hosts refresh should run at this minute: ~04:MM,
// the minute fixed when auto-update was enabled, like the router's cron line.
func Due(now time.Time) bool {
	st, ok := autoGet()
	if !ok {
		return false
	}
	if _, ok := listURLs[st.Src]; !ok {
		return false
	}
	if now.Hour() != 4 || now.Minute() != st.Min {
		return false
	}
	if st.Last > 0 {
		lt := time.Unix(st.Last, 0)
		if lt.Year() == now.Year() && lt.YearDay() == now.YearDay() {
			return false
		}
	}
	return true
}

var tickBusy atomic.Bool

// mu serializes every hosts read-modify-write: Toggle/AddBlocks/
// ReplaceGeoHide/SetAuto/AutoTick/Reset/FileSet otherwise lose
// each other's edits.
var mu sync.Mutex

// AutoTick is the daily refresh itself (router: hosts_auto_tick): a fresh copy of
// the list with the preset blocks and the user's own lines carried over. Any
// failure keeps the previous list and is remembered in the auto state.
func AutoTick(ctx context.Context) {
	if !tickBusy.CompareAndSwap(false, true) {
		return
	}
	defer tickBusy.Store(false)
	st, ok := autoGet()
	if !ok {
		return
	}
	if _, ok := listURLs[st.Src]; !ok {
		autoClear()
		return
	}
	if srcOf(app.ReadText(Path())) != st.Src {
		autoClear()
		app.Remove(basePath())
		app.Logf("Hosts: список %s в hosts заменён вручную — ежедневное обновление выключено", srcName(st.Src))
		return
	}
	t, err := fetchList(ctx, st.Src)
	if err != nil {
		st.Err = err.Error()
		autoPut(st)
		app.Logf("Hosts: свежий список %s не скачался — остался прежний", srcName(st.Src))
		return
	}
	// Re-read under the lock: the fetch took time and a manual edit
	// meanwhile must not be overwritten by stale extras.
	mu.Lock()
	defer mu.Unlock()
	baseText, _ := readBase()
	cur := readLines()
	ex := extrasLines(cur, baseText)
	out := compose(t, enabledIDs(cur), ex)
	if strings.Join(out, "\n") != strings.Join(trimTail(cur), "\n") {
		if err := write(out); err != nil {
			st.Err = err.Error()
			autoPut(st)
			return
		}
		// Base only after the live file: a diverged base resurrects
		// removed lines as "extras" on the next tick.
		if err := app.WriteText(basePath(), t); err != nil {
			st.Err = err.Error()
			autoPut(st)
			return
		}
		msg := "Hosts: список " + srcName(st.Src) + " обновлён"
		if len(enabledIDs(cur)) > 0 {
			msg += ", отмеченные сервисы добавлены поверх"
		}
		if len(ex) > 0 {
			msg += ", ваши записи сохранены"
		}
		app.Logf("%s", msg)
	}
	st.Last, st.Err = time.Now().Unix(), ""
	autoPut(st)
}

// Reset returns the stock Windows hosts file and drops the list/auto state.
func Reset() error {
	mu.Lock()
	defer mu.Unlock()
	autoClear()
	app.Remove(basePath())
	return write(strings.Split(defaultHosts, "\n"))
}

const editMax = 4 << 20

func FileGet() (string, error) {
	b, err := os.ReadFile(Path())
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	if len(b) > editMax {
		return "", fmt.Errorf("файл слишком большой для редактора (%d КБ)", len(b)>>10)
	}
	return strings.ReplaceAll(string(b), "\r", ""), nil
}

func FileSet(content string) error {
	mu.Lock()
	defer mu.Unlock()
	if strings.TrimSpace(content) == "" {
		return fmt.Errorf("пустой файл — сохранение отменено")
	}
	if len(content) > editMax {
		return fmt.Errorf("файл слишком большой")
	}
	return write(strings.Split(strings.ReplaceAll(content, "\r", ""), "\n"))
}

// HasExtra reports custom entries (DoH page warns that hosts overrides DNS).
func HasExtra() bool {
	for _, l := range readLines() {
		if i := strings.Index(l, "#"); i >= 0 {
			l = l[:i]
		}
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		for _, h := range f[1:] {
			if h != "localhost" {
				return true
			}
		}
	}
	return false
}
