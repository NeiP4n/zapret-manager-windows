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
	"sync/atomic"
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
	Name       string            `json:"name"`
	OK         int               `json:"ok"`
	Total      int               `json:"total"`
	Fails      []string          `json:"fails"`
	Whys       map[string]string `json:"whys,omitempty"` // per-host failure cause: DNS/connect, HTTP status, redirect, timeout, transport
	Ctrl       bool              `json:"control,omitempty"`
	Checked    int               `json:"checked"`
	DurationMS int64             `json:"duration_ms"`
	Error      string            `json:"error,omitempty"`
}

type TestResults struct {
	Mode    string      `json:"mode"` // the results key: base mode plus addon suffixes (youtube_ipid_gv5)
	At      int64       `json:"at"`
	Domains []string    `json:"domains"`
	Extra   string      `json:"extra,omitempty"` // human-readable addons of the run: "ipid gv5"
	Items   []RunResult `json:"items"`
	Stopped bool        `json:"stopped"`
	Error   string      `json:"error,omitempty"`
	targets []Target
	blocks  map[string]Block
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

func saveResults(r *TestResults) error {
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return app.WriteFileAtomic(resultsPath(r.Mode), b)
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

// A strategy wins only for a complete 2xx response from the intended
// endpoint. Do not follow a captive portal or a block-page redirect to
// an unrelated origin. A same-host HTTP -> HTTPS upgrade is permitted.
var strategyProbeTimeout = 6 * time.Second
var errProbeRedirect = errors.New("небезопасное или циклическое перенаправление")

func probeFailure(ctx context.Context, err error) string {
	if errors.Is(ctx.Err(), context.Canceled) {
		return "cancelled"
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, errProbeRedirect) {
		return "redirect"
	}
	// Retain the DNS/connect buckets used by the IP/DNS verdict.
	cause := classifyFail(err)
	if cause == "dns" || cause == "ip" {
		return cause
	}
	var ne net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()) {
		return "timeout"
	}
	return cause
}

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
	cl := &http.Client{Transport: tr, Timeout: strategyProbeTimeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errProbeRedirect
			}
			first, prev := via[0].URL, via[len(via)-1].URL
			if prev.Scheme == "https" && req.URL.Scheme != "https" {
				return errProbeRedirect
			}
			sameOrigin := strings.EqualFold(first.Host, req.URL.Host) && first.Scheme == req.URL.Scheme
			upgrade := first.Scheme == "http" && req.URL.Scheme == "https" &&
				strings.EqualFold(first.Hostname(), req.URL.Hostname()) &&
				(first.Port() == "" || first.Port() == "80") && (req.URL.Port() == "" || req.URL.Port() == "443")
			if !sameOrigin && !upgrade {
				return errProbeRedirect
			}
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return false, probeFailure(ctx, err)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) curl/8.0")
	req.Header.Set("Range", "bytes=0-65535")
	resp, err := cl.Do(req)
	if err != nil {
		return false, probeFailure(ctx, err)
	}
	defer resp.Body.Close()
	if ctx.Err() != nil {
		return false, probeFailure(ctx, ctx.Err())
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return false, "redirect"
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, fmt.Sprintf("http_%d", resp.StatusCode)
	}
	_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 65536))
	if ctx.Err() != nil {
		return false, probeFailure(ctx, ctx.Err())
	}
	if err == nil || err == io.EOF {
		return true, ""
	}
	return false, probeFailure(ctx, err)
}

// CheckAll fetches targets with limited parallelism. whys carries per-host causes.
func CheckAll(ctx context.Context, ts []Target) (ok int, fails []string, whys map[string]string) {
	r := measureTargets(ctx, ts)
	return r.OK, r.Fails, r.Whys
}

// testStoppedMsg is the user-facing text of a test stopped by the user.
// Cancellation is a normal outcome, not a failure.
const testStoppedMsg = "Тест остановлен пользователем"

