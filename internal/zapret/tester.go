package zapret

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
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

// Strategy tester — port of do_test_run / do_autobest: every candidate is applied in turn, winws
// restarts and a set of blocked sites is fetched; results are ranked by sites opened.

const (
	suiteURL     = "https://raw.githubusercontent.com/hyperion-cs/dpi-checkers/refs/heads/main/ru/tcp-16-20/suite.v2.json"
	testParallel = 8
)

var staticURLs = [][2]string{
	{"gosuslugi.ru", "https://www.gosuslugi.ru"}, {"esia.gosuslugi.ru", "https://esia.gosuslugi.ru"},
	{"nalog.ru", "https://nalog.ru"}, {"lkfl2.nalog.ru", "https://lkfl2.nalog.ru"}, {"rutube.ru", "https://rutube.ru"},
	{"ntc.party", "https://ntc.party/"}, {"instagram.com", "https://instagram.com"}, {"facebook.com", "https://facebook.com"},
	{"rutracker.org", "https://rutracker.org"}, {"nnmclub.to", "https://nnmclub.to"}, {"rutor.info", "https://rutor.info"},
	{"openwrt.org", "https://openwrt.org"}, {"discord.com", "https://discord.com"}, {"x.com", "https://x.com"},
	{"forum.ru-board.com", "https://forum.ru-board.com"}, {"play.google.com", "https://play.google.com"},
	{"downloads.openwrt.org", "https://downloads.openwrt.org"},
	{"githubusercontent.com", "https://raw.githubusercontent.com/StressOzz/Zapret-Manager/refs/heads/main/Zapret-Manager.sh"},
}

var ytDomains = strings.Fields(`youtu.be youtube.com i.ytimg.com i9.ytimg.com yt3.ggpht.com yt4.ggpht.com googleapis.com
jnn-pa.googleapis.com googleusercontent.com signaler-pa.youtube.com youtubei.googleapis.com manifest.googlevideo.com
yt3.googleusercontent.com rr4---sn-4g5e6nze.googlevideo.com rr4---sn-5go7yner.googlevideo.com rr4---sn-q4flrnsl.googlevideo.com
rr5---sn-n8v7knez.googlevideo.com rr2---sn-q4fl6ndl.googlevideo.com rr1---sn-q4fl6n6y.googlevideo.com rr1---sn-aj5go5-53.googlevideo.com
rr1---sn-4axm-n8vs.googlevideo.com rr14---sn-n8v7kn7r.googlevideo.com rr16---sn-axq7sn76.googlevideo.com rr4---sn-jvhnu5g-c35d.googlevideo.com
rr1---sn-8ph2xajvh-5xge.googlevideo.com rr1---sn-xguxaxjvh-gufl.googlevideo.com rr1---sn-gvnuxaxjvh-jx3z.googlevideo.com
rr1---sn-gvnuxaxjvh-jx3l.googlevideo.com rr1---sn-gvnuxaxjvh-o8ge.googlevideo.com rr5---sn-gvnuxaxjvh-n8vk.googlevideo.com
rr10---sn-gvnuxaxjvh-304z.googlevideo.com rr12---sn-gvnuxaxjvh-bvwz.googlevideo.com rr3---sn-ug5onuxaxjvh-n8v6.googlevideo.com
rr1---sn-ug5onuxaxjvh-p5ge.googlevideo.com rr1---sn-ug5onuxaxjvh-p3ul.googlevideo.com rr1---sn-ug5onuxaxjvh-n8v6.googlevideo.com
rr1---sn-u5uuxaxjvhg0-ocje.googlevideo.com`)

var TestModes = []string{"v", "flowseal", "v_flowseal", "youtube", "current", "domain", "custom", "custom_yt", "gvonly"}

func TestDir() string        { return app.P("state", "test") }
func customTestFile() string { return app.P("state", "custom_test.txt") }

type Target struct{ Name, URL string }

type RunResult struct {
	Name  string            `json:"name"`
	OK    int               `json:"ok"`
	Total int               `json:"total"`
	Fails []string          `json:"fails"`
	Whys  map[string]string `json:"whys,omitempty"` // per-host failure cause for ip/dns fails only: host -> "ip"|"dns"
	Ctrl  bool              `json:"control,omitempty"`
}

type TestResults struct {
	Mode    string      `json:"mode"` // the results key: base mode plus addon suffixes (youtube_ipid_gv5)
	At      int64       `json:"at"`
	Domains []string    `json:"domains"`
	Extra   string      `json:"extra,omitempty"` // human-readable addons of the run: "ipid gv5"
	Items   []RunResult `json:"items"`
	Stopped bool        `json:"stopped"`
	targets []Target
}

func resultsPath(mode string) string { return filepath.Join(TestDir(), "results_"+mode+".json") }

func LoadResults(mode string) *TestResults {
	var r TestResults
	b, err := os.ReadFile(resultsPath(mode))
	if err != nil || json.Unmarshal(b, &r) != nil {
		return nil
	}
	return &r
}

func saveResults(r *TestResults) {
	_ = os.MkdirAll(TestDir(), 0o755)
	b, _ := json.MarshalIndent(r, "", " ")
	_ = app.WriteFileAtomic(resultsPath(r.Mode), b)
}

