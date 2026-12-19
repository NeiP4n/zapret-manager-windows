package zapret

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/doh"
)

var (
	yvMarkRx   = regexp.MustCompile(`^#[ \t]*(Yv[0-9]+)$`)
	dvMarkRx   = regexp.MustCompile(`^#[ \t]*Dv([0-9]+)`)
	gvMarkRx   = regexp.MustCompile(`^#Gv([1-4])(Xtreme)?$`)
	gvXtRx     = regexp.MustCompile(`^#Gv[0-9]+Xtreme$`)
	gvPlainRx  = regexp.MustCompile(`^#Gv[0-9]+$`)
	discordRx  = regexp.MustCompile(`^--filter-l7=discord,stun$|^--filter-udp=19294-19344,50000-50100$|^--filter-tcp=2053,2083,2087,2096,8443$|^--hostlist-domains=discord[.]media$|^#[ \t]*Dv[0-9]+$`)
	yvRx       = regexp.MustCompile(`^#[ \t]*Yv[0-9]+$|^--hostlist=` + regexp.QuoteMeta(GoogleList) + `$`)
	udp443Rx   = regexp.MustCompile(`^--filter-udp=443$`)
	wssRx      = regexp.MustCompile(`^--wssize 1:6$`)
	dvTCPLine  = regexp.MustCompile(`^[ \t]*--filter-tcp=2053,2083,2087,2096,8443`)
	gameRx     = regexp.MustCompile(`^#Gv[0-9]+(Xtreme)?$|^--filter-(udp|tcp)=(` + regexp.QuoteMeta(PortsGameUDP) + `|` + regexp.QuoteMeta(PortsGameTCP) + `|80,88,444-65535)$`)
	fakeDiscRx = regexp.MustCompile(`^--dpi-desync-fake-discord=`)
)

const wssLine = "--wssize 1:6"

// syncBlocks re-applies the standing optional blocks after a rebuild, in the same
// order zapret_restart runs them on the router: the ipid masking first
// (_yv_ipid_sync), then the #gvideoN block (_zo_gv_sync), then the #DoH block
// (_zo_doh_sync).
func syncBlocks(body []string) []string { return dohSync(gvideoSync(ipidSync(body))) }

// mutate loads the body, applies fn, saves and restarts winws. Around fn it performs the
// same two preservation passes as the router's dispatcher: the user block
// #CustomStart…#CustomEnd is lifted out before the change and dropped back at the very
// top after it (_zc_lift/_zc_drop), and the #DoH block is re-synced (zapret_restart's
// _zo_doh_sync) so it stays first under the custom block.
func mutate(fn func(body []string) ([]string, error)) error {
	if !Installed() {
		return ErrNotInstalled
	}
	snap := app.S()
	oldBody := LoadBody()
	custom, body := extractCustom(oldBody)
	body, err := fn(body)
	if err != nil {
		return err
	}
	body = insertCustom(syncBlocks(body), custom)
	if err := checkBody(body); err != nil {
		restoreSettings(snap)
		return err
	}
	if err := SaveBody(body); err != nil {
		restoreSettings(snap)
		return err
	}
	if err := Restart(); err != nil {
		_ = SaveBody(oldBody)
		restoreSettings(snap)
		if rerr := Restart(); rerr != nil {
			return fmt.Errorf("%v (rollback restart: %v)", err, rerr)
		}
		return err
	}
	return nil
}

// checkBody validates the FINAL body (after syncBlocks/insertCustom — the
// exact text that would be saved) and reports referenced files that do not
// exist, so a broken strategy is rejected at application time instead of
// killing winws at start.
func checkBody(body []string) error {
	args, err := buildArgs(body)
	if err != nil {
		return err
	}
	return validateArgs(args)
}

// restoreSettings rolls Settings back to a snapshot taken at setter entry:
// a rejected strategy application must leave FlowsealName, YvOff/DvOff,
// ports and every other knob exactly as they were.
func restoreSettings(snap app.Settings) {
	app.Update(func(s *app.Settings) { *s = snap })
}

// mutateRaw replaces the body wholesale (the raw editor). Like the router's
// nfqws_opt_set it does NOT lift the custom block — the user edits the whole text —
// but the #DoH toggle follows the saved text: a body with a #DoH block turns the
// feature on (and the block is re-synced), a body without one turns it off.
func mutateRaw(fn func(body []string) ([]string, error)) error {
	if !Installed() {
		return ErrNotInstalled
	}
	snap := app.S()
	oldBody := LoadBody()
	body, err := fn(oldBody)
	if err != nil {
		return err
	}
	app.Update(func(s *app.Settings) { s.DohOn = dohOn(body) })
	body = syncBlocks(body)
	if err := checkBody(body); err != nil {
		restoreSettings(snap)
		return err
	}
	if err := SaveBody(body); err != nil {
		restoreSettings(snap)
		return err
	}
	if err := Restart(); err != nil {
		_ = SaveBody(oldBody)
		restoreSettings(snap)
		if rerr := Restart(); rerr != nil {
			return fmt.Errorf("%v (rollback restart: %v)", err, rerr)
		}
		return err
	}
	return nil
}