// restoreFailPrefix marks a failed strategy restoration in finishStrategyTest
// so cancellation normalization never hides a real cleanup error.
const restoreFailPrefix = "не удалось восстановить исходную стратегию"

// cancelErrorText replaces raw Go context errors with a clear Russian text.
func cancelErrorText(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.Canceled) {
		return testStoppedMsg
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "истекло время ожидания"
	}
	return err.Error()
}

func measureTargets(ctx context.Context, ts []Target) RunResult {
	start := time.Now()
	r := RunResult{Total: len(ts), Whys: map[string]string{}}
	var mu sync.Mutex
	sem := make(chan struct{}, testParallel)
	var wg sync.WaitGroup
launch:
	for _, t := range ts {
		select {
		case <-ctx.Done():
			break launch
		case sem <- struct{}{}:
		}
		if ctx.Err() != nil {
			<-sem
			break
		}
		wg.Add(1)
		go func(t Target) {
			defer wg.Done()
			defer func() { <-sem }()
			good, why := checkURL(ctx, t.URL)
			mu.Lock()
			defer mu.Unlock()
			if ctx.Err() != nil {
				return
			}
			r.Checked++
			if good {
				r.OK++
			} else {
				r.Fails = append(r.Fails, t.Name)
				r.Whys[t.Name] = why
			}
		}(t)
	}
	wg.Wait()
	sort.Strings(r.Fails)
	r.DurationMS = time.Since(start).Milliseconds()
	if err := ctx.Err(); err != nil {
		r.Error = cancelErrorText(err)
	}
	return r
}

func waitTest(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return ctx.Err()
	}
}

func probeCandidate(ctx context.Context, name string, targets []Target, prepare func() error, state func() osx.ProcState, wantRunning bool) RunResult {
	r := RunResult{Name: name, Total: len(targets)}
	start := time.Now()
	if err := ctx.Err(); err != nil {
		r.Error = cancelErrorText(err)
		return r
	}
	if err := prepare(); err != nil {
		r.Error = cancelErrorText(err)
		r.DurationMS = time.Since(start).Milliseconds()
		return r
	}
	if err := ctx.Err(); err != nil {
		r.Error = cancelErrorText(err)
		return r
	}
	before := state()
	if before.Running != wantRunning {
		r.Error = "состояние движка не соответствует проверяемому режиму"
		return r
	}
	r = measureTargets(ctx, targets)
	r.Name = name
	r.DurationMS = time.Since(start).Milliseconds()
	after := state()
	if r.Error == "" && (after.Running != wantRunning || before.PID != after.PID || before.Restarts != after.Restarts) {
		r.Error = "движок изменил состояние или перезапустился во время проверки"
	}
	// Older clients rank by OK. Do not expose a partial or invalid run as a winner.
	if r.Error != "" {
		r.OK = 0
	}
	return r
}