func ClearResults(mode string) {
	if mode == "" || mode == "all" {
		app.Remove(TestDir())
		return
	}
	app.Remove(resultsPath(mode))
}

func BlockedTargets(ctx context.Context) []Target {
	var out []Target
	for _, u := range staticURLs {
		out = append(out, Target{u[0], u[1]})
	}
	if b, err := app.Fetch(ctx, suiteURL, 15*time.Second); err == nil {
		var suite []struct {
			ID   string `json:"id"`
			Host string `json:"host"`
		}
		if json.Unmarshal(b, &suite) != nil {
			var wrap struct {
				Items []struct {
					ID   string `json:"id"`
					Host string `json:"host"`
				} `json:"items"`
			}
			_ = json.Unmarshal(b, &wrap)
			suite = wrap.Items
		}
		for _, s := range suite {
			if s.Host == "" {
				continue
			}
			h := s.Host
			if !strings.HasPrefix(h, "http") {
				h = "https://" + h
			}
			out = append(out, Target{s.ID, h})
		}
	}
	return out
}

func YoutubeTargets() []Target {
	var out []Target
	for _, d := range ytDomains {
		out = append(out, Target{d, "https://" + d + "/"})
	}
	return out
}

// GVideoTargets are the googlevideo.com subset of the YouTube targets — the only
// hosts the gvonly test mode checks (router: "только на серверах googlevideo.com").
func GVideoTargets() []Target {
	var out []Target
	for _, t := range YoutubeTargets() {
		if strings.Contains(t.Name, "googlevideo.com") {
			out = append(out, t)
		}
	}
	return out
}

var domainRx = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// ParseDomains validates a user list for the "domain" test mode (max 30).
func ParseDomains(s string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, d := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' || r == '\t' }) {
		h := strings.ToLower(d)
		h = regexp.MustCompile(`^[a-zA-Z]+://`).ReplaceAllString(h, "")
		if i := strings.IndexAny(h, "/?#"); i >= 0 {
			h = h[:i]
		}
		if !domainRx.MatchString(h) {
			return nil, fmt.Errorf("не похоже на домен: %s", d)
		}
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
		if len(out) >= 30 {
			break
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("введите хотя бы один домен")
	}
	return out, nil
}

// classifyFail sorts a failed fetch into the router tester's cause buckets
// (_test_check_url over curl exit codes): "dns" — the name does not resolve
// (curl 6); "ip" — the address does not answer at connect time (curl 7, and
// connect timeouts); "dpi" — everything later: resets, TLS and read timeouts
// after the connection is up. Only ip/dns are reported per host: they mean the
// block sits at the address/DNS level, where desync has nothing to work on.
func classifyFail(err error) string {
	var de *net.DNSError
	if errors.As(err, &de) {
		return "dns"
	}
	var oe *net.OpError
	if errors.As(err, &oe) && oe.Op == "dial" {
		return "ip"
	}
	return "dpi"
}

// checkURL mirrors `curl -sL --connect-timeout 4 --max-time 6 --range 0-65535`: any completed
// HTTP response counts as reachable; DPI resets / handshake timeouts count as blocked.
// On failure it also returns the cause bucket from classifyFail.
func checkURL(ctx context.Context, u string) (bool, string) {
	tr := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 4 * time.Second}).DialContext,
		TLSHandshakeTimeout: 5 * time.Second,
		DisableKeepAlives:   true,
		ForceAttemptHTTP2:   true,
		TLSClientConfig:     &tls.Config{},
		Proxy:               nil,
	}
	defer tr.CloseIdleConnections()
	cl := &http.Client{Transport: tr, Timeout: 6 * time.Second}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return false, "dpi"
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) curl/8.0")
	req.Header.Set("Range", "bytes=0-65535")
	resp, err := cl.Do(req)
	if err != nil {
		return false, classifyFail(err)
	}
	defer resp.Body.Close()
	_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 65536))
	if err == nil || err == io.EOF {
		return true, ""
	}
	return false, "dpi"
}

// CheckAll fetches targets with limited parallelism. whys carries the cause
// bucket for the ip/dns failures only (router: the detail file's whys field).
func CheckAll(ctx context.Context, ts []Target) (ok int, fails []string, whys map[string]string) {
	var mu sync.Mutex
	sem := make(chan struct{}, testParallel)
	var wg sync.WaitGroup
	whys = map[string]string{}
	for _, t := range ts {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(t Target) {
			defer wg.Done()
			defer func() { <-sem }()
			good, why := checkURL(ctx, t.URL)
			mu.Lock()
			if good {
				ok++
			} else {
				fails = append(fails, t.Name)
				if why == "ip" || why == "dns" {
					whys[t.Name] = why
				}
			}
			mu.Unlock()
		}(t)
	}
	wg.Wait()
	sort.Strings(fails)
	return ok, fails, whys
}

// ipdnsVerdict reports whether a run's failures are dominated by ip/dns causes
// (at least two such failures and at least half of all failures): the block is
// at the address level and no strategy will open the sites.
func ipdnsVerdict(whys map[string]string, fails int) bool {
	return len(whys) >= 2 && len(whys)*2 >= fails
}

const ipdnsVerdictLine = "Похоже на блокировку по IP/DNS — zapret тут не поможет: сайты не открываются по адресу или по DNS, а не из-за DPI"