// ---------------- user block (#CustomStart…#CustomEnd) ----------------

var (
	customStartRx = regexp.MustCompile(`(?i)^[ \t]*#[ \t]*customstart[ \t]*$`)
	customEndRx   = regexp.MustCompile(`(?i)^[ \t]*#[ \t]*customend[ \t]*$`)
)

// extractCustom lifts the user block out of the body (router: save_custom_block/_zc_lift).
// The block runs from the #CustomStart line to the #CustomEnd line inclusive; "--new"
// lines glued to the markers inside the block are trimmed, as on the router.
func extractCustom(body []string) (custom, rest []string) {
	start := -1
	for i, l := range body {
		if customStartRx.MatchString(l) {
			start = i
			break
		}
	}
	if start < 0 {
		return nil, body
	}
	end := -1
	for i := start + 1; i < len(body); i++ {
		if customEndRx.MatchString(body[i]) {
			end = i
			break
		}
	}
	if end < 0 {
		return nil, body
	}
	custom = append([]string{}, body[start:end+1]...)
	if len(custom) > 2 && custom[1] == "--new" {
		custom = append(custom[:1], custom[2:]...)
	}
	if len(custom) > 2 && custom[len(custom)-2] == "--new" {
		custom = append(custom[:len(custom)-2], custom[len(custom)-1])
	}
	rest = append(append([]string{}, body[:start]...), body[end+1:]...)
	return custom, rest
}

// insertCustom drops the lifted block back at the very top of the body, followed by
// "--new" (router: _zc_drop). If the body already carries a custom block, the lifted
// one is discarded, as on the router.
func insertCustom(body, custom []string) []string {
	if len(custom) == 0 {
		return body
	}
	if c, _ := extractCustom(body); len(c) > 0 {
		return body
	}
	out := append([]string{}, custom...)
	out = append(out, "--new")
	return append(out, body...)
}

// ---------------- #DoH block ----------------

var dohMarkRx = regexp.MustCompile(`^[ \t]*#[ \t]*DoH[ \t]*$`)

// dohTemplate is the router's current #DoH profile (ZO_DOH_NEW): hostfakesplit masked
// as common.dot.dns.yandex.net. The --hostlist-domains line is inserted before the
// first line that does not start with --filter- (router: _zo_doh_put).
var dohTemplate = []string{
	"--filter-tcp=443",
	"--dpi-desync=hostfakesplit",
	"--dpi-desync-hostfakesplit-mod=host=common.dot.dns.yandex.net",
	"--dpi-desync-hostfakesplit-midhost=host-2",
	"--dpi-desync-split-seqovl=726",
	"--dpi-desync-fooling=badsum,badseq",
	"--dpi-desync-badseq-increment=0",
}

func dohBlock() []string {
	doms := doh.StrategyDomains()
	out := []string{"#DoH"}
	put := false
	for _, l := range dohTemplate {
		if !put && !strings.HasPrefix(l, "--filter-") {
			out = append(out, "--hostlist-domains="+doms)
			put = true
		}
		out = append(out, l)
	}
	if !put {
		out = append(out, "--hostlist-domains="+doms)
	}
	return out
}

func dohOn(body []string) bool { return anyMatch(body, dohMarkRx) }

// dohCut removes the #DoH profile: the marker line through its terminating "--new"
// (router: _zo_doh_cut).
func dohCut(body []string) []string {
	start := -1
	for i, l := range body {
		if dohMarkRx.MatchString(l) {
			start = i
			break
		}
	}
	if start < 0 {
		return body
	}
	end := len(body)
	for i := start + 1; i < len(body); i++ {
		if body[i] == "--new" {
			end = i + 1
			break
		}
	}
	out := append(append([]string{}, body[:start]...), body[end:]...)
	return out
}

// dohSync re-puts a fresh #DoH block at the very top of the body when the feature is
// on (router: _zo_doh_sync on every zapret_restart, domains from the DoH config).
// When the feature is off the body is left untouched, as on the router.
func dohSync(body []string) []string {
	if !app.S().DohOn {
		return body
	}
	out := dohCut(body)
	res := append(dohBlock(), "--new")
	return append(res, out...)
}

// ---------------- QUIC for YouTube (#udp443) ----------------

