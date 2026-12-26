package zapret

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

// Traffic-mode scope (1.3.17, the user's second report): in the
// «Только VPN» and «Напрямую» traffic modes the default route is NOT
// Zapret, so a manually started engine must not chew the whole
// traffic with the full strategy — it may process only the explicit
// «Через Zapret» bucket. routing owns the mode and the bucket, so it
// maintains the two scope files below (routing's scope.go); the
// builders here only read them:
//
//   - after a successful publication, no scope files in an unscoped
//     mode permit the full strategy (mode «Только Zapret» or legacy);
//   - before publication, no engine may start in any mode;
//   - scope files present: the strategy shrinks to the bucket —
//     sections are kept only when they select by hostlist/ipset, and
//     their lists are replaced by the scope files;
//   - scope files present but both empty: the bucket is empty, the
//     engine has nothing lawful to do — starting it is refused with
//     errScopeEmpty instead of silently taking all traffic.

// ScopeHostlistPath is the scope file with the bucket's domains.
func ScopeHostlistPath() string { return app.P("state", "zapret-scope-hostlist.txt") }

// ScopeIpsetPath is the scope file with the bucket's IPs/CIDRs.
func ScopeIpsetPath() string { return app.P("state", "zapret-scope-ipset.txt") }

// VPNHostlistExcludePath is the historical path for BOTH protected
// buckets. Scoped builds also need it for partial domain overlaps.
func VPNHostlistExcludePath() string { return app.P("state", "zapret-vpn-hostlist-exclude.txt") }

type policyFailure struct{ err error }

var routingPolicyFailure atomic.Pointer[policyFailure]
var routingPolicyStartMu sync.Mutex

// Process start seam shared by both contours; tests inject failure
// without launching an executable.
var startRoutingProcess = osx.ProcStart

// SetRoutingPolicyError stops both supervised processes before a
// policy update or on failure. Only a complete apply releases the gate.
func SetRoutingPolicyError(err error) {
	if err != nil {
		if stopErr := QuiesceRoutingPolicy(err); stopErr != nil {
			app.Logf("Zapret: %v", stopErr)
		}
		return
	}
	routingPolicyStartMu.Lock()
	defer routingPolicyStartMu.Unlock()
	routingPolicyFailure.Store(nil)
}

// QuiesceRoutingPolicy closes the shared start gate before stopping
// either contour. Routing callers must check the stop acknowledgement
// before changing policy files or activating another route.
func QuiesceRoutingPolicy(reason error) error {
	routingPolicyStartMu.Lock()
	defer routingPolicyStartMu.Unlock()
	if reason == nil {
		return errors.New("не задана причина остановки политики")
	}
	routingPolicyFailure.Store(&policyFailure{err: reason})
	if err := stopBothChecked(); err != nil {
		routingPolicyFailure.Store(&policyFailure{err: errors.Join(reason, err)})
		return err
	}
	return nil
}

// RoutingPolicyFiles describes the exact lists published by routing.
// Empty domain exclusions are intentionally absent; empty positive
// scope files are meaningful and must still exist in a scoped mode.
type RoutingPolicyFiles struct {
	Scoped                                     bool
	ScopeHost, ScopeIP, HostExclude, IPExclude string
}

var appliedPolicy atomic.Pointer[RoutingPolicyFiles]

// SealRoutingPolicy is called while the routing gate is closed, only
// after every checked write. A subsequent missing, truncated or changed
// file must never be treated as an empty exclusion.
func SealRoutingPolicy(p RoutingPolicyFiles) error {
	if err := verifyPolicyFiles(&p); err != nil {
		return err
	}
	appliedPolicy.Store(&p)
	return nil
}

func verifyPolicyFiles(p *RoutingPolicyFiles) error {
	for _, f := range []struct {
		path, content string
		required      bool
	}{
		{ScopeHostlistPath(), p.ScopeHost, p.Scoped},
		{ScopeIpsetPath(), p.ScopeIP, p.Scoped},
		{VPNHostlistExcludePath(), p.HostExclude, p.HostExclude != ""},
		{ForeignExcludePath(), p.IPExclude, true},
	} {
		b, err := os.ReadFile(f.path)
		if !f.required && os.IsNotExist(err) {
			continue
		}
		if err != nil || string(b) != f.content {
			return fmt.Errorf("%w: файл %s отсутствует или изменён", errScopeInvalid, f.path)
		}
	}
	return nil
}