// ---------------- test addons: ipid / gVideo (router: _test_yt_pick, _test_vkey) ----------------

// testExtra is a parsed addons selection for the youtube/custom_yt tests and
// the gvonly base pick. GvAll is the "gvall" meta-addon: the whole series, one
// full run per gVideo variant (RunTestAll).
type testExtra struct {
	Ipid bool
	Gv   int // 0 = no gVideo addon
	GvAll bool
	Base string // gvonly only: "none" (default) or a Yv strategy name
}

var gvTokRx = regexp.MustCompile(`^gv([0-9]+)$`)

// ParseTestExtra validates an addons string (router: test_action suffix
// parsing). Tokens are space/comma separated: ipid, gvN, gvall for
// youtube/custom_yt; ipid plus a base (none|YvNN) for gvonly. "-" is the
// explicit "no addons" marker.
func ParseTestExtra(mode, extra string) (testExtra, error) {
	if extra == "-" {
		extra = ""
	}
	x := testExtra{Base: "none"}
	fields := strings.FieldsFunc(extra, func(r rune) bool { return r == ' ' || r == ',' || r == '\t' })
	if mode == "gvonly" {
		base := ""
		for _, tok := range fields {
			switch {
			case tok == "ipid":
				x.Ipid = true
			case tok == "none":
				base = "none"
			case strings.HasPrefix(tok, "Yv") && isNumber(tok[2:]):
				base = tok
			default:
				return x, fmt.Errorf("неизвестные дополнения теста")
			}
		}
		if len(fields) > 0 && base == "" {
			return x, fmt.Errorf("выберите стратегию YouTube, к которой подбирать gVideo")
		}
		if base != "" {
			x.Base = base
		}
		if x.Base == "none" {
			x.Ipid = false // router: base none forces ipid off (_test_gvo_pick)
		} else if app.Exists(youtubeFile()) && youtubeBlock(x.Base) == nil {
			return x, fmt.Errorf("стратегии %s нет в списке YouTube", x.Base)
		}
		return x, nil
	}
	if mode != "youtube" && mode != "custom_yt" {
		if len(fields) > 0 {
			return x, fmt.Errorf("у этого теста нет дополнений")
		}
		return x, nil
	}
	gvs := 0
	for _, tok := range fields {
		switch {
		case tok == "ipid":
			x.Ipid = true
		case tok == "gvall":
			x.GvAll = true
			gvs++
		case gvTokRx.MatchString(tok):
			x.Gv = atoi(gvTokRx.FindStringSubmatch(tok)[1])
			gvs++
		default:
			return x, fmt.Errorf("неизвестные дополнения теста")
		}
	}
	if gvs > 1 {
		return x, fmt.Errorf("выберите один вариант gVideo")
	}
	if x.Gv > 0 && app.Exists(gvideoFile()) && !gvideoValid(x.Gv) {
		return x, fmt.Errorf("варианта gVideo%d нет в списке — обновите список на вкладке YouTube", x.Gv)
	}
	return x, nil
}

// resolveExtra applies the extra-string conventions of the test entry points:
// "" with no explicit choice takes the standing selection for youtube/custom_yt
// (router: _test_yt_pick default), "-" forces no addons.
func resolveExtra(mode, extra string) (testExtra, error) {
	if extra == "-" {
		return ParseTestExtra(mode, "")
	}
	if extra == "" && (mode == "youtube" || mode == "custom_yt") {
		s := app.S()
		return testExtra{Ipid: s.Ipid == "on", Gv: s.GVideo}, nil
	}
	return ParseTestExtra(mode, extra)
}

// testKey builds the results key (router: _test_vkey): base[_ipid][_gvN].
// Results are stored per key, like the router's results_<key>.txt files.
func testKey(base string, x testExtra) string {
	k := base
	if x.Ipid {
		k += "_ipid"
	}
	if x.Gv > 0 {
		k += "_gv" + strconv.Itoa(x.Gv)
	}
	return k
}

// parseTestKey splits a results key back into base mode and addons
// (router: _test_key_yx).
func parseTestKey(key string) (string, testExtra, bool) {
	var x testExtra
	rest := key
	if i := strings.LastIndex(rest, "_gv"); i >= 0 && isNumber(rest[i+3:]) {
		x.Gv = atoi(rest[i+3:])
		rest = rest[:i]
	}
	if strings.HasSuffix(rest, "_ipid") {
		x.Ipid = true
		rest = strings.TrimSuffix(rest, "_ipid")
	}
	for _, m := range TestModes {
		if rest == m {
			return rest, x, true
		}
	}
	return "", x, false
}

// TestKeys enumerates every results key the panel can ask for
// (router: _test_keys).
func TestKeys() []string {
	var out []string
	for _, m := range TestModes {
		if m == "youtube" || m == "custom_yt" {
			out = append(out, m, m+"_ipid")
			for _, n := range GVideoIDs() {
				out = append(out, fmt.Sprintf("%s_gv%d", m, n), fmt.Sprintf("%s_ipid_gv%d", m, n))
			}
			continue
		}
		out = append(out, m)
	}
	return out
}

// TestKeyOK reports whether key is a well-formed results key.
func TestKeyOK(key string) bool {
	_, _, ok := parseTestKey(key)
	return ok
}