func udp443Add(body []string) []string {
	if hasLine(body, "--filter-udp=443") {
		return body
	}
	var rest []string
	for _, l := range body {
		if !udp443MarkRx.MatchString(l) {
			rest = append(rest, l)
		}
	}
	AddPorts("", "443")
	return append(udp443Block(), rest...)
}

func SetYoutubeQuic(on bool) error {
	Mu.Lock()
	defer Mu.Unlock()
	if err := Guard(); err != nil {
		return err
	}
	return mutate(func(body []string) ([]string, error) {
		if on {
			AddGPDomains()
			return Normalize(udp443Add(body)), nil
		}
		out, _ := DropProfiles(body, udp443Rx, nil)
		var clean []string
		for _, l := range out {
			if !udp443MarkRx.MatchString(l) {
				clean = append(clean, l)
			}
		}
		return clean, nil
	})
}

// ---------------- helpers that keep YouTube / Discord blocks across strategy changes ----------------

func addYvDefault(body []string) []string {
	if app.S().YvOff {
		return body
	}
	for _, l := range body {
		if strings.HasPrefix(l, "#Yv") || strings.HasPrefix(l, "#general") {
			return body
		}
	}
	return append(yvDefault(), body...)
}

func discordStrAdd(body []string) []string {
	if app.S().DvOff {
		return body
	}
	AddPorts(DiscordTCP, DiscordUDP)
	for _, l := range body {
		if strings.Contains(l, "--filter-udp="+DiscordUDP) {
			return body
		}
	}
	return append(body, discordBlock()...)
}

func xtremeUndo(body []string) {
	if !anyMatch(body, gvXtRx) {
		app.Update(func(s *app.Settings) { s.XtremeBackup = nil })
		return
	}
	s := app.S()
	if len(s.XtremeBackup) == 5 {
		app.Update(func(st *app.Settings) {
			if s.XtremeBackup[3] != "" {
				st.PortsTCP = s.XtremeBackup[3]
			}
			if s.XtremeBackup[4] != "" {
				st.PortsUDP = s.XtremeBackup[4]
			}
		})
	}
	app.Update(func(st *app.Settings) { st.XtremeBackup = nil })
}

type keepState struct {
	yv     string
	dv     int
	gv     int
	xt     bool
	quic   bool
	wss    bool
	hasYv  bool
	hasDv  bool
	hasGv  bool
	body   []string
	ytFile string
	custom []string // lifted #CustomStart…#CustomEnd block, dropped back at the top
	gfake  string   // game fake of the old body (router: _game_fake)
}

func captureKeep(body []string) keepState {
	custom, rest := extractCustom(body)
	body = rest
	k := keepState{body: body, custom: custom, gfake: gameFakeOf(body), quic: hasLine(body, "--filter-udp=443"), wss: hasLine(body, wssLine)}
	if m := firstMatch(body, yvMarkRx); m != nil {
		k.yv, k.hasYv = m[1], true
	}
	if m := firstMatch(body, dvMarkRx); m != nil {
		k.dv, k.hasDv = atoi(m[1]), true
	}
	if m := firstMatch(body, gvMarkRx); m != nil {
		k.gv, k.hasGv = atoi(m[1]), true
	}
	k.xt = anyMatch(body, gvXtRx)
	return k
}

// SetV applies a main strategy (any number the downloaded StrV list carries;
// the baked v1..v10 while no list is downloaded) while keeping
// YouTube/Discord/game/QUIC/RKN/wssize choices (strategy_set_v).
func SetV(n int) error {
	if n < 1 {
		return fmt.Errorf("некорректная версия")
	}
	if !Installed() {
		return ErrNotInstalled
	}
	if err := Guard(); err != nil {
		return err
	}
	if !app.Exists(vFile()) {
		_ = DownloadV(context.Background(), nil) // the router's _str_path fetches the list on demand
	}
	if !vKnown(n) {
		return fmt.Errorf("стратегия v%d не найдена — обновите список стратегий", n)
	}
	snap := app.S()
	k := captureKeep(LoadBody())
	xtremeUndo(k.body)
	RemovePorts(PortsGameTCP, PortsGameUDP)
	app.Update(func(s *app.Settings) { s.FlowsealName = "" })
	body := StrategyV(n)
	AddGPDomains()
	_ = RefreshExclude(context.Background())
	body = addYvDefault(body)
	body = discordStrAdd(body)
	s := app.S()
	if k.hasYv && k.yv != "Yv08" && !s.YvOff {
		if !app.Exists(youtubeFile()) {
			_ = DownloadYoutube(context.Background(), nil)
		}
		if blk := youtubeBlock(k.yv); blk != nil {
			body = applyYoutube(body, k.yv, blk)
		}
	}
	if k.hasDv && k.dv != 1 && !s.DvOff {
		body = applyDv(body, k.dv)
	}
	if k.hasGv {
		body = applyGameFake(body, k.gv, k.gfake)
		if k.xt {
			body, _ = toggleXtreme(body)
		}
	}
	if k.quic {
		body = udp443Add(body)
	}
	body = reapplyOpts(body, k.wss)
	body = Normalize(body)
	body = insertCustom(syncBlocks(body), k.custom)
	if err := checkBody(body); err != nil {
		restoreSettings(snap)
		return err
	}
	if err := SaveBody(body); err != nil {
		return err
	}
	return Restart()
}