// RoutingPolicyMatches verifies the sealed policy and its files before a
// background refresh decides whether a running process must be stopped.
func RoutingPolicyMatches(want RoutingPolicyFiles) bool {
	p := appliedPolicy.Load()
	return p != nil && *p == want && routingPolicyFailure.Load() == nil && verifyPolicyFiles(p) == nil
}

// RoutingPolicyHealthy is a read-only probe for the refresh scheduler.
// A failed or not-yet-applied policy must be retried.
func RoutingPolicyHealthy() bool {
	p := appliedPolicy.Load()
	return p != nil && routingPolicyFailure.Load() == nil && verifyPolicyFiles(p) == nil
}

var errPolicyNotApplied = errors.New("политика маршрутизации Zapret ещё не применена — дождитесь запуска маршрутизации или примените настройки")

// An empty in-memory publication is never authorization to launch,
// even if all files from a previous manager process still exist.
func checkPublishedPolicy() error {
	if failed := routingPolicyFailure.Load(); failed != nil {
		return failed.err
	}
	p := appliedPolicy.Load()
	if p == nil {
		return errPolicyNotApplied
	}
	return verifyPolicyFiles(p)
}

// Offline argument preview and strategy validation are not launches.
// Before the first apply they may inspect existing files without
// creating or repairing them. Every actual start uses checkLaunchPolicy.
func checkBuildPolicy() error {
	if failed := routingPolicyFailure.Load(); failed != nil {
		return failed.err
	}
	if appliedPolicy.Load() == nil {
		return nil
	}
	return checkPublishedPolicy()
}

var errDirectTrafficMode = errors.New("режим «Напрямую»: Zapret временно не применяется")

func checkLaunchPolicy() error {
	if err := checkPublishedPolicy(); err != nil {
		return err
	}
	if strategyRecoveryPending() {
		return errors.New("исходная стратегия после теста ещё не восстановлена")
	}
	mode, err := persistedTrafficMode()
	if err != nil {
		return err
	}
	// Reject even if a stale or externally supplied nonempty scope
	// happens to match the current publication.
	if mode == "direct" {
		return errDirectTrafficMode
	}
	return checkScope()
}

// Bind the supervisor's saved arguments to this exact publication.
// No routing or process lifecycle locks may be acquired by this
// read-only callback (osx invokes it under procLifeMu).
var errStaleLaunchPolicy = errors.New("аргументы Zapret относятся к предыдущей политике — требуется новый запуск")

func guardedRoutingSpec(spec osx.ProcSpec, two bool) osx.ProcSpec {
	expected := appliedPolicy.Load()
	spec.BeforeLaunch = func() error {
		if expected == nil {
			return errPolicyNotApplied
		}
		if appliedPolicy.Load() != expected {
			return errStaleLaunchPolicy
		}
		if err := checkLaunchPolicy(); err != nil {
			return err
		}
		s := app.S()
		if s.DirectAll || (two && !s.Zapret2Enabled) || (!two && !s.ZapretEnabled) {
			return errors.New("движок Zapret выключен")
		}
		return savedCompatibility(s)
	}
	spec.OnRelaunchBlocked = func(err error) {
		handleRelaunchPolicyFailure(expected, err)
	}
	return spec
}

// The supervisor calls this only after releasing its lifecycle locks.
// Keep the usual lock order: routingPolicyStartMu -> procLifeMu.
// Ignore an obsolete notification after a newer publication, and
// preserve a pending apply or existing shared failure.
func handleRelaunchPolicyFailure(expected *RoutingPolicyFiles, err error) {
	if !errors.Is(err, errScopeInvalid) {
		return
	}
	routingPolicyStartMu.Lock()
	defer routingPolicyStartMu.Unlock()
	if expected == nil || appliedPolicy.Load() != expected || routingPolicyFailure.Load() != nil {
		return
	}
	stopOnPolicyFailure(err)
}

