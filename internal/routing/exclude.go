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
// entry per line. Pure, for tests.
func tunnelExcludeContent(foreign, nodes []string) string {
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
// "warp" sections). Hostnames are kept as-is — the winws ipset
// loader resolves them at engine start.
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
	content := tunnelExcludeContent(snap.Endpoints, ownNodeEndpoints(c))
	if app.ReadText(zapret.ForeignExcludePath()) == content {
		return false
	}
	_ = app.WriteText(zapret.ForeignExcludePath(), content)
	return true
}

// applyTunnelExclude refreshes the exclusion file on the apply path
// and restarts a running Zapret engine when the content changed —
// winws reads the file only at start, so without the restart a new
// node set (a subscription update) would stay unprotected until the
// next manual toggle. zapret's restarts never call back into
// routing, so this cannot recurse.
func applyTunnelExclude(c Config, snap ForeignSnapshot) {
	if !WriteTunnelExclude(c, snap) {
		return
	}
	s := app.S()
	if s.ZapretEnabled {
		_ = zapret.Restart()
	}
	if s.Zapret2Enabled {
		_ = zapret.Restart2()
	}
}