func reapplyOpts(body []string, wss bool) []string {
	if app.S().RknOn {
		if b, ok := rknPatch(body); ok {
			body = b
		}
	}
	if wss {
		body = wssAdd(body)
	}
	return body
}

// ---------------- Flowseal strategies ----------------

func FlowsealList() []string { return blockNames(app.ReadText(flowsealFile())) }

func blockNames(text string) []string {
	var out []string
	for _, l := range Lines(text) {
		if strings.HasPrefix(l, "#") {
			out = append(out, strings.TrimPrefix(l, "#"))
		}
	}
	return out
}

func findBlock(text, name string) []string {
	var out []string
	in := false
	for _, l := range Lines(text) {
		if l == "#"+name {
			in = true
			out = append(out, l)
			continue
		}
		if in && strings.HasPrefix(l, "#") {
			break
		}
		if in {
			out = append(out, l)
		}
	}
	return out
}

// SetFlowseal applies one Flowseal "general*" strategy (strategy_set_flowseal).
func SetFlowseal(name string) error {
	if !Installed() {
		return ErrNotInstalled
	}
	if err := Guard(); err != nil {
		return err
	}
	block := findBlock(app.ReadText(flowsealFile()), name)
	if len(block) == 0 {
		return fmt.Errorf("стратегия не найдена — обновите список Flowseal")
	}
	snap := app.S()
	k := captureKeep(LoadBody())
	app.Update(func(s *app.Settings) { s.YvOff, s.DvOff = false, false })
	xtremeUndo(k.body)
	RemovePorts(PortsGameTCP, PortsGameUDP)
	app.Update(func(s *app.Settings) { s.FlowsealName = name })
	AddPorts(DiscordTCP, DiscordUDP)
	AddGPDomains()
	_ = RefreshExclude(context.Background())
	// mark the game profile so game_status recognises it (sed '/--new/{N;/--filter-tcp=2802/...}')
	var body []string
	for i, l := range block {
		if l == "--new" && i+1 < len(block) && strings.Contains(block[i+1], "--filter-tcp=2802") {
			body = append(body, "#Gv0")
		}
		body = append(body, l)
	}
	for _, l := range block {
		if l == "--filter-udp="+PortsGameUDP || l == "--filter-tcp="+PortsGameTCP {
			AddPorts(PortsGameTCP, PortsGameUDP)
			break
		}
	}
	if k.quic {
		body = udp443Add(body)
	}
	body = reapplyOpts(body, k.wss)
	body = insertCustom(syncBlocks(body), k.custom)
	if err := checkBody(body); err != nil {
		restoreSettings(snap)
		return err
	}
	if err := SaveBody(body); err != nil {
		return err
	}
	return Restart()
}

// ---------------- YouTube strategies (#YvNN) ----------------

func YoutubeList() []string {
	var out []string
	for _, n := range blockNames(app.ReadText(youtubeFile())) {
		if strings.HasPrefix(n, "Yv") {
			out = append(out, n)
		}
	}
	return out
}

func youtubeBlock(name string) []string {
	b := findBlock(app.ReadText(youtubeFile()), name)
	if len(b) == 0 {
		return nil
	}
	return b[1:]
}

// applyYoutube removes the current YouTube TCP profile and puts the chosen one first.
func applyYoutube(body []string, name string, saved []string) []string {
	var stripped []string
	for i := 0; i < len(body); i++ {
		l := body[i]
		if yvMarkRx.MatchString(l) {
			continue
		}
		if l == "--filter-tcp=443" && i+1 < len(body) && body[i+1] == "--hostlist="+GoogleList {
			i++
			for i+1 < len(body) {
				i++
				if body[i] == "--new" {
					break
				}
			}
			continue
		}
		stripped = append(stripped, l)
	}
	out := append([]string{"#" + name}, saved...)
	out = append(out, "--new")
	out = append(out, stripped...)
	return Normalize(DedupNew(out))
}