// Called with routingPolicyStartMu held. A shared file failure must
// stop both contours; an engine-specific argument/start error must not.
func stopOnPolicyFailure(err error) {
	if errors.Is(err, errScopeInvalid) {
		routingPolicyFailure.Store(&policyFailure{err: err})
		if stopErr := stopBothChecked(); stopErr != nil {
			routingPolicyFailure.Store(&policyFailure{err: errors.Join(err, stopErr)})
			app.Logf("Zapret: %v", stopErr)
		}
	}
}

func stopBothChecked() error {
	return errors.Join(osx.ProcStopChecked(ProcName), osx.ProcStopChecked(Proc2Name))
}

func stopBoth() {
	if err := stopBothChecked(); err != nil {
		app.Logf("Zapret: %v", err)
	}
}

var errSavedConflict = errors.New("Включены и Zapret, и Zapret2. Оба могут обработать одни и те же пакеты. В обычном режиме выберите один движок для обработки трафика")

func savedCompatibility(s app.Settings) error {
	if s.ZapretEnabled && s.Zapret2Enabled && !s.Expert {
		return errSavedConflict
	}
	return nil
}

func CheckSavedCompatibility() error { return savedCompatibility(app.S()) }

// Keep the compatibility check and expert state transition under the
// same lock as enable/disable and engine start.
func ToggleExpert() (bool, error) {
	routingPolicyStartMu.Lock()
	defer routingPolicyStartMu.Unlock()
	s := app.S()
	if s.Expert && s.ZapretEnabled && s.Zapret2Enabled {
		return s.Expert, errSavedConflict
	}
	return app.Update(func(st *app.Settings) { st.Expert = !st.Expert }).Expert, nil
}

var errScopeInvalid = errors.New("политика маршрутизации Zapret отсутствует или повреждена — примените настройки маршрутизации заново")

// errScopeEmpty refuses an engine start in a scoped mode with an
// empty «Через Zapret» bucket.
var errScopeEmpty = errors.New("Zapret на паузе. В режиме VPN для него нет активных адресов. Добавьте домен или IP в «Через Zapret» и проверьте, нет ли для него исключения в «Напрямую»")

// errScopeNoSections refuses a scoped start when the chosen strategy
// has no list-based section to shrink to the bucket.
var errScopeNoSections = errors.New("в выбранной стратегии нет секций для указанных адресов. В режиме VPN нужна стратегия, которая поддерживает список «Через Zapret». Выберите стратегию со списком сайтов")

