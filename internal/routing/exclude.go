package routing

import (
	"errors"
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
	if c.VPN.Enabled {
		pxs, _, _ := vpnProxiesGroups(c, loadAllCaches(c))
		for _, px := range pxs {
			s, _ := px["server"].(string)
			out = append(out, s)
		}
	}
	needWarp := c.Steer.Enabled
	for _, section := range c.Sections {
		if section.Enabled && (section.Mode == "warp" || section.Chain == "warp") {
			needWarp = true
		}
	}
	if needWarp {
		for _, px := range warpProxies(c) {
			s, _ := px["server"].(string)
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
	changed, err := writeTunnelExcludeChecked(c, snap)
	reportPolicyWriteError(err)
	return changed
}

func writeTunnelExcludeChecked(c Config, snap ForeignSnapshot) (bool, error) {
	endpoints, err := resolvedOwnEndpoints(c)
	if err != nil {
		return false, err
	}
	return writeResolvedTunnelExclude(c, snap, endpoints)
}

func tunnelPolicyContent(c Config, snap ForeignSnapshot, endpoints []string) string {
	_, _, live := vpnBucketSets(c)
	_, nets := protectedDestSets(c.activeBuckets(), live)
	var bucketIPs []string
	for _, n := range nets {
		bucketIPs = append(bucketIPs, n.String())
	}
	return tunnelExcludeContent(snap.Endpoints, endpoints, bucketIPs)
}

func writeResolvedTunnelExclude(c Config, snap ForeignSnapshot, endpoints []string) (bool, error) {
	return writeScopeFile(zapret.ForeignExcludePath(), tunnelPolicyContent(c, snap, endpoints))
}

// restartZapretEngines re-applies every flagged-on Zapret engine.
// The builders read the scope/exclude files only at engine start,
// so a content change reaches a running engine only through a
// restart — a new node set (a subscription update) would otherwise
// stay unprotected until the next manual toggle. zapret's restarts
// never call back into routing, so this cannot recurse.
func restartZapretEngines() error {
	s := app.S()
	var err1, err2 error
	if s.ZapretEnabled {
		err1 = zapret.Restart()
	}
	if s.Zapret2Enabled {
		err2 = zapret.Restart2()
	}
	return errors.Join(err1, err2)
}