// extraLabel renders an addons selection the way the user picks it: "ipid gv5".
func extraLabel(x testExtra) string {
	var p []string
	if x.Ipid {
		p = append(p, "ipid")
	}
	if x.GvAll {
		p = append(p, "gvall")
	} else if x.Gv > 0 {
		p = append(p, "gv"+strconv.Itoa(x.Gv))
	}
	return strings.Join(p, " ")
}

// extraArg renders an addons selection as a RunTest extra argument; the empty
// selection becomes "-" so a series run never falls back to the standing pick.
func extraArg(x testExtra) string {
	if l := extraLabel(x); l != "" {
		return l
	}
	return "-"
}

// ipidTestWrap appends --ip-id=zero at the end of every TCP profile of a block
// that carries no --ip-id= yet (router: _test_ipid_add, the textual test wrap).
func ipidTestWrap(lines []string) []string {
	var out []string
	var seg []string
	flush := func() {
		tcp, has := false, false
		for _, l := range seg {
			t := strings.TrimSpace(l)
			if strings.HasPrefix(t, "--filter-tcp=") {
				tcp = true
			}
			if strings.HasPrefix(t, "--ip-id=") {
				has = true
			}
		}
		out = append(out, seg...)
		if tcp && !has {
			out = append(out, ipidLine)
		}
		seg = nil
	}
	for _, l := range lines {
		if l == "--new" {
			flush()
			out = append(out, l)
			continue
		}
		seg = append(seg, l)
	}
	flush()
	return out
}

// gvTestWrap prepends the #gvideoN block to a candidate (router: _test_gv_wrap).
func gvTestWrap(lines []string, n int) []string {
	blk := gvideoBlockLines(n)
	if blk == nil {
		return lines
	}
	out := append([]string{}, blk...)
	out = append(out, "--new")
	return append(out, lines...)
}

// wrapCandidates applies the selected addons to every candidate block of a
// youtube/custom_yt test: the ipid textual wrap first, the gVideo block
// prepended last (router: the run loop wraps in the same order).
func wrapCandidates(blocks []Block, x testExtra) []Block {
	if !x.Ipid && x.Gv == 0 {
		return blocks
	}
	out := make([]Block, len(blocks))
	for i, b := range blocks {
		lines := b.Lines
		if x.Ipid {
			lines = ipidTestWrap(lines)
		}
		if x.Gv > 0 {
			lines = gvTestWrap(lines, x.Gv)
		}
		out[i] = Block{Name: b.Name, Lines: lines}
	}
	return out
}

func candidates(ctx context.Context, mode string, x testExtra, j *app.Job) ([]Block, error) {
	var text string
	addV := func() {
		for _, n := range VIds() {
			text += Join(StrategyV(n)) + "\n"
		}
	}
	addFS := func() error {
		if !app.Exists(flowsealFile()) {
			if err := DownloadFlowseal(j); err != nil {
				return err
			}
		}
		text += app.ReadText(flowsealFile()) + "\n"
		return nil
	}
	switch mode {
	case "v":
		addV()
	case "flowseal":
		if err := addFS(); err != nil {
			return nil, err
		}
	case "v_flowseal", "domain":
		if err := addFS(); err != nil {
			j.Say("!! Flowseal не скачался — проверяем только %s", VRangeLabel())
		}
		addV()
	case "youtube":
		if !app.Exists(youtubeFile()) {
			if err := DownloadYoutube(ctx, j); err != nil {
				return nil, err
			}
		}
		text += app.ReadText(youtubeFile())
	case "custom", "custom_yt":
		text += NormalizePaths(app.ReadText(customTestFile()))
	case "gvonly":
		if !app.Exists(gvideoFile()) {
			if err := DownloadGVideo(ctx, j); err != nil {
				return nil, err
			}
		}
		if x.Base != "" && x.Base != "none" {
			// a YouTube base strategy is chosen: candidates are the base alone
			// ("без gVideo") and the base with each #gvideoN block prepended
			// (router: _test_build_candidates gvonly with ZT_GVB=YvN)
			if !app.Exists(youtubeFile()) {
				if err := DownloadYoutube(ctx, j); err != nil {
					return nil, err
				}
			}
			base := findBlock(app.ReadText(youtubeFile()), x.Base)
			if len(base) == 0 {
				return nil, fmt.Errorf("стратегии %s нет в списке YouTube", x.Base)
			}
			if x.Ipid {
				base = ipidTestWrap(base)
			}
			out := []Block{{Name: "без gVideo", Lines: base}}
			for _, n := range GVideoIDs() {
				if blk := gvideoBlockLines(n); blk != nil {
					lines := append([]string{}, blk...)
					lines = append(lines, "--new")
					lines = append(lines, base...)
					out = append(out, Block{Name: fmt.Sprintf("gVideo%d", n), Lines: lines})
				}
			}
			return out, nil
		}
		// each gVideo variant alone, without a YouTube base (router: _test_build_candidates
		// gvonly with ZT_GVB=none — the candidate body is the #gvideoN block itself)
		var out []Block
		for _, n := range GVideoIDs() {
			if blk := gvideoBlockLines(n); blk != nil {
				out = append(out, Block{Name: fmt.Sprintf("gVideo%d", n), Lines: blk})
			}
		}
		return out, nil
	}
	blocks := SplitBlocks(text, reHash)
	if mode != "youtube" && mode != "custom" && mode != "custom_yt" {
		var keep []Block
		for _, b := range blocks {
			if !strings.HasPrefix(b.Name, "Y") {
				keep = append(keep, b)
			}
		}
		blocks = keep
	}
	if mode == "youtube" || mode == "custom_yt" {
		if x.Gv > 0 {
			if !app.Exists(gvideoFile()) {
				if err := DownloadGVideo(ctx, j); err != nil {
					return nil, err
				}
			}
			if gvideoBlockLines(x.Gv) == nil {
				return nil, fmt.Errorf("варианта gVideo%d нет в списке — обновите список на вкладке YouTube", x.Gv)
			}
		}
		blocks = wrapCandidates(blocks, x)
	}
	return blocks, nil
}