// Read the persisted mode independently of the generated files.
// Losing both files in a configured scoped mode never authorizes a
// full-strategy fallback.
func persistedTrafficMode() (string, error) {
	b, err := os.ReadFile(app.P("state", "routing.json"))
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("%w: %v", errScopeInvalid, err)
	}
	var c struct {
		TrafficMode string `json:"traffic_mode"`
		Astra       struct {
			Solo bool `json:"solo"`
		} `json:"astra"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return "", fmt.Errorf("%w: %v", errScopeInvalid, err)
	}
	// A standalone session pauses both packet engines even on a supervisor
	// relaunch. The previous mode stays on disk for an exact rollback.
	if c.Astra.Solo {
		return "direct", nil
	}
	switch c.TrafficMode {
	case "", "vpn", "direct", "zapret":
		return c.TrafficMode, nil
	default:
		return "", errScopeInvalid
	}
}

func scopeState() (scoped, hostlist, ipset bool, err error) {
	mode, err := persistedTrafficMode()
	if err != nil {
		return false, false, false, err
	}
	hb, herr := os.ReadFile(ScopeHostlistPath())
	ib, ierr := os.ReadFile(ScopeIpsetPath())
	if os.IsNotExist(herr) && os.IsNotExist(ierr) && mode != "vpn" && mode != "direct" {
		return false, false, false, nil
	}
	if herr != nil || ierr != nil {
		return true, false, false, errScopeInvalid
	}
	return true, hasEntry(string(hb)), hasEntry(string(ib)), nil
}

func hasEntry(content string) bool {
	for _, l := range strings.Split(content, "\n") {
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
			return true
		}
	}
	return false
}

// checkScope is the SetEnabled gate: in a scoped mode with an empty
// bucket the start is refused BEFORE the enabled flag flips, so the
// panel toggle stays honest.
func checkScope() error {
	if failed := routingPolicyFailure.Load(); failed != nil {
		return failed.err
	}
	if err := checkBuildPolicy(); err != nil {
		return err
	}
	scoped, hl, ip, err := scopeState()
	if err != nil {
		return err
	}
	if scoped && !hl && !ip {
		return errScopeEmpty
	}
	return nil
}

// CheckProposedScope uses the launch parsers without rewriting the active
// files. A strategy may work unscoped but have no usable list selectors.
func CheckProposedScope(hasHosts, hasIPs bool) error {
	if !hasHosts && !hasIPs {
		return nil
	}
	var host, ip string
	if hasHosts {
		host = ScopeHostlistPath()
	}
	if hasIPs {
		ip = ScopeIpsetPath()
	}
	s := app.S()
	if s.ZapretEnabled && len(scopeSections(strategyArgs(LoadBody()), host, ip)) == 0 {
		return fmt.Errorf("Zapret: %w", errScopeNoSections)
	}
	if s.Zapret2Enabled {
		mode := YoutubeWSMode()
		fields := strategyArgs2(mode, mode != "off" && youtubeWSReady())
		if len(scopeSections(fields, host, ip)) == 0 {
			return fmt.Errorf("Zapret2: %w", errScopeNoSections)
		}
	}
	return nil
}

// applyScope rewrites the body token stream for a scoped traffic
// mode; unscoped, the stream passes through untouched.
func applyScope(bodyArgs *[]string) error {
	if err := checkScope(); err != nil {
		return err
	}
	scoped, hl, ip, err := scopeState()
	if err != nil {
		return err
	}
	if !scoped {
		return nil
	}
	if !hl && !ip {
		return errScopeEmpty
	}
	hlPath, ipPath := "", ""
	if hl {
		hlPath = ScopeHostlistPath()
	}
	if ip {
		ipPath = ScopeIpsetPath()
	}
	out := scopeSections(*bodyArgs, hlPath, ipPath)
	if len(out) == 0 {
		return errScopeNoSections
	}
	*bodyArgs = out
	return nil
}

// Strip all positive selectors, not just their first occurrence.
// Separate host and IP profiles preserve the union of destinations,
// instead of requiring a hostlist AND an ipset match.
func scopeSections(fields []string, hostlistPath, ipsetPath string) []string {
	var out, sec []string
	emit := func(profile []string, at int, selector string) {
		if len(out) > 0 {
			out = append(out, "--new")
		}
		out = append(out, profile[:at]...)
		out = append(out, selector)
		out = append(out, profile[at:]...)
	}
	flush := func() {
		if len(sec) == 0 {
			return
		}
		hasHL, hasIP := false, false
		at := -1
		var profile []string
		for _, f := range sec {
			switch {
			case strings.HasPrefix(f, "--hostlist="),
				strings.HasPrefix(f, "--hostlist-domains="),
				strings.HasPrefix(f, "--hostlist-auto="):
				hasHL = true
				if at < 0 {
					at = len(profile)
				}
			case strings.HasPrefix(f, "--hostlist-auto-"):
				// No auto-learning in a fixed scope.
			case strings.HasPrefix(f, "--ipset="),
				strings.HasPrefix(f, "--ipset-ip="):
				hasIP = true
				if at < 0 {
					at = len(profile)
				}
			default:
				profile = append(profile, f)
			}
		}
		if hasHL && hostlistPath != "" {
			emit(profile, at, "--hostlist="+hostlistPath)
		}
		if (hasHL || hasIP) && ipsetPath != "" {
			emit(profile, at, "--ipset="+ipsetPath)
		}
	}
	for _, f := range fields {
		if f == "--new" {
			flush()
			sec = nil
			continue
		}
		sec = append(sec, f)
	}
	flush()
	return out
}