func applyTestCandidate(ctx context.Context, b Block) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := app.WriteText(bodyPath(), Join(b.Lines)+"\n"); err != nil {
		return fmt.Errorf("не удалось записать стратегию %s: %w", b.Name, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := Restart(); err != nil {
		return err
	}
	return waitTest(ctx, 600*time.Millisecond)
}

func testEngineState() osx.ProcState { return osx.ProcStatus(ProcName) }
func testEngineRunning() bool        { return testEngineState().Running }

// ipdnsVerdict reports whether a run's failures are dominated by ip/dns causes
// (at least two such failures and at least half of all failures): the block is
// at the address level and no strategy will open the sites.
func ipdnsVerdict(whys map[string]string, fails int) bool {
	n := 0
	for _, why := range whys {
		if why == "ip" || why == "dns" {
			n++
		}
	}
	return n >= 2 && n*2 >= fails
}

const ipdnsVerdictLine = "Похоже на блокировку по IP/DNS — zapret тут не поможет: сайты не открываются по адресу или по DNS, а не из-за DPI"

// ---------------- test addons: ipid / gVideo (router: _test_yt_pick, _test_vkey) ----------------

// testExtra is a parsed addons selection for the youtube/custom_yt tests and
// the gvonly base pick. GvAll is the "gvall" meta-addon: the whole series, one
// full run per gVideo variant (RunTestAll).
type testExtra struct {
	Ipid  bool
	Gv    int // 0 = no gVideo addon
	GvAll bool
	Base  string // gvonly only: "none" (default) or a Yv strategy name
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

// Keep the marker until body, settings and (for a live test) process
// restoration all succeed. The old plain-text marker remains readable.
type strategyTestBackup struct {
	Version  int    `json:"version"`
	Body     string `json:"body"`
	PortsTCP string `json:"ports_tcp"`
	PortsUDP string `json:"ports_udp"`
	Enabled  bool   `json:"enabled"`
}

func strategyTestBackupPath() string { return app.P("state", "strategy_test.backup") }

var strategyTestActive atomic.Bool

func strategyRecoveryPending() bool {
	if strategyTestActive.Load() {
		return false
	}
	_, err := os.Stat(strategyTestBackupPath())
	return !os.IsNotExist(err)
}

// The caller holds testMu. Do not open the launch gate for a pre-existing
// marker, even briefly: the backup must first be durably created.
func beginStrategyTest() error {
	if strategyTestActive.Load() {
		return fmt.Errorf("тест уже выполняется")
	}
	p := strategyTestBackupPath()
	if _, err := os.Stat(p); err == nil {
		return fmt.Errorf("предыдущий тест ещё не восстановлен")
	} else if !os.IsNotExist(err) {
		return err
	}
	body, err := os.ReadFile(bodyPath())
	if err != nil {
		return fmt.Errorf("не удалось сохранить исходную стратегию: %w", err)
	}
	set := app.S()
	b, err := json.Marshal(strategyTestBackup{Version: 1, Body: string(body), PortsTCP: set.PortsTCP, PortsUDP: set.PortsUDP, Enabled: set.ZapretEnabled})
	if err != nil {
		return err
	}
	if err := app.WriteFileAtomic(p, b); err != nil {
		return err
	}
	strategyTestActive.Store(true)
	return nil
}
func restoreStrategyTest(restart func() error) error {
	p := strategyTestBackupPath()
	raw, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	var b strategyTestBackup
	versioned := strings.HasPrefix(strings.TrimSpace(string(raw)), "{")
	if versioned {
		if err := json.Unmarshal(raw, &b); err != nil {
			return err
		}
		if b.Version != 1 {
			return fmt.Errorf("неизвестная версия резервной копии теста")
		}
	} else {
		b.Body = string(raw)
	}
	if err := app.WriteText(bodyPath(), b.Body); err != nil {
		return err
	}
	if versioned {
		if _, err := app.UpdateChecked(func(s *app.Settings) { s.PortsTCP, s.PortsUDP, s.ZapretEnabled = b.PortsTCP, b.PortsUDP, b.Enabled }); err != nil {
			return err
		}
	}
	if restart != nil {
		if err := restart(); err != nil {
			return err
		}
	}
	return os.Remove(p)
}
func finishStrategyTest(j *app.Job, runErr *error, wasRunning bool) {
	defer strategyTestActive.Store(false)
	restoreRuntime := func() error {
		// A test must not start a component that was previously stopped.
		if !wasRunning {
			return osx.ProcStopChecked(ProcName)
		}
		if err := Restart(); err != nil {
			return err
		}
		if !testEngineRunning() && !app.S().DirectAll {
			policyErr := checkLaunchPolicy()
			if !errors.Is(policyErr, errScopeEmpty) && !errors.Is(policyErr, errDirectTrafficMode) {
				return fmt.Errorf("исходный движок не запущен после восстановления")
			}
		}
		return nil
	}
	if err := restoreStrategyTest(restoreRuntime); err != nil {
		strategyTestActive.Store(false)
		stopErr := osx.ProcStopChecked(ProcName)
		*runErr = errors.Join(*runErr, fmt.Errorf(restoreFailPrefix+" (копия сохранена): %w", err), stopErr)
		return
	}
	j.Say("==> Исходные настройки возвращены")
}

var testMu sync.Mutex

// RunTest executes a test job; mode as in the router panel. extra carries the
// addons selection for youtube/custom_yt ("", "-" or tokens — see
// resolveExtra); results are saved under the addon key (testKey). Returns
// results (also saved).
func RunTest(j *app.Job, mode string, domains []string, extra string) (res *TestResults, runErr error) {
	testMu.Lock()
	defer testMu.Unlock()
	ctx := j.Ctx()
	if err := ctx.Err(); err != nil {
		return &TestResults{Mode: mode, At: time.Now().Unix(), Stopped: true}, nil
	}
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
	res = &TestResults{Mode: key, At: time.Now().Unix(), Extra: extraLabel(x)}
	defer func() {
		if errors.Is(ctx.Err(), context.Canceled) {
			res.Stopped = true
			// A user stop is a normal end. Keep real errors and failed
			// strategy restoration visible instead of hiding them.
			restoreFailed := runErr != nil && strings.Contains(runErr.Error(), restoreFailPrefix)
			if runErr == nil || (errors.Is(runErr, context.Canceled) && !restoreFailed) {
				runErr = nil
				res.Error = ""
				j.Say("==> %s", testStoppedMsg)
			}
		}
		if runErr != nil {
			res.Error = runErr.Error()
		}
		if err := saveResults(res); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("не удалось сохранить результаты теста: %w", err))
		}
		if runErr == nil && !res.Stopped && mode != "current" {
			if best := BestOf(res); best != nil {
				j.Say("==> Лучшая: %s → %d/%d", best.Name, best.OK, best.Total)
				if ipdnsVerdict(best.Whys, len(best.Fails)) {
					j.Say("==> %s", ipdnsVerdictLine)
				}
			}
		}
	}()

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

	if err := ctx.Err(); err != nil {
		return res, err
	}
	if len(targets) == 0 {
		return res, fmt.Errorf("нет адресов для проверки")
	}
	if mode == "current" {
		if !testEngineRunning() {
			return res, fmt.Errorf("текущая стратегия не запущена")
		}
		j.Say("==> Проверяем текущую стратегию без перезапуска")
		for _, group := range []struct {
			name    string
			targets []Target
		}{{"Заблокированные сайты", targets}, {"YouTube", YoutubeTargets()}} {
			r := probeCandidate(ctx, group.name, group.targets, func() error { return nil }, testEngineState, true)
			res.Items = append(res.Items, r)
			if err := ctx.Err(); err != nil {
				return res, err
			}
			j.Say("   %s: %d из %d; проверено %d; %d мс", r.Name, r.OK, r.Total, r.Checked, r.DurationMS)
			if r.Error != "" {
				return res, fmt.Errorf("проверка не завершена: %s", r.Error)
			}
		}
		return res, nil
	}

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

	res.blocks = make(map[string]Block, len(blocks))
	seen := map[string]bool{}
	for _, b := range blocks {
		if seen[b.Name] {
			return res, fmt.Errorf("неоднозначное имя стратегии: %s", b.Name)
		}
		seen[b.Name] = true
	}
	if err := ctx.Err(); err != nil {
		return res, err
	}
	wasRunning := testEngineRunning()
	if err := beginStrategyTest(); err != nil {
		return res, err
	}
	defer finishStrategyTest(j, &runErr, wasRunning)
	j.Say("==> Контрольный тест: Zapret выключен")
	if err := osx.ProcStopChecked(ProcName); err != nil {
		return res, err
	}
	if err := waitTest(ctx, 500*time.Millisecond); err != nil {
		return res, err
	}
	control := probeCandidate(ctx, "Контрольный тест (Zapret выключен)", targets, func() error { return nil }, testEngineState, false)
	control.Ctrl = true
	res.Items = append(res.Items, control)
	if err := ctx.Err(); err != nil {
		// Stopped by the user: a normal end, not a broken control test.
		return res, err
	}
	j.Say("   результат: %d из %d; проверено %d; %d мс", control.OK, control.Total, control.Checked, control.DurationMS)
	if control.Error != "" {
		return res, fmt.Errorf("контрольный тест не завершён: %s", control.Error)
	}
	if ipdnsVerdict(control.Whys, len(control.Fails)) {
		j.Say("==> %s", ipdnsVerdictLine)
	}
	if err := ctx.Err(); err != nil {
		return res, err
	}
	if _, err := app.UpdateChecked(func(s *app.Settings) { s.ZapretEnabled = true }); err != nil {
		return res, err
	}
	completed := 0
	for i, b := range blocks {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		j.Say("==> [%d/%d] %s", i+1, len(blocks), b.Name)
		r := probeCandidate(ctx, b.Name, targets, func() error { return applyTestCandidate(ctx, b) }, testEngineState, true)
		res.Items = append(res.Items, r)
		if err := ctx.Err(); err != nil {
			_ = saveResults(res)
			return res, err
		}
		if r.Error != "" {
			j.Say("   !! %s", r.Error)
		} else {
			completed++
			res.blocks[b.Name] = b
			j.Say("   результат: %d из %d; проверено %d; %d мс", r.OK, r.Total, r.Checked, r.DurationMS)
		}
		if err := saveResults(res); err != nil {
			return res, err
		}
		if err := ctx.Err(); err != nil {
			return res, err
		}
	}
	if completed == 0 {
		return res, fmt.Errorf("ни одну стратегию не удалось измерить")
	}
	j.Say("==> Тест завершён, возвращаем настройки")
	sort.SliceStable(res.Items, func(a, b int) bool {
		if res.Items[a].Ctrl != res.Items[b].Ctrl {
			return res.Items[a].Ctrl
		}
		return res.Items[a].OK > res.Items[b].OK
	})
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
			if errors.Is(err, context.Canceled) {
				return r, nil
			}
			return r, err
		}
		last = r
		if j.Stopped() {
			break
		}
	}
	if err := ctx.Err(); err != nil {
		if errors.Is(err, context.Canceled) {
			return last, nil
		}
		return last, err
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
	if r == nil || r.Stopped || r.Error != "" {
		return nil
	}
	var best *RunResult
	for i := range r.Items {
		it := &r.Items[i]
		if it.Ctrl || it.Error != "" || it.Checked != it.Total || it.Total <= 0 || it.OK <= 0 || it.OK > it.Total {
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
	p := strategyTestBackupPath()
	if !app.Exists(p) || strategyTestActive.Load() || app.GetJob("strategy_test") != nil {
		return
	}
	if err := restoreStrategyTest(nil); err != nil {
		app.Logf("zapret: не удалось восстановить стратегию: %v", err)
	}
	// Recovery is data-only. routing.Boot publishes a fresh policy before launch.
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

// Recheck exactly the measured candidate, never a freshly downloaded
// strategy with the same name. Abort on either incomplete measurement.
func recheckLeader(j *app.Job, b Block, targets []Target) (oks [2]int, runErr error) {
	testMu.Lock()
	defer testMu.Unlock()
	ctx := j.Ctx()
	if err := ctx.Err(); err != nil {
		return oks, err
	}
	wasRunning := testEngineRunning()
	if err := beginStrategyTest(); err != nil {
		return oks, err
	}
	defer finishStrategyTest(j, &runErr, wasRunning)
	if _, err := app.UpdateChecked(func(s *app.Settings) { s.ZapretEnabled = true }); err != nil {
		return oks, err
	}
	for i := range oks {
		r := probeCandidate(ctx, b.Name, targets, func() error { return applyTestCandidate(ctx, b) }, testEngineState, true)
		if err := ctx.Err(); err != nil {
			return oks, err
		}
		if r.Error != "" || r.Checked != r.Total {
			return oks, fmt.Errorf("перепроверка лидера не завершена: %s", r.Error)
		}
		oks[i] = r.OK
	}
	return oks, ctx.Err()
}

// verifiedLeaderScore never falls back to one lucky measurement.
func verifiedLeaderScore(ctx context.Context, best RunResult, recheck func() ([2]int, error)) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if best.Error != "" || best.Total <= 0 || best.Checked != best.Total || best.OK <= 0 || best.OK > best.Total {
		return 0, fmt.Errorf("неполная оценка лидера")
	}
	oks, err := recheck()
	if err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if oks[0] < 0 || oks[1] < 0 || oks[0] > best.Total || oks[1] > best.Total {
		return 0, fmt.Errorf("неверная оценка перепроверки")
	}
	return worstOf(best.OK, oks[0], oks[1]), nil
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
		if errors.Is(err, context.Canceled) {
			j.Say("==> %s", testStoppedMsg)
			last.Result = "stopped"
			return nil
		}
		last.Result = "error"
		return err
	}
	if res == nil || res.Stopped || j.Stopped() {
		j.Say("==> %s — текущая стратегия оставлена", testStoppedMsg)
		last.Result = "stopped"
		return nil
	}
	best := BestOf(res)
	if best == nil {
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
	blk, found := res.blocks[best.Name]
	if !found {
		last.Result = "error"
		return fmt.Errorf("нет исходной стратегии для перепроверки лидера")
	}
	score, err := verifiedLeaderScore(j.Ctx(), *best, func() ([2]int, error) { return recheckLeader(j, blk, res.targets) })
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(j.Ctx().Err(), context.Canceled) {
			j.Say("==> %s — стратегия не изменена", testStoppedMsg)
			last.Result = "stopped"
			return nil
		}
		last.Result = "error"
		return fmt.Errorf("перепроверка лидера не удалась — стратегия не изменена: %w", err)
	}
	j.Say("==> Перепроверка лидера %s: итоговая оценка (худший из трёх прогонов): %d", best.Name, score)
	last.BestOK = score
	j.Say("==> Проверяем текущую стратегию%s на тех же сайтах", map[bool]string{true: " (" + cur + ")"}[cur != ""])
	ts := res.targets
	current := probeCandidate(j.Ctx(), cur, ts, func() error { return nil }, testEngineState, true)
	if errors.Is(j.Ctx().Err(), context.Canceled) {
		j.Say("==> %s — стратегия не изменена", testStoppedMsg)
		last.Result = "stopped"
		return nil
	}
	if current.Error != "" || current.Checked != current.Total {
		last.Result = "error"
		return fmt.Errorf("не удалось полностью проверить текущую стратегию: %s", current.Error)
	}
	cok := current.OK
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
	if err := j.Ctx().Err(); err != nil {
		if errors.Is(err, context.Canceled) {
			j.Say("==> %s — стратегия не изменена", testStoppedMsg)
			last.Result = "stopped"
			return nil
		}
		last.Result = "error"
		return err
	}
	j.Say("==> Применяем %s", best.Name)
	var aerr error
	if m := regexp.MustCompile(`^v([1-9]|10)$`).FindStringSubmatch(best.Name); m != nil {
		aerr = SetV(atoi(m[1]))
	} else {
		aerr = SetFlowseal(best.Name)
	}
	if aerr != nil {
		last.Result = "error"
		return fmt.Errorf("не удалось применить %s: %w", best.Name, aerr)
	}
	if !testEngineRunning() {
		last.Result = "error"
		return fmt.Errorf("стратегия сохранена, но движок не запущен")
	}
	j.Say("==> Готово: стратегия %s применена", best.Name)
	app.Logf("Автоподбор: применена стратегия %s (оценка %d/%d, было %d)", best.Name, score, best.Total, cok)
	last.Result = "applied"
	return nil
}