var testMu sync.Mutex

// RunTest executes a test job; mode as in the router panel. extra carries the
// addons selection for youtube/custom_yt ("", "-" or tokens — see
// resolveExtra); results are saved under the addon key (testKey). Returns
// results (also saved).
func RunTest(j *app.Job, mode string, domains []string, extra string) (*TestResults, error) {
	testMu.Lock()
	defer testMu.Unlock()
	ctx := j.Ctx()
	if !Installed() {
		return nil, ErrNotInstalled
	}
	if err := checkLaunchPolicy(); err != nil {
		return nil, err
	}
	x, err := resolveExtra(mode, extra)
	if err != nil {
		return nil, err
	}
	if x.GvAll {
		return nil, fmt.Errorf("gvall — это серия прогонов, а не один тест")
	}
	key := mode
	if mode == "youtube" || mode == "custom_yt" {
		key = testKey(mode, x)
	}
	res := &TestResults{Mode: key, At: time.Now().Unix(), Extra: extraLabel(x)}
	defer saveResults(res)

	var targets []Target
	switch mode {
	case "youtube", "custom_yt":
		targets = YoutubeTargets()
	case "gvonly":
		if x.Base != "" && x.Base != "none" {
			targets = YoutubeTargets()
		} else {
			targets = GVideoTargets()
		}
	case "domain":
		for _, d := range domains {
			targets = append(targets, Target{d, "https://" + d + "/"})
		}
	default:
		j.Say("==> Собираем список сайтов")
		targets = BlockedTargets(ctx)
	}
	for _, t := range targets {
		res.Domains = append(res.Domains, t.Name)
	}
	res.targets = targets

	if mode == "current" {
		AddGPDomains()
		_ = RefreshExclude(ctx)
		j.Say("==> Проверяем текущую стратегию, ничего не меняя")
		if err := Restart(); err != nil {
			return res, err
		}
		time.Sleep(time.Second)
		j.Say("==> Заблокированные сайты: %d", len(targets))
		ok, fails, whys := CheckAll(ctx, targets)
		res.Items = append(res.Items, RunResult{Name: "Заблокированные сайты", OK: ok, Total: len(targets), Fails: fails, Whys: whys})
		j.Say("   результат: %d из %d", ok, len(targets))
		if j.Stopped() {
			res.Stopped = true
			return res, nil
		}
		yt := YoutubeTargets()
		j.Say("==> YouTube: %d адресов", len(yt))
		ok, fails, whys = CheckAll(ctx, yt)
		res.Items = append(res.Items, RunResult{Name: "YouTube", OK: ok, Total: len(yt), Fails: fails, Whys: whys})
		j.Say("   результат: %d из %d", ok, len(yt))
		j.Say("==> Готово")
		return res, nil
	}

	backupBody := app.ReadText(bodyPath())
	backupSet := app.S()
	_ = app.WriteText(app.P("state", "strategy_test.backup"), backupBody)
	restore := func() {
		_ = app.WriteText(bodyPath(), backupBody)
		app.Update(func(s *app.Settings) {
			s.PortsTCP, s.PortsUDP, s.ZapretEnabled = backupSet.PortsTCP, backupSet.PortsUDP, backupSet.ZapretEnabled
		})
		_ = Restart()
		app.Remove(app.P("state", "strategy_test.backup"))
	}
	defer restore()
	AddGPDomains()
	_ = RefreshExclude(ctx)

	j.Say("==> Собираем стратегии")
	blocks, err := candidates(ctx, mode, x, j)
	if err != nil {
		return res, err
	}
	if len(blocks) == 0 {
		return res, fmt.Errorf("не удалось собрать ни одной стратегии")
	}
	j.Say("==> Стратегий: %d, адресов: %d", len(blocks), len(targets))
	if mode == "youtube" || mode == "custom_yt" {
		if lbl := extraLabel(x); lbl != "" {
			j.Say("==> Дополнения к каждой стратегии: %s", lbl)
		}
	}
	if mode == "gvonly" && x.Base != "" && x.Base != "none" {
		j.Say("==> Основа: %s — подбираем gVideo к ней по всем адресам YouTube", x.Base)
	}

	j.Say("==> Контрольный тест: Zapret выключен")
	osx.ProcStop(ProcName)
	time.Sleep(500 * time.Millisecond)
	ok, fails, whys := CheckAll(ctx, targets)
	res.Items = append(res.Items, RunResult{Name: "Контрольный тест (Zapret выключен)", OK: ok, Total: len(targets), Fails: fails, Whys: whys, Ctrl: true})
	j.Say("   результат: %d из %d", ok, len(targets))
	if ipdnsVerdict(whys, len(fails)) {
		j.Say("==> %s", ipdnsVerdictLine)
	}

	app.Update(func(s *app.Settings) { s.ZapretEnabled = true })
	for i, b := range blocks {
		if j.Stopped() {
			break
		}
		j.Say("==> [%d/%d] %s", i+1, len(blocks), b.Name)
		_ = app.WriteText(bodyPath(), Join(b.Lines)+"\n")
		if err := Restart(); err != nil {
			j.Say("   !! winws не запустился: %v", err)
			res.Items = append(res.Items, RunResult{Name: b.Name, OK: 0, Total: len(targets), Fails: []string{"winws не запустился"}})
			continue
		}
		time.Sleep(600 * time.Millisecond)
		ok, fails, whys := CheckAll(ctx, targets)
		res.Items = append(res.Items, RunResult{Name: b.Name, OK: ok, Total: len(targets), Fails: fails, Whys: whys})
		j.Say("   результат: %d из %d", ok, len(targets))
		saveResults(res)
	}
	if j.Stopped() {
		res.Stopped = true
		j.Say("==> Тест остановлен, возвращаем настройки")
	} else {
		j.Say("==> Тест завершён, возвращаем настройки")
	}
	sort.SliceStable(res.Items, func(a, b int) bool {
		if res.Items[a].Ctrl != res.Items[b].Ctrl {
			return res.Items[a].Ctrl
		}
		return res.Items[a].OK > res.Items[b].OK
	})
	if best := BestOf(res); best != nil {
		j.Say("==> Лучшая: %s → %d/%d", best.Name, best.OK, best.Total)
		if ipdnsVerdict(best.Whys, len(best.Fails)) {
			j.Say("==> %s", ipdnsVerdictLine)
		}
	}
	j.Say("==> Готово: настройки возвращены")
	return res, nil
}