func SetYoutube(name string) error {
	if !Installed() {
		return ErrNotInstalled
	}
	if err := Guard(); err != nil {
		return err
	}
	if name == "off" {
		return mutate(func(body []string) ([]string, error) {
			out, _ := DropProfiles(body, yvRx, udp443Rx)
			app.Update(func(s *app.Settings) { s.YvOff = true })
			return out, nil
		})
	}
	blk := youtubeBlock(name)
	if blk == nil {
		return fmt.Errorf("стратегия не найдена — обновите список")
	}
	app.Update(func(s *app.Settings) { s.YvOff = false })
	AddGPDomains()
	return mutate(func(body []string) ([]string, error) { return applyYoutube(body, name, blk), nil })
}

func DownloadYoutube(ctx context.Context, j *app.Job) error {
	if j != nil {
		j.Say("==> Скачиваем список стратегий для YouTube")
	}
	t, err := app.FetchText(ctx, YoutubeStrURL, 30*time.Second)
	if err != nil {
		return fmt.Errorf("ошибка скачивания: %v", err)
	}
	t = NormalizePaths(t)
	if err := app.WriteText(youtubeFile(), t); err != nil {
		return err
	}
	if j != nil {
		j.Say("==> Готово, стратегий: %d", len(YoutubeList()))
	}
	return nil
}

// ---------------- Discord (#DvN) ----------------

type DiscordInfo struct {
	Current   string   `json:"current"`
	Fake      string   `json:"current_fake"`
	Active    bool     `json:"active"`
	Available []string `json:"available"`
	Fakes     []string `json:"fakes"`
}

func DiscordStatus() DiscordInfo {
	body := LoadBody()
	d := DiscordInfo{Fakes: FakeChoices}
	d.Available = DvList()
	if m := firstMatch(body, dvMarkRx); m != nil {
		d.Current = "Dv" + m[1]
	}
	for _, l := range body {
		if fakeDiscRx.MatchString(l) {
			d.Fake = l[strings.LastIndex(l, "/")+1:]
			break
		}
	}
	d.Active = hasLine(body, "--filter-l7=discord,stun") || anyMatch(body, dvTCPLine)
	return d
}

func applyDv(body []string, n int) []string {
	start := -1
	for i, l := range body {
		if dvTCPLine.MatchString(l) {
			start = i
			break
		}
	}
	if start < 0 {
		return body
	}
	end := len(body)
	for i := start + 1; i < len(body); i++ {
		if body[i] == "--new" || strings.HasPrefix(body[i], "#") {
			end = i
			break
		}
	}
	out := append([]string{}, body[:start]...)
	out = append(out, StrategyDv(n)...)
	out = append(out, body[end:]...)
	marked := false
	for i, l := range out {
		if dvMarkRx.MatchString(l) {
			out[i] = fmt.Sprintf("#Dv%d", n)
			marked = true
		}
	}
	if !marked {
		out = append(out[:start], append([]string{fmt.Sprintf("#Dv%d", n)}, out[start:]...)...)
	}
	return out
}

func SetDiscord(num string) error {
	if !Installed() {
		return ErrNotInstalled
	}
	if err := Guard(); err != nil {
		return err
	}
	if num == "off" {
		return mutate(func(body []string) ([]string, error) {
			out, removed := DropProfiles(body, discordRx, nil)
			if removed {
				RemovePorts(DiscordTCP, DiscordUDP)
			}
			app.Update(func(s *app.Settings) { s.DvOff = true })
			return out, nil
		})
	}
	n := atoi(strings.TrimPrefix(num, "Dv"))
	if n < 1 {
		return fmt.Errorf("некорректный номер Dv")
	}
	if !app.Exists(dvFile()) {
		_ = DownloadDv(context.Background(), nil) // the router's _str_path fetches the list on demand
	}
	if !dvKnown(n) {
		return fmt.Errorf("стратегии Dv%d нет в списке — обновите список стратегий", n)
	}
	return mutate(func(body []string) ([]string, error) {
		if !hasLine(body, "--filter-l7=discord,stun") || !anyMatch(body, dvTCPLine) {
			body, _ = DropProfiles(body, discordRx, nil)
			app.Update(func(s *app.Settings) { s.DvOff = false })
			body = discordStrAdd(body)
			if !anyMatch(body, dvTCPLine) {
				return nil, fmt.Errorf("не удалось добавить блок Discord — сначала выберите основную стратегию")
			}
		}
		app.Update(func(s *app.Settings) { s.DvOff = false })
		return applyDv(body, n), nil
	})
}

func validFake(f string) bool {
	for _, x := range FakeChoices {
		if x == f {
			return true
		}
	}
	return false
}

