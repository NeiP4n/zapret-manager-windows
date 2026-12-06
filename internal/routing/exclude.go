package routing

import (
	"sort"
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

// Tunnel exclusion for winws (1.3.17). winws captures by ports on
// EVERY interface, so with a Zapret engine on it also processes the
// traffic that belongs to the manager's own mihomo tunnel:
//
//   - the tunnel's transport — connections to the subscription nodes
//     (their ports sit inside the strategies' capture ranges), whose
//     desync breaks the tunnel itself;
//   - the tunnel's payload — in fake-ip mode an application's flow
//     enters the TUN addressed to the fake-ip pool; winws desyncs
//     that leg (split-seqovl fakes corrupt the stream mihomo then
//     relays through the tunnel), and the connection dies inside
//     the VPN while the panel promises «Только VPN».
//
// The exclusion file therefore carries the whole tunnel set: the
// fake-ip pool, the manager's own outbound endpoints and the foreign
// VPN endpoints (1.3.6). Flows mihomo sends DIRECT are originated by
// mihomo itself with real destination addresses, so they are not in
// the set and keep their desync — the exclusion punches exactly the
// tunnel's holes, nothing else. In redir-host DNS mode there is no
// fake pool; the endpoint entries still protect the transport.

// tunnelExcludeContent composes the file: sorted, deduplicated, one
// entry per line. Pure, for tests. The three sources: foreign VPN
// endpoints, the manager's own tunnel endpoints (already resolved
// to IPs by the caller — an ipset entry understands only IP/CIDR)
// and the «Через VPN» bucket's addresses (1.3.18: the bucket
// outranks Zapret in every mode, so its addresses stay out of the
// full strategy too).
func tunnelExcludeContent(foreign, nodes, bucket []string) string {
	set := map[string]bool{fakeIPRange: true}
	for _, s := range foreign {
		if s = strings.TrimSpace(s); s != "" {
			set[s] = true
		}
	}
	for _, s := range nodes {
		if s = strings.TrimSpace(s); s != "" {
			set[s] = true
		}
	}
	for _, s := range bucket {
		if s = strings.TrimSpace(s); s != "" {
			set[s] = true
		}
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return strings.Join(out, "\n") + "\n"
}

// ownNodeEndpoints lists the server addresses of the outbounds the
// manager itself dials for its tunnels: the VPN subscription nodes
// that made the generated config, and the WARP proxies (Steer and
// "warp" sections). Values are spelled as the subscriptions spell
// them — IPs or hostnames; resolvedOwnEndpoints (resolve.go) turns
// them into IPs, because a winws ipset entry understands only
// IP/CIDR: a hostname in the file silently excluded nothing, the
// old comment here («the loader resolves them») notwithstanding
// (1.3.18).
func ownNodeEndpoints(c Config) []string {
	var out []string
	pxs, _, _ := vpnProxiesGroups(c, loadAllCaches(c))
	for _, px := range pxs {
		if s, ok := px["server"].(string); ok {
			out = append(out, s)
		}
	}
	for _, px := range warpProxies(c) {
		if s, ok := px["server"].(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// WriteTunnelExclude rewrites the winws exclusion file with the full
// tunnel set and reports whether the content changed. THE single
// writer of the file (1.3.17): SaveForeignSnapshot and Restart both
// come here, so a foreign-only refresh can no longer erase the
// tunnel entries.
func WriteTunnelExclude(c Config, snap ForeignSnapshot) bool {
	_, vpnNets, vpnLive := vpnBucketSets(c)
	var bucketIPs []string
	if vpnLive {
		for _, n := range vpnNets {
			bucketIPs = append(bucketIPs, n.String())
		}
	}
	content := tunnelExcludeContent(snap.Endpoints, resolvedOwnEndpoints(c), bucketIPs)
	if app.ReadText(zapret.ForeignExcludePath()) == content {
		return false
	}
	if err := app.WriteText(zapret.ForeignExcludePath(), content); err != nil {
		// Logged, never silent (1.3.18): a stale exclusion file
		// leaves the tunnel unprotected while the panel promises
		// otherwise. Reported as "no change" so callers do not
		// restart engines onto a file that is not there.
		app.Logf("routing: не удалось записать файл исключений winws %s: %v", zapret.ForeignExcludePath(), err)
		return false
	}
	return true
}

// applyTunnelExclude refreshes the exclusion file on the apply path
// and restarts the flagged-on Zapret engines when the content
// changed; reports whether it restarted them, so Restart can avoid
// a second restart for a scope-only change (1.3.18).
func applyTunnelExclude(c Config, snap ForeignSnapshot) bool {
	if !WriteTunnelExclude(c, snap) {
		return false
	}
	restartZapretEngines()
	return true
}

// restartZapretEngines re-applies every flagged-on Zapret engine.
// The builders read the scope/exclude files only at engine start,
// so a content change reaches a running engine only through a
// restart — a new node set (a subscription update) would otherwise
// stay unprotected until the next manual toggle. zapret's restarts
// never call back into routing, so this cannot recurse.
func restartZapretEngines() {
	s := app.S()
	if s.ZapretEnabled {
		_ = zapret.Restart()
	}
	if s.Zapret2Enabled {
		_ = zapret.Restart2()
	}
}