// RunTestAll runs the gvall series (router: _test_run_gvall): the
// youtube/custom_yt test once without gVideo and then once per gVideo variant,
// each saved under its own key; ipid, if selected, applies to every run. The
// series stops on the first failed or stopped run.
func RunTestAll(j *app.Job, mode string, domains []string, extra string) (*TestResults, error) {
	x, err := ParseTestExtra(mode, extra)
	if err != nil {
		return nil, err
	}
	if !x.GvAll {
		return RunTest(j, mode, domains, extra)
	}
	ctx := j.Ctx()
	if !app.Exists(gvideoFile()) {
		_ = DownloadGVideo(ctx, j) // best effort: without the list the series is a single run
	}
	variants := []testExtra{{Ipid: x.Ipid}}
	for _, n := range GVideoIDs() {
		variants = append(variants, testExtra{Ipid: x.Ipid, Gv: n})
	}
	var last *TestResults
	for i, v := range variants {
		if j.Stopped() {
			break
		}
		j.Say("==> Серия gVideo: прогон %d из %d (%s)", i+1, len(variants), extraArg(v))
		r, err := RunTest(j, mode, domains, extraArg(v))
		if err != nil {
			return r, err
		}
		last = r
	}
	return last, nil
}

// TestApply applies a finished youtube/custom_yt test result for real
// (router: test_apply): the addons recorded in the results key become the
// standing ipid/gVideo selections, then the chosen strategy is set. On failure
// the previous selections are restored. Returns the applied addons label.
func TestApply(key, name string) (string, error) {
	base, x, ok := parseTestKey(key)
	if !ok {
		return "", fmt.Errorf("неизвестный тест: %s", key)
	}
	if base != "youtube" && base != "custom_yt" {
		return "", fmt.Errorf("этот тест применяется обычным способом")
	}
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, "\n\r") {
		return "", fmt.Errorf("не выбрана стратегия")
	}
	if !Installed() {
		return "", ErrNotInstalled
	}
	if err := Guard(); err != nil {
		return "", err
	}
	if x.Gv > 0 && gvideoBlockLines(x.Gv) == nil {
		return "", fmt.Errorf("варианта gVideo%d больше нет в списке", x.Gv)
	}
	var blk []string
	if base == "youtube" {
		if youtubeBlock(name) == nil {
			return "", fmt.Errorf("стратегии %s больше нет в списке YouTube", name)
		}
	} else {
		b := findBlock(NormalizePaths(app.ReadText(customTestFile())), name)
		if len(b) == 0 {
			return "", fmt.Errorf("стратегии «%s» уже нет в вашем списке", name)
		}
		blk = b[1:]
		if x.Ipid {
			blk = ipidTestWrap(blk)
		}
	}
	old := app.S()
	ipidWant := ""
	if x.Ipid {
		ipidWant = "on"
	}
	app.Update(func(s *app.Settings) { s.GVideo, s.Ipid = x.Gv, ipidWant })
	var err error
	if base == "youtube" {
		err = SetYoutube(name)
	} else {
		err = SetRaw(Join(blk) + "\n")
	}
	if err != nil {
		app.Update(func(s *app.Settings) { s.GVideo, s.Ipid = old.GVideo, old.Ipid })
		return "", err
	}
	return extraLabel(x), nil
}