func SetDiscordFake(file string) error {
	if !validFake(file) {
		return fmt.Errorf("неизвестный fake-файл")
	}
	if err := Guard(); err != nil {
		return err
	}
	return mutate(func(body []string) ([]string, error) {
		if !hasLine(body, "--filter-l7=discord,stun") {
			return nil, fmt.Errorf("стратегия Discord выключена — сначала выберите Dv")
		}
		out := append([]string{}, body...)
		for i := 0; i+3 < len(out); i++ {
			if out[i] == "--filter-l7=discord,stun" && out[i+1] == "--dpi-desync=fake" && fakeDiscRx.MatchString(out[i+2]) {
				out[i+2] = "--dpi-desync-fake-discord=" + FK + file
				out[i+3] = "--dpi-desync-fake-stun=" + FK + file
			}
		}
		return out, nil
	})
}

// ---------------- Games (#GvN, Xtreme) ----------------

type GameInfo struct {
	Current string   `json:"current"`
	Xtreme  bool     `json:"xtreme"`
	Fake    string   `json:"fake"`
	Active  bool     `json:"active"`
	Fakes   []string `json:"fakes"`
}

func GameStatus() GameInfo {
	body := LoadBody()
	g := GameInfo{Fakes: FakeChoices, Xtreme: anyMatch(body, gvXtRx), Active: anyMatch(body, gameRx)}
	if m := firstMatch(body, gvMarkRx); m != nil {
		g.Current = "Gv" + m[1]
	}
	for _, l := range body {
		if strings.HasPrefix(l, "--dpi-desync-fake-unknown-udp=") {
			g.Fake = l[strings.LastIndex(l, "/")+1:]
			break
		}
	}
	return g
}

// gameFakeOf returns the fake file of the current game profile (router: _gv_fake_of —
// the --dpi-desync-fake-unknown-udp of the #Gv profile), "" when there is none.
func gameFakeOf(body []string) string {
	in := false
	for _, l := range body {
		if gvMarkRx.MatchString(l) {
			in = true
			continue
		}
		if in && strings.HasPrefix(l, "#") {
			return ""
		}
		if in && strings.HasPrefix(l, "--dpi-desync-fake-unknown-udp=") {
			return l[strings.LastIndex(l, "/")+1:]
		}
	}
	return ""
}

func applyGame(body []string, n int) []string { return applyGameFake(body, n, "") }

// applyGameFake rebuilds the game profile keeping the chosen fake (router: game_set
// with gf=_game_fake). An explicit fake wins; otherwise the fake of the profile being
// replaced is kept; an unknown fake falls back to the stun.bin default.
func applyGameFake(body []string, n int, fake string) []string {
	if fake == "" {
		fake = gameFakeOf(body)
	}
	if !validFake(fake) {
		fake = ""
	}
	out, _ := DropProfiles(body, gameRx, nil)
	out = append(out, strategyGvFake(n, fake)...)
	out = append(out, strategyTCPCommon()...)
	AddPorts(PortsGameTCP, PortsGameUDP)
	return out
}

func SetGame(choice string) error {
	if !Installed() {
		return ErrNotInstalled
	}
	if err := Guard(); err != nil {
		return err
	}
	body := LoadBody()
	if choice == "off" {
		if !anyMatch(body, gameRx) {
			return nil
		}
		custom, rest := extractCustom(body)
		xtremeUndo(rest)
		out, _ := DropProfiles(rest, gameRx, nil)
		RemovePorts(PortsGameTCP, PortsGameUDP)
		if err := SaveBody(insertCustom(syncBlocks(out), custom)); err != nil {
			return err
		}
		return Restart()
	}
	n := atoi(strings.TrimPrefix(choice, "Gv"))
	if n < 1 || n > 4 {
		return fmt.Errorf("некорректный номер Gv")
	}
	if m := firstMatch(body, gvMarkRx); m != nil && atoi(m[1]) == n && m[2] == "" {
		return nil
	}
	xtremeUndo(body)
	return mutate(func(body []string) ([]string, error) { return applyGame(body, n), nil })
}

func SetGameFake(file string) error {
	if !validFake(file) {
		return fmt.Errorf("неизвестный fake-файл")
	}
	if err := Guard(); err != nil {
		return err
	}
	return mutate(func(body []string) ([]string, error) {
		out := append([]string{}, body...)
		for i, l := range out {
			if strings.HasPrefix(l, "--dpi-desync-fake-unknown-udp=") {
				out[i] = "--dpi-desync-fake-unknown-udp=" + FK + file
				return out, nil
			}
		}
		return nil, fmt.Errorf("игровая стратегия не установлена")
	})
}

