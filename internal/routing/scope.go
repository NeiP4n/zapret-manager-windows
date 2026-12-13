package routing

import (
	"fmt"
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
// files exist; VPN mode carries the effective «Через Zapret» bucket,
// Direct mode carries an empty scope and suppresses both engines. In the
// «Только Zapret» mode — and when no mode was ever chosen (legacy
// behaviour) — the files are removed and the engines run their full
// strategy. Refreshed from Restart(), the funnel of every apply
// path, next to the tunnel exclusion.

// VPN and Direct take priority over Zapret. Whole overlaps can be
// removed here; partial overlaps also require negative selectors.
func zapretScopeContent(c Config) (domains, ips []string) {
	if c.TrafficMode == TrafficModeDirect {
		return nil, nil
	}
	// A protected selector remains protected when its VPN is unavailable.
	return scopeDestinations(c.activeBuckets(), true)
}

func protectedDestSets(bk VPNBuckets, vpnLive bool) ([]string, []netip.Prefix) {
	list := bk.Direct
	if vpnLive {
		list += "\n" + bk.VPN
	}
	return bucketDestSets(list)
}

func scopeDestinations(bk VPNBuckets, vpnLive bool) (domains, ips []string) {
	protectedDoms, protectedNets := protectedDestSets(bk, vpnLive)
	doms, nets := bucketDestSets(bk.Zapret)
	for _, d := range doms {
		if !domainClaimedBy(protectedDoms, d) {
			domains = append(domains, d)
		}
	}
	for _, n := range nets {
		if !cidrClaimedBy(protectedNets, n.String()) {
			ips = append(ips, n.String())
		}
	}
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

// vpnBucketSets reports availability of the VPN outbound group.
// It must not be used to decide whether a protected selector is excluded
// from Zapret: an unavailable selector compiles to REJECT.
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

// Compatibility wrappers report changes; Restart uses the checked
// variants and never treats an I/O failure as unchanged.
func WriteScope(c Config) bool {
	changed, err := writeScopeChecked(c)
	reportPolicyWriteError(err)
	return changed
}

func writeScopeChecked(c Config) (bool, error) {
	switch c.TrafficMode {
	case TrafficModeVPN, TrafficModeDirect:
		domains, ips := zapretScopeContent(c)
		h, err := writeScopeFile(zapret.ScopeHostlistPath(), joinScopeLines(domains))
		if err != nil {
			return h, err
		}
		i, err := writeScopeFile(zapret.ScopeIpsetPath(), joinScopeLines(ips))
		return h || i, err
	default:
		h, err := removeScopeFile(zapret.ScopeHostlistPath())
		if err != nil {
			return h, err
		}
		i, err := removeScopeFile(zapret.ScopeIpsetPath())
		return h || i, err
	}
}

func WriteVPNHostlistExclude(c Config) bool {
	changed, err := writeBucketHostExclude(c)
	reportPolicyWriteError(err)
	return changed
}

func bucketHostExcludeContent(c Config) string {
	doms, _ := protectedDestSets(c.activeBuckets(), true)
	return joinScopeLines(doms)
}

func writeBucketHostExclude(c Config) (bool, error) {
	content := bucketHostExcludeContent(c)
	if content == "" {
		return removeScopeFile(zapret.VPNHostlistExcludePath())
	}
	return writeScopeFile(zapret.VPNHostlistExcludePath(), content)
}

func reportPolicyWriteError(err error) {
	if err != nil {
		zapret.SetRoutingPolicyError(err)
		app.Logf("routing: %v", err)
	}
}

func writeScopeFile(path, content string) (bool, error) {
	b, err := os.ReadFile(path)
	if err == nil && string(b) == content {
		return false, nil
	}
	if err != nil && !os.IsNotExist(err) {
		return false, fmt.Errorf("не удалось прочитать файл политики Zapret %s: %w", path, err)
	}
	if err := app.WriteText(path, content); err != nil {
		return false, fmt.Errorf("не удалось записать файл политики Zapret %s: %w", path, err)
	}
	return true, nil
}

func removeScopeFile(path string) (bool, error) {
	if err := os.Remove(path); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("не удалось удалить файл политики Zapret %s: %w", path, err)
	}
	return true, nil
}

// Packet filters cannot distinguish a PROCESS-NAME or a redir-host
// TUN leg from the same real destination on the direct interface.
func zapretPolicyConstraint(c Config) error {
	bk := c.activeBuckets()
	_, directProc := bucketRules(bk.Direct, "DIRECT")
	_, vpnProc := bucketRules(bk.VPN, "VPN")
	if directProc || vpnProc {
		return fmt.Errorf("Zapret остановлен: исключение PROCESS-NAME в списках «Напрямую»/«Через VPN» нельзя точно применить в winws")
	}
	if c.mode() == "mixomo" {
		return fmt.Errorf("Zapret остановлен: правила Mixomo не позволяют гарантировать исключение VPN-трафика")
	}
	if c.mode() != "off" && c.DNSMode == "redir-host" {
		return fmt.Errorf("Zapret остановлен: в DNS-режиме redir-host нельзя безопасно отделить пакеты TUN от прямого трафика; используйте fake-ip")
	}
	if c.TrafficMode == TrafficModeVPN || c.TrafficMode == TrafficModeDirect {
		if _, proc := bucketRules(bk.Zapret, "DIRECT"); proc {
			app.Logf("routing: PROCESS-NAME в списке «Через Zapret» не поддерживается winws; применяются только домены и IP/CIDR")
		}
	}
	return nil
}

func joinScopeLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}