func BestOf(r *TestResults) *RunResult {
	var best *RunResult
	for i := range r.Items {
		it := &r.Items[i]
		if it.Ctrl {
			continue
		}
		if best == nil || it.OK > best.OK {
			best = it
		}
	}
	return best
}

// RecoverTest restores the strategy if the manager died mid-test (_test_recover).
func RecoverTest() {
	p := app.P("state", "strategy_test.backup")
	if !app.Exists(p) || app.GetJob("strategy_test") != nil {
		return
	}
	if err := app.CopyFile(p, bodyPath()); err != nil {
		app.Logf("zapret: не удалось восстановить стратегию: %v", err)
		return
	}
	app.Remove(p)
	// Recovery is data-only. routing.Boot will start the restored
	// strategy after it has published a fresh, complete policy.
}

// ---------------- custom strategies for the test (/root/custom_test.txt) ----------------

func CustomTest() string { return app.ReadText(customTestFile()) }

func SetCustomTest(text string) (int, error) {
	ls := Lines(text)
	if len(ls) == 0 {
		app.Remove(customTestFile())
		return 0, nil
	}
	if !strings.HasPrefix(ls[0], "#") {
		return 0, fmt.Errorf("каждая стратегия начинается со строки #Название — первая строка должна быть такой")
	}
	for _, l := range ls {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "#") && !strings.HasPrefix(l, "--") {
			return 0, fmt.Errorf("строка не похожа на параметр winws (должна начинаться с --): %s", l)
		}
		if strings.Contains(l, "'") {
			return 0, fmt.Errorf("одинарные кавычки ' в стратегиях нельзя")
		}
	}
	blocks := SplitBlocks(Join(ls), reHash)
	for _, b := range blocks {
		if len(b.Lines) < 2 {
			return 0, fmt.Errorf("у стратегии #%s нет ни одного параметра", b.Name)
		}
	}
	return len(blocks), app.WriteText(customTestFile(), NormalizePaths(Join(ls))+"\n")
}

// ---------------- scheduled auto-best ----------------

type AutoLast struct {
	At     int64  `json:"at"`
	Mode   string `json:"mode"`
	Best   string `json:"best"`
	BestOK int    `json:"best_ok"`
	Total  int    `json:"total"`
	CurOK  int    `json:"cur_ok"`
	Cur    string `json:"cur"`
	Result string `json:"result"`
}

var autoKV = app.NewKV("autobest_last")
var autoLogKV = app.NewKV("autobest_log")

// autoLogMax is the autobest journal depth (router: ZA_LOG keeps the last 5).
const autoLogMax = 5

func AutoLastGet() *AutoLast {
	var a AutoLast
	autoKV.Load(&a)
	if a.At == 0 {
		return nil
	}
	return &a
}

// AutoLogGet returns the autobest journal, newest first (last 5 runs across
// restarts — it lives in state, like the router's ZA_LOG file).
func AutoLogGet() []AutoLast {
	var log []AutoLast
	autoLogKV.Load(&log)
	if log == nil {
		return []AutoLast{}
	}
	return log
}

func pushAutoLog(e AutoLast) {
	log := append([]AutoLast{e}, AutoLogGet()...)
	if len(log) > autoLogMax {
		log = log[:autoLogMax]
	}
	_ = autoLogKV.Save(&log)
}

func AutoLastClear() {
	app.Remove(app.P("state", "autobest_last.json"))
	app.Remove(app.P("state", "autobest_log.json"))
}

// autoNeed is the "noticeably better" margin (router: _za_need): 5% of the
// targets, at least 2 sites. Below it a leader counts as measurement noise.
func autoNeed(total int) int {
	n := total * 5 / 100
	if n < 2 {
		n = 2
	}
	return n
}

// worstOf is the candidate's final autobest score: the worst of the three
// runs — the test run itself plus the two leader rechecks.
func worstOf(a, b, c int) int {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}

// findCandidate rebuilds the test candidates and returns the block with the
// given result name (the autobest leader recheck re-runs it).
func findCandidate(j *app.Job, mode, name string) *Block {
	blocks, err := candidates(j.Ctx(), mode, testExtra{}, j)
	if err != nil {
		return nil
	}
	for i := range blocks {
		if blocks[i].Name == name {
			return &blocks[i]
		}
	}
	return nil
}

// recheckLeader applies one candidate block twice more and checks the targets
// each time. The previous body and settings are restored afterwards, exactly
// like RunTest restores them.
func recheckLeader(j *app.Job, b *Block, targets []Target) ([2]int, bool) {
	ctx := j.Ctx()
	backupBody := app.ReadText(bodyPath())
	backupSet := app.S()
	defer func() {
		_ = app.WriteText(bodyPath(), backupBody)
		app.Update(func(s *app.Settings) {
			s.PortsTCP, s.PortsUDP, s.ZapretEnabled = backupSet.PortsTCP, backupSet.PortsUDP, backupSet.ZapretEnabled
		})
		_ = Restart()
	}()
	app.Update(func(s *app.Settings) { s.ZapretEnabled = true })
	var oks [2]int
	for i := 0; i < 2; i++ {
		if j.Stopped() {
			return oks, false
		}
		_ = app.WriteText(bodyPath(), Join(b.Lines)+"\n")
		if err := Restart(); err != nil {
			return oks, false
		}
		time.Sleep(600 * time.Millisecond)
		ok, _, _ := CheckAll(ctx, targets)
		oks[i] = ok
	}
	return oks, true
}