// toggleXtreme widens the game profile to all ports and back (game_toggle_xtreme).
func toggleXtreme(body []string) ([]string, error) {
	s := app.S()
	out := append([]string{}, body...)
	if anyMatch(body, gvXtRx) {
		b := s.XtremeBackup
		if len(b) != 5 {
			return nil, fmt.Errorf("данные для восстановления отсутствуют")
		}
		restore := false
		for i, l := range out {
			switch {
			case gvXtRx.MatchString(l):
				out[i] = b[0]
				restore = true
			case restore && strings.HasPrefix(l, "--filter-udp="):
				out[i] = b[1]
			case restore && strings.HasPrefix(l, "--filter-tcp="):
				out[i] = b[2]
				restore = false
			}
		}
		app.Update(func(st *app.Settings) {
			if b[3] != "" {
				st.PortsTCP = b[3]
			}
			if b[4] != "" {
				st.PortsUDP = b[4]
			}
			st.XtremeBackup = nil
		})
		return out, nil
	}
	if !anyMatch(body, gvPlainRx) {
		return nil, fmt.Errorf("игровая стратегия не установлена")
	}
	var gv, udp, tcp string
	found := false
	for _, l := range body {
		switch {
		case gvPlainRx.MatchString(l) && !found:
			gv, found = l, true
		case found && strings.HasPrefix(l, "--filter-udp="):
			udp = l
		case found && strings.HasPrefix(l, "--filter-tcp="):
			tcp = l
		}
	}
	app.Update(func(st *app.Settings) {
		st.XtremeBackup = []string{gv, udp, tcp, st.PortsTCP, st.PortsUDP}
		st.PortsTCP, st.PortsUDP = XtremeNfqwsPorts, XtremeNfqwsPorts
	})
	gvMode := false
	for i, l := range out {
		switch {
		case gvPlainRx.MatchString(l):
			out[i] = l + "Xtreme"
			gvMode = true
		case gvMode && strings.HasPrefix(l, "--filter-udp="):
			out[i] = "--filter-udp=" + XtremePorts
		case gvMode && strings.HasPrefix(l, "--filter-tcp="):
			out[i] = "--filter-tcp=" + XtremePorts
			gvMode = false
		}
	}
	return out, nil
}

func ToggleXtreme() error {
	if err := Guard(); err != nil {
		return err
	}
	return mutate(toggleXtreme)
}

// ---------------- RKN list + --wssize ----------------

func rknOn(body []string) bool { return hasLine(body, "--hostlist="+RknList) }

func rknPatch(body []string) ([]string, bool) {
	if countLines(ListPath(RknList)) == 0 {
		return body, false
	}
	if rknOn(body) {
		return body, true
	}
	if !hasLine(body, exclHL) {
		return body, false
	}
	if !app.Exists(ListPath(UserList)) {
		_ = app.WriteText(ListPath(UserList), "")
	}
	var out []string
	for _, l := range body {
		if l == exclHL {
			out = append(out, "--hostlist="+UserList, "--hostlist="+RknList)
			continue
		}
		out = append(out, l)
	}
	return out, true
}

func rknUnpatch(body []string) []string {
	var out []string
	held := false
	for _, l := range body {
		switch {
		case l == "--hostlist="+UserList && !held:
			held = true
			continue
		case l == "--hostlist="+RknList:
			if held {
				out = append(out, exclHL)
				held = false
			}
			continue
		case held:
			out = append(out, "--hostlist="+UserList)
			held = false
		}
		out = append(out, l)
	}
	if held {
		out = append(out, "--hostlist="+UserList)
	}
	return out
}

func wssAdd(body []string) []string {
	if hasLine(body, wssLine) {
		return body
	}
	real := false
	for _, l := range body {
		if strings.HasPrefix(l, "--") {
			real = true
		}
	}
	if !real {
		return body
	}
	return append(body, "--new", "--filter-tcp=443", wssLine)
}

