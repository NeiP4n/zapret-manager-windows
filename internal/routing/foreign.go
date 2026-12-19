package routing

import (
	"context"
	"encoding/json"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/awg"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

// Foreign VPNs (1.3.6, part B): other VPN clients working next to the
// manager (Clash Verge, sing-box, AmneziaWG…) must not be broken by our
// interception. The manager detects the known ones, keeps their outer
// traffic out of our TUN (PROCESS-NAME,DIRECT + route-exclude-address)
// and out of winws (their server IPs in the ipset-exclude file), and
// warns honestly where a conflict is structural (two TUNs).
//
// Detection is a SNAPSHOT (Р-4): taken on apply/Restart, on page opens
// (throttled) and in the minute Tick; persisted to state/foreignvpn.json.
// Generate stays a pure function — the snapshot reaches it as
// Config.Foreign, filled by Restart.

// ForeignSnapshot is one detection result.
type ForeignSnapshot struct {
	At         int64    `json:"at"` // unix time of the detection
	Names      []string `json:"names"`
	Exes       []string `json:"exes"`        // catalog exes found running (lowercase basenames)
	Endpoints  []string `json:"endpoints"`   // public IPv4 of those processes' live TCP connections
	ForeignTUN bool     `json:"foreign_tun"` // a foreign TUN adapter is up
}

// foreignClient is one catalog entry: process basename → display name.
type foreignClient struct {
	Exe  string
	Name string
}

// The catalog (decision №12: a built-in list, extended by code edits; an
// unknown VPN is honestly "not detected", never "no VPN present").
var foreignCatalog = []foreignClient{
	{"clash-verge.exe", "Clash Verge"},
	{"verge-mihomo.exe", "Clash Verge"},
	{"clash-verge-service.exe", "Clash Verge"},
	{"sing-box.exe", "sing-box"},
	{"amneziawg.exe", "AmneziaWG"},
	{"wireguard.exe", "WireGuard"},
	{"openvpn.exe", "OpenVPN"},
	{"happ.exe", "Happ"},
	{"hiddify.exe", "Hiddify"},
	{"nekoray.exe", "Nekoray"},
}

// conditionalClients are process names shared between the manager's OWN
// AmneziaWG tunnels and foreign ones (Р-2): the process hosting our
// tunnels is the same binary a foreign AmneziaWG/WireGuard client runs,
// so while at least one own tunnel is up these exes are NOT foreign.
var conditionalClients = map[string]bool{"amneziawg.exe": true, "wireguard.exe": true}

type detectInputs struct {
	Procs       map[string]osx.AppProc
	Services    []string
	SvcRunning  map[string]bool
	Adapters    []osx.AdapterInfo
	OwnTunnels  []awg.Tunnel
	EndpointsOf func(pids []int) []string
}

// buildSnapshot is the pure core of Detect: catalog matching, the own-
// tunnel exclusions (Р-2) and the endpoint filter (Р-8) are all decided
// here so tests can drive them without a live machine.
func buildSnapshot(in detectInputs, now time.Time) ForeignSnapshot {
	snap := ForeignSnapshot{At: now.Unix()}
	ownUp := false
	ownNames := map[string]bool{}
	for _, t := range in.OwnTunnels {
		ownNames[t.Name] = true
		if t.Running {
			ownUp = true
		}
	}
	names := map[string]bool{}
	var pids []int
	for _, fc := range foreignCatalog {
		ap, ok := in.Procs[fc.Exe]
		if !ok {
			continue
		}
		if conditionalClients[fc.Exe] && ownUp {
			continue
		}
		snap.Exes = append(snap.Exes, fc.Exe)
		names[fc.Name] = true
		pids = append(pids, ap.PIDs...)
	}
	// Foreign tunnel services (our own AWG services are excluded by
	// name — Р-2): a running foreign tunnel also means a foreign TUN.
	for _, sn := range in.Services {
		for _, pfx := range []struct{ p, name string }{
			{"AmneziaWGTunnel$", "AmneziaWG"}, {"WireGuardTunnel$", "WireGuard"},
		} {
			if !strings.HasPrefix(sn, pfx.p) {
				continue
			}
			tun := strings.TrimPrefix(sn, pfx.p)
			if pfx.p == "AmneziaWGTunnel$" && ownNames[tun] {
				continue
			}
			if in.SvcRunning[sn] {
				names[pfx.name] = true
				snap.ForeignTUN = true
			}
		}
	}
	for _, a := range in.Adapters {
		if !a.Up || ownNames[a.Name] || a.Name == tunName {
			continue
		}
		if foreignAdapter(a) {
			snap.ForeignTUN = true
		}
	}
	if in.EndpointsOf != nil && len(pids) > 0 {
		snap.Endpoints = publicEndpoints(in.EndpointsOf(pids))
	}
	for n := range names {
		snap.Names = append(snap.Names, n)
	}
	sort.Strings(snap.Names)
	sort.Strings(snap.Exes)
	sort.Strings(snap.Endpoints)
	if snap.Names == nil {
		snap.Names = []string{}
	}
	if snap.Exes == nil {
		snap.Exes = []string{}
	}
	if snap.Endpoints == nil {
		snap.Endpoints = []string{}
	}
	return snap
}

// foreignName maps a catalog exe back to its display name.
func foreignName(exe string) string {
	for _, fc := range foreignCatalog {
		if fc.Exe == exe {
			return fc.Name
		}
	}
	return exe
}

// foreignAdapter decides whether an adapter looks like a foreign VPN's
// TUN. Name patterns cover the catalog clients; the description catches
// WireGuard/AmneziaWG tunnels, whose adapters carry the user's tunnel
// name (own tunnels are already excluded by name before this runs).
func foreignAdapter(a osx.AdapterInfo) bool {
	n := strings.ToLower(a.Name)
	d := strings.ToLower(a.Desc)
	switch {
	case n == "meta": // Clash Verge's TUN adapter
		return true
	case strings.Contains(n, "singbox") || strings.Contains(n, "sing-box"):
		return true
	case strings.HasPrefix(n, "tun"):
		return true
	case strings.Contains(d, "wireguard") || strings.Contains(d, "amneziawg"):
		return true
	case strings.Contains(d, "sing-box") || strings.Contains(d, "singbox"):
		return true
	}
	return false
}

// publicEndpoints keeps only addresses our TUN may legitimately exclude
// (Р-8): loopback, private, link-local and the fake-ip range never enter
// the snapshot — they are not a foreign VPN's servers.
func publicEndpoints(ips []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range ips {
		ip := net.ParseIP(s)
		if ip == nil || ip.To4() == nil {
			continue
		}
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() {
			continue
		}
		if ip.To4()[0] == 198 && ip.To4()[1] == 18 { // fake-ip range 198.18.0.0/16
			continue
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// Detect takes a fresh snapshot from the live machine.
func Detect() ForeignSnapshot {
	in := detectInputs{
		Procs:      osx.AppProcesses(),
		Services:   osx.ListServices(),
		SvcRunning: map[string]bool{},
		Adapters:   osx.NetAdapters(),
		OwnTunnels: awg.Tunnels(),
	}
	for _, sn := range in.Services {
		if strings.HasPrefix(sn, "AmneziaWGTunnel$") || strings.HasPrefix(sn, "WireGuardTunnel$") {
			in.SvcRunning[sn] = osx.ServiceState(sn) == "running"
		}
	}
	in.EndpointsOf = osx.ConnEndpoints
	return buildSnapshot(in, time.Now())
}

// ---------------- snapshot storage ----------------

func foreignSnapshotPath() string { return app.P("state", "foreignvpn.json") }

// LoadForeignSnapshot reads the stored snapshot (zero when absent).
func LoadForeignSnapshot() ForeignSnapshot {
	var s ForeignSnapshot
	if b := app.ReadText(foreignSnapshotPath()); b != "" {
		_ = json.Unmarshal([]byte(b), &s)
	}
	if s.Names == nil {
		s.Names = []string{}
	}
	if s.Exes == nil {
		s.Exes = []string{}
	}
	if s.Endpoints == nil {
		s.Endpoints = []string{}
	}
	return s
}

// Persist detection only. Restart publishes all winws policy files
// together; a status refresh must not overwrite live policy mid-apply.
func SaveForeignSnapshot(s ForeignSnapshot) {
	b, _ := json.MarshalIndent(s, "", "  ")
	if err := app.WriteFileAtomic(foreignSnapshotPath(), b); err != nil {
		// Logged, never silent (1.3.18): a stale snapshot makes the
		// page and the exclusions describe a machine that is no
		// longer there.
		app.Logf("routing: не удалось записать снимок чужих VPN %s: %v", foreignSnapshotPath(), err)
	}
}

// ForeignEqual compares two snapshots by what matters (Р-9): the process
// set, the display names, the endpoints and the TUN flag. The detection
// time is ignored.
func ForeignEqual(a, b ForeignSnapshot) bool {
	eq := func(x, y []string) bool {
		if len(x) != len(y) {
			return false
		}
		for i := range x {
			if x[i] != y[i] {
				return false
			}
		}
		return true
	}
	return a.ForeignTUN == b.ForeignTUN && eq(a.Names, b.Names) && eq(a.Exes, b.Exes) && eq(a.Endpoints, b.Endpoints)
}

// Endpoint changes are material to the packet filters. Compare
// against the applied snapshot, never the latest UI observation.
func foreignMaterialEqual(a, b ForeignSnapshot) bool {
	return ForeignEqual(a, b)
}

var (
	foreignMu       sync.Mutex
	foreignDetectAt time.Time
	detectForeign   = Detect

	// Protected by routingApplyMu, independent of the display snapshot.
	foreignApplied      ForeignSnapshot
	foreignAppliedAt    time.Time
	foreignAppliedNodes []string
	foreignAppliedIPs   []string
	// A cached DNS failure must not make the minute refresh restart mihomo
	// over and over. Retry when the endpoint cache expires or the desired
	// endpoint policy changes; explicit forced applies still run immediately.
	foreignResolutionFailed bool
	foreignFailedSnapshot   ForeignSnapshot
	foreignFailedNodes      []string
)

func RefreshForeign() ForeignSnapshot {
	foreignMu.Lock()
	defer foreignMu.Unlock()
	snap := detectForeign()
	SaveForeignSnapshot(snap)
	foreignDetectAt = time.Now()
	return snap
}

// The same refresh pipeline serves the minute tick and the panel.
// A failed publication never acknowledges the detected snapshot.
func refreshForeignPolicy(throttle bool) error {
	return refreshForeignPolicyForced(throttle, false)
}

func refreshForeignPolicyForced(throttle, force bool) error {
	routingApplyMu.Lock()
	defer routingApplyMu.Unlock()
	if app.S().DirectAll {
		return nil
	}
	foreignMu.Lock()
	stale := time.Since(foreignDetectAt) > 30*time.Second
	foreignMu.Unlock()
	if throttle && !stale {
		return nil
	}
	snap := RefreshForeign()
	c := Load()
	settings := app.S()
	// During watchdog backoff the registered child is temporarily down.
	// Treating it as a manual stop would cancel its pending restart.
	engine := osx.ProcStatus(procName)
	managed := engine.Running || engine.Managed
	if !managed && !settings.ZapretEnabled && !settings.Zapret2Enabled {
		return nil
	}
	nodes := ownNodeEndpoints(c)
	sort.Strings(nodes)
	now := time.Now()
	if !force && foreignResolutionFailed &&
		foreignMaterialEqual(snap, foreignFailedSnapshot) &&
		strings.Join(nodes, "\n") == strings.Join(foreignFailedNodes, "\n") &&
		!ownResolutionStale(nodes, now) {
		return nil
	}
	if !force && !ownResolutionStale(nodes, now) && !foreignPolicyNeedsApply(snap, nodes, now, zapret.RoutingPolicyHealthy()) {
		return nil
	}
	// Refreshing DNS without changing endpoints must not stop live engines.
	if !force && (managed || !requiresVPNPolicy(c)) && zapret.RoutingPolicyHealthy() &&
		foreignMaterialEqual(snap, foreignApplied) &&
		strings.Join(nodes, "\n") == strings.Join(foreignAppliedNodes, "\n") {
		ips, err := resolvedOwnEndpoints(c)
		if err != nil {
			foreignResolutionFailed = true
			foreignFailedSnapshot = snap
			foreignFailedNodes = append(foreignFailedNodes[:0], nodes...)
			return err
		}
		if err == nil && sameEndpointIPs(ips, foreignAppliedIPs) {
			foreignAppliedAt = time.Now()
			return nil
		}
	}
	err := restartWithSnapshot(snap, managed, force)
	if err != nil && strings.Contains(err.Error(), "не удалось разрешить адрес VPN-узла") {
		foreignResolutionFailed = true
		foreignFailedSnapshot = snap
		foreignFailedNodes = append(foreignFailedNodes[:0], nodes...)
	} else if err == nil {
		foreignResolutionFailed = false
		foreignFailedSnapshot = ForeignSnapshot{}
		foreignFailedNodes = nil
	}
	return err
}

func foreignPolicyNeedsApply(snap ForeignSnapshot, nodes []string, now time.Time, healthy bool) bool {
	return !healthy || !foreignMaterialEqual(snap, foreignApplied) ||
		strings.Join(nodes, "\n") != strings.Join(foreignAppliedNodes, "\n") ||
		now.Sub(foreignAppliedAt) >= resolveCacheTTL
}

func MaybeRefreshForeign() {
	if err := refreshForeignPolicy(true); err != nil {
		app.Logf("routing: обновление исключений VPN: %v", err)
	}
}

func foreignTick() {
	if err := refreshForeignPolicy(false); err != nil {
		app.Logf("routing: обновление исключений VPN: %v", err)
	}
}

// SetForeignOff saves the peace flag (решение №11 / Р-6) and applies.
func SetForeignOff(off bool) error {
	mu.Lock()
	c := Load()
	mu.Unlock()
	c.ForeignVPNOff = off
	return apply(context.Background(), c, nil)
}

func sameEndpointIPs(a, b []string) bool {
	return strings.Join(a, "\n") == strings.Join(b, "\n")
}