// AutoBest runs the scheduled selection: test, compare with current, apply only if better.
func AutoBest(j *app.Job) error {
	mode := app.S().AutobestMode
	if mode == "" {
		mode = "v_flowseal"
	}
	last := AutoLast{At: time.Now().Unix(), Mode: mode}
	defer func() { _ = autoKV.Save(&last); pushAutoLog(last) }()
	j.Say("==> Автоподбор стратегии: %s", map[string]string{"v": VRangeLabel(), "flowseal": "Flowseal"}[mode]+map[bool]string{true: "v + Flowseal"}[mode == "v_flowseal"])
	if !Installed() {
		last.Result = "error"
		return ErrNotInstalled
	}
	if Guard() != nil {
		j.Say("==> Включено «Не изменять стратегию» (#nochange) — автоподбор ничего не меняет")
		last.Result = "nochange"
		return nil
	}
	cur := ""
	for _, l := range LoadBody() {
		if strings.HasPrefix(l, "#") {
			n := strings.TrimSpace(strings.TrimPrefix(l, "#"))
			if !regexp.MustCompile(`^(udp443|Yv[0-9]+|Dv[0-9]+|Gv[0-9]+.*)$`).MatchString(n) {
				cur = n
				break
			}
		}
	}
	if cur == "" {
		cur = app.S().FlowsealName
	}
	last.Cur = cur
	res, err := RunTest(j, mode, nil, "-")
	if err != nil {
		last.Result = "error"
		return err
	}
	best := BestOf(res)
	if best == nil || res.Stopped {
		j.Say("==> Лучшую стратегию определить не удалось — оставляем текущую")
		last.Result = "none"
		return nil
	}
	last.Best, last.BestOK, last.Total = best.Name, best.OK, best.Total
	// Control-high (router: ZT_CTRL_HIGH): if the sites open without Zapret,
	// changing the strategy is pointless — the traffic may be going via a VPN.
	for i := range res.Items {
		if ct := &res.Items[i]; ct.Ctrl && ct.Total > 0 && ct.OK*100 >= ct.Total*80 {
			j.Say("==> Сайты открываются и без Zapret (%d/%d) — стратегию не меняем", ct.OK, ct.Total)
			last.Result = "ctrl"
			return nil
		}
	}
	// Leader recheck ×2: the candidate's final score is the worst of the three
	// runs, so a lucky one-off result cannot trigger a switch.
	score := best.OK
	if blk := findCandidate(j, mode, best.Name); blk != nil {
		if oks, ok2 := recheckLeader(j, blk, res.targets); ok2 {
			score = worstOf(best.OK, oks[0], oks[1])
			j.Say("==> Перепроверка лидера %s: ещё %d и %d из %d — итоговая оценка (худший из трёх прогонов): %d", best.Name, oks[0], oks[1], len(res.targets), score)
		} else {
			j.Say("==> Перепроверка лидера %s не удалась — оценка по одному прогону: %d", best.Name, score)
		}
	} else {
		j.Say("==> Перепроверка лидера %s не удалась — оценка по одному прогону: %d", best.Name, score)
	}
	last.BestOK = score
	j.Say("==> Проверяем текущую стратегию%s на тех же сайтах", map[bool]string{true: " (" + cur + ")"}[cur != ""])
	ts := res.targets
	cok, _, _ := CheckAll(j.Ctx(), ts)
	last.CurOK = cok
	j.Say("   текущая: %d/%d, лучшая из теста: %s — %d/%d (оценка %d)", cok, len(ts), best.Name, best.OK, best.Total, score)
	if ipdnsVerdict(best.Whys, len(best.Fails)) {
		j.Say("==> %s", ipdnsVerdictLine)
	}
	if score <= cok {
		j.Say("==> Текущая стратегия не хуже — оставляем её")
		last.Result = "kept"
		return nil
	}
	if need := autoNeed(len(ts)); score-cok < need {
		j.Say("==> %s лучше текущей на %d — это в пределах погрешности (нужно не меньше %d). Оставляем текущую; %s можно применить вручную из результатов теста", best.Name, score-cok, need, best.Name)
		last.Result = "close"
		return nil
	}
	if Guard() != nil {
		last.Result = "nochange"
		return nil
	}
	j.Say("==> Применяем %s", best.Name)
	var aerr error
	if m := regexp.MustCompile(`^v([1-9]|10)$`).FindStringSubmatch(best.Name); m != nil {
		aerr = SetV(atoi(m[1]))
	} else {
		aerr = SetFlowseal(best.Name)
	}
	if aerr != nil {
		j.Say("!! Не удалось применить %s — оставлена текущая", best.Name)
		last.Result = "kept"
		return nil
	}
	j.Say("==> Готово: стратегия %s применена", best.Name)
	app.Logf("Автоподбор: применена стратегия %s (оценка %d/%d, было %d)", best.Name, score, best.Total, cok)
	last.Result = "applied"
	return nil
}