// SetOpt toggles extras: rkn:on|off, wssize:on|off, doh:on|off, gv:N|off (zapret_opt_set).
func SetOpt(what, val string, ctx context.Context) error {
	if !Installed() {
		return ErrNotInstalled
	}
	switch what {
	case "ipid":
		// router: zapret_opt_set ipid:on|off writes the flag file and applies
		// the masking to the YouTube profile right away; every later rebuild
		// re-syncs it (ipidSync in syncBlocks). Settings.Ipid == "" mirrors
		// "no flag file": the body is never touched.
		if err := Guard(); err != nil {
			return err
		}
		if val != "on" && val != "off" {
			return fmt.Errorf("неизвестное значение")
		}
		app.Update(func(s *app.Settings) { s.Ipid = val })
		return mutate(func(b []string) ([]string, error) { return b, nil })
	case "gv":
		if err := Guard(); err != nil {
			return err
		}
		if val == "off" {
			app.Update(func(s *app.Settings) { s.GVideo = 0 })
			return mutate(func(b []string) ([]string, error) { return b, nil })
		}
		if !isNumber(val) {
			return fmt.Errorf("неизвестное значение")
		}
		if !app.Exists(gvideoFile()) {
			if ctx == nil {
				ctx = context.Background()
			}
			_ = DownloadGVideo(ctx, nil) // the router's _str_path fetches the list on demand
		}
		if !app.Exists(gvideoFile()) {
			return fmt.Errorf("список стратегий gVideo не загружен — проверьте интернет и нажмите «Обновить список» на вкладке YouTube")
		}
		if len(findBlock(app.ReadText(gvideoFile()), "gVideo"+val)) == 0 {
			return fmt.Errorf("варианта gVideo%s нет в списке", val)
		}
		app.Update(func(s *app.Settings) { s.GVideo = atoi(val) })
		return mutate(func(b []string) ([]string, error) { return b, nil })
	case "doh":
		if err := Guard(); err != nil {
			return err
		}
		switch val {
		case "on":
			app.Update(func(s *app.Settings) { s.DohOn = true })
			return mutate(func(b []string) ([]string, error) { return b, nil })
		case "off":
			app.Update(func(s *app.Settings) { s.DohOn = false })
			return mutate(func(b []string) ([]string, error) { return dohCut(b), nil })
		}
		return fmt.Errorf("неизвестное значение")
	case "rkn":
		if err := Guard(); err != nil {
			return err
		}
		if val == "on" {
			body := LoadBody()
			if !rknOn(body) {
				if !hasLine(body, exclHL) {
					return fmt.Errorf("текущая стратегия не подходит для списков РКН — выберите одну из %s", VRangeLabel())
				}
				t, err := app.FetchText(ctx, RknURL, 40*time.Second)
				if err != nil || strings.Count(t, "\n") < 100 {
					return fmt.Errorf("не удалось скачать список РКН — попробуйте позже")
				}
				if err := app.WriteText(ListPath(RknList), t); err != nil {
					return err
				}
			}
			app.Update(func(s *app.Settings) { s.RknOn = true })
			return mutate(func(b []string) ([]string, error) {
				out, ok := rknPatch(b)
				if !ok {
					return nil, fmt.Errorf("не удалось включить списки РКН в стратегии")
				}
				return out, nil
			})
		}
		app.Update(func(s *app.Settings) { s.RknOn = false })
		err := mutate(func(b []string) ([]string, error) { return rknUnpatch(b), nil })
		app.Remove(ListPath(RknList))
		return err
	case "wssize":
		if err := Guard(); err != nil {
			return err
		}
		if val == "on" {
			return mutate(func(b []string) ([]string, error) {
				out := wssAdd(b)
				if !hasLine(out, wssLine) {
					return nil, fmt.Errorf("не удалось добавить блок --wssize: в стратегии нет ни одного профиля")
				}
				return out, nil
			})
		}
		return mutate(func(b []string) ([]string, error) { out, _ := DropProfiles(b, wssRx, nil); return out, nil })
	}
	return fmt.Errorf("неизвестная настройка")
}

// ---------------- raw editor + nochange ----------------

func GetOpt() string { return Join(LoadBody()) }

// SetRaw saves a hand-edited strategy (nfqws_opt_set). Router paths are converted on the fly.
func SetRaw(content string) error {
	if !Installed() {
		return ErrNotInstalled
	}
	content = NormalizePaths(strings.ReplaceAll(content, "\r", ""))
	if strings.Contains(content, "'") {
		return fmt.Errorf("одинарные кавычки ' в стратегии нельзя")
	}
	if !strings.Contains(content, "--") {
		return fmt.Errorf("в стратегии нет ни одного параметра --… — сохранение отменено")
	}
	// accept a whole router UCI block pasted as-is
	if i := strings.Index(content, "option NFQWS_OPT '"); i >= 0 {
		content = content[i+len("option NFQWS_OPT '"):]
		if k := strings.Index(content, "'"); k >= 0 {
			content = content[:k]
		}
	}
	app.Update(func(s *app.Settings) { s.FlowsealName = "" })
	return mutateRaw(func([]string) ([]string, error) { return Lines(content), nil })
}

func SetNochange(on bool) error {
	body := LoadBody()
	if on {
		if !Nochange(Join(body)) {
			body = append([]string{"#nochange"}, body...)
		}
	} else {
		body = StripNochange(body)
		if Nochange(Join(body)) {
			return fmt.Errorf("пометка #nochange стоит внутри другой строки — уберите её вручную в редакторе стратегии")
		}
	}
	return SaveBody(body)
}

// ExportRouter returns the strategy in OpenWrt form, ready to paste into /etc/config/zapret.
func ExportRouter() string {
	s := app.S()
	return fmt.Sprintf("\toption NFQWS_PORTS_TCP '%s'\n\toption NFQWS_PORTS_UDP '%s'\n\toption NFQWS_OPT '\n%s\n'\n",
		s.PortsTCP, s.PortsUDP, RouterPaths(Join(LoadBody())))
}

func sortedKeys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
