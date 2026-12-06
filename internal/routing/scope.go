package routing

import (
	"net/netip"
	"os"
	"sort"
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

// Traffic-mode scope for the Zapret engines (1.3.17, the user's
// second report): routing owns the traffic mode and the buckets, so
// routing maintains the scope files the zapret builders read
// (zapret's scope.go). In the «Только VPN» and «Напрямую» modes the
// files exist and carry the effective «Через Zapret» bucket; in the
// «Только Zapret» mode — and when no mode was ever chosen (legacy
// behaviour) — the files are removed and the engines run their full
// strategy. Refreshed from Restart(), the funnel of every apply
// path, next to the tunnel exclusion.

// zapretScopeContent splits the effective «Через Zapret» bucket into
// the parts winws can select by: domains for the scope hostlist,
// IPs/CIDRs for the scope ipset. Program entries cannot be selected
// by winws (mihomo still routes them DIRECT; they just get no
// desync in a scoped mode) and invalid lines are skipped, exactly
// like the generation side treats them.
func zapretScopeContent(c Config) (domains, ips []string) {
	bk := c.activeBuckets()
	// The «Через VPN» bucket outranks this one (1.3.18) — the same
	// priority Generate's rule order enforces (VPN > Zapret >
	// Direct). A destination the VPN bucket claims must not be
	// desynced by winws on its way into the tunnel, so it is
	// subtracted here; the «Напрямую» bucket is handled exactly as
	// before (not subtracted).
	vpnDoms, vpnNets := bucketDestSets(bk.VPN)
	seen := map[string]bool{}
	for _, l := range splitLines(bk.Zapret) {
		r, ok := bucketEntry(l, "DIRECT")
		if !ok {
			continue
		}
		parts := strings.SplitN(r, ",", 3)
		switch parts[0] {
		case "DOMAIN-SUFFIX":
			d := parts[1]
			if domainClaimedBy(vpnDoms, d) {
				continue
			}
			if !seen["d:"+d] {
				seen["d:"+d] = true
				domains = append(domains, d)
			}
		case "IP-CIDR", "IP-CIDR6":
			ip := parts[1]
			if cidrClaimedBy(vpnNets, ip) {
				continue
			}
			if !seen["i:"+ip] {
				seen["i:"+ip] = true
				ips = append(ips, ip)
			}
		}
	}
	sort.Strings(domains)
	sort.Strings(ips)
	return domains, ips
}

// bucketDestSets splits one bucket list into the destinations it
// claims by domain suffix and by address prefix — the two shapes
// both Generate's rules and the winws exclusions understand.
// Program entries claim by process, which neither the scope nor
// the exclusions can express; they are skipped here.
func bucketDestSets(list string) (doms []string, nets []netip.Prefix) {
	seenD := map[string]bool{}
	seenN := map[string]bool{}
	for _, l := range splitLines(list) {
		r, ok := bucketEntry(l, "DIRECT")
		if !ok {
			continue
		}
		parts := strings.SplitN(r, ",", 3)
		switch parts[0] {
		case "DOMAIN-SUFFIX":
			if !seenD[parts[1]] {
				seenD[parts[1]] = true
				doms = append(doms, parts[1])
			}
		case "IP-CIDR", "IP-CIDR6":
			if p, err := netip.ParsePrefix(parts[1]); err == nil && !seenN[p.Masked().String()] {
				seenN[p.Masked().String()] = true
				nets = append(nets, p.Masked())
			}
		}
	}
	sort.Strings(doms)
	sort.Slice(nets, func(i, j int) bool { return nets[i].String() < nets[j].String() })
	return doms, nets
}

// domainClaimedBy reports whether the VPN bucket's suffixes cover
// d entirely: an equal suffix, or d under one of them. A d that is
// a PARENT of a claimed suffix is only partly claimed and stays —
// a suffix entry cannot be subtracted in part.
func domainClaimedBy(vpnDoms []string, d string) bool {
	for _, v := range vpnDoms {
		if d == v || strings.HasSuffix(d, "."+v) {
			return true
		}
	}
	return false
}

// cidrClaimedBy reports whether the VPN bucket's prefixes cover
// the whole cidr.
func cidrClaimedBy(vpnNets []netip.Prefix, cidr string) bool {
	z, err := netip.ParsePrefix(cidr)
	if err != nil {
		return false
	}
	z = z.Masked()
	for _, v := range vpnNets {
		if v.Bits() <= z.Bits() && v.Contains(z.Addr()) {
			return true
		}
	}
	return false
}

// vpnBucketSets returns the destinations the «Через VPN» bucket
// claims, or live=false when the bucket cannot claim anything —
// VPN off, or no live group (Generate emits no VPN-bucket rules
// then either, so the bucket must not shrink or exclude anything).
func vpnBucketSets(c Config) (doms []string, nets []netip.Prefix, live bool) {
	if !c.VPN.Enabled {
		return nil, nil, false
	}
	if _, grps, _ := vpnProxiesGroups(c, loadAllCaches(c)); len(grps) == 0 {
		return nil, nil, false
	}
	doms, nets = bucketDestSets(c.activeBuckets().VPN)
	return doms, nets, true
}

// WriteScope maintains the scope files for the current config and
// reports whether their content changed, so Restart can re-apply a
// running engine onto the fresh files (1.3.18). The files are
// written even when the bucket is empty — presence is the signal:
// an empty scope refuses the engine start (zapret's checkScope)
// instead of letting the full strategy loose. A failed write is
// logged, never silent: the mode would promise one thing and the
// engine do another.
func WriteScope(c Config) bool {
	switch c.TrafficMode {
	case TrafficModeVPN, TrafficModeDirect:
		domains, ips := zapretScopeContent(c)
		changed := writeScopeFile(zapret.ScopeHostlistPath(), joinScopeLines(domains))
		changed = writeScopeFile(zapret.ScopeIpsetPath(), joinScopeLines(ips)) || changed
		return changed
	default: // "" (not chosen) and TrafficModeZapret: no scope
		changed := removeScopeFile(zapret.ScopeHostlistPath())
		changed = removeScopeFile(zapret.ScopeIpsetPath()) || changed
		return changed
	}
}

// WriteVPNHostlistExclude maintains the file with the «Через VPN»
// bucket's domains for the zapret builders (1.3.18): in unscoped
// modes the full strategy receives them as a --hostlist-exclude,
// so the bucket's priority over Zapret holds there too. The file
// exists only while the bucket can actually claim traffic;
// otherwise it is removed. Reports whether the content changed.
func WriteVPNHostlistExclude(c Config) bool {
	path := zapret.VPNHostlistExcludePath()
	doms, _, live := vpnBucketSets(c)
	if !live || len(doms) == 0 {
		return removeScopeFile(path)
	}
	return writeScopeFile(path, joinScopeLines(doms))
}

// writeScopeFile writes content only when it differs from what is
// on disk; a missing file always counts as different — for the
// scope files presence itself is the signal, an empty file is not
// the same as no file. A failure is logged and reported as "no
// change" (the caller must not restart engines onto files that
// are not there).
func writeScopeFile(path, content string) bool {
	if b, err := os.ReadFile(path); err == nil && string(b) == content {
		return false
	}
	if err := app.WriteText(path, content); err != nil {
		app.Logf("routing: не удалось записать файл состояния %s: %v", path, err)
		return false
	}
	return true
}

func removeScopeFile(path string) bool {
	if _, err := os.Stat(path); err != nil {
		return false
	}
	if err := os.Remove(path); err != nil {
		app.Logf("routing: не удалось удалить файл состояния %s: %v", path, err)
		return false
	}
	return true
}

func joinScopeLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}
