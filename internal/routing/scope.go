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

// Only a generated fake-IP policy can distinguish the TUN leg from
// the direct Zapret leg. Keep the existing fail-closed constraints
// for custom configs, redir-host and protected process selectors.
func prioritizeZapretBucket(c Config) bool {
	return c.mode() == "generated" && c.DNSMode != "redir-host" &&
		!hasProtectedProcess(c.activeBuckets())
}

// The explicit destination bucket is independent of the engine toggle.
// Direct exclusions win over Zapret; VPN no longer vetoes a destination
// assigned to Zapret in a supported managed configuration.
func zapretScopeContent(c Config) (domains, ips []string) {
	if c.Standalone() || c.TrafficMode == TrafficModeDirect {
		return nil, nil
	}
	return scopeDestinations(c.activeBuckets(), !prioritizeZapretBucket(c))
}

// In the managed fake-IP policy, remove VPN exclusions that would
// veto the positive Zapret scope. Keep Direct and transport exclusions
// and all non-overlapping VPN selectors. CIDR subtraction preserves
// the remainder of a partially covered VPN prefix. A domain suffix
// cannot express "parent except child"; the remaining child/sibling
// routes still follow the earlier generated rules and TUN protection.
func policyProtectedDestSets(c Config) ([]string, []netip.Prefix) {
	bk := c.activeBuckets()
	if !prioritizeZapretBucket(c) {
		return protectedDestSets(bk, true)
	}
	directDoms, directNets := bucketDestSets(bk.Direct)
	vpnDoms, vpnNets := bucketDestSets(bk.VPN)
	zapDoms, zapIPs := scopeDestinations(bk, false)
	doms := append([]string(nil), directDoms...)
	for _, v := range vpnDoms {
		overlap := false
		for _, z := range zapDoms {
			if domainClaimedBy([]string{v}, z) || domainClaimedBy([]string{z}, v) {
				overlap = true
				break
			}
		}
		if !overlap {
			doms = append(doms, v)
		}
	}
	nets := append([]netip.Prefix(nil), directNets...)
	for _, v := range vpnNets {
		remaining := []netip.Prefix{v}
		for _, ip := range zapIPs {
			z, err := netip.ParsePrefix(ip)
			if err != nil {
				continue // scopeDestinations emits only valid masked prefixes
			}
			var next []netip.Prefix
			for _, p := range remaining {
				next = append(next, subtractPrefix(p, z)...)
			}
			remaining = next
		}
		nets = append(nets, remaining...)
	}
	return sortedUnique(doms), nets
}

// subtractPrefix returns p minus cut, without broadening either
// address family. Both inputs are canonical network prefixes.
func subtractPrefix(p, cut netip.Prefix) []netip.Prefix {
	if !p.Overlaps(cut) {
		return []netip.Prefix{p}
	}
	if cut.Bits() <= p.Bits() {
		return nil
	}
	bit := p.Bits()
	addr := p.Addr()
	var right netip.Addr
	if addr.Is4() {
		b := addr.As4()
		b[bit/8] |= byte(0x80 >> (bit % 8))
		right = netip.AddrFrom4(b)
	} else {
		b := addr.As16()
		b[bit/8] |= byte(0x80 >> (bit % 8))
		right = netip.AddrFrom16(b)
	}
	leftPrefix := netip.PrefixFrom(addr, bit+1)
	rightPrefix := netip.PrefixFrom(right, bit+1)
	return append(subtractPrefix(leftPrefix, cut), subtractPrefix(rightPrefix, cut)...)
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
	case soloMode, TrafficModeVPN, TrafficModeDirect:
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
	doms, _ := policyProtectedDestSets(c)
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

func hasProtectedProcess(bk VPNBuckets) bool {
	_, directProc := bucketRules(bk.Direct, "DIRECT")
	_, vpnProc := bucketRules(bk.VPN, "VPN")
	return directProc || vpnProc
}

func protectedProcessDescription(bk VPNBuckets) string {
	var groups []string
	for _, group := range []struct{ label, list, target string }{
		{"Напрямую", bk.Direct, "DIRECT"}, {"Через VPN", bk.VPN, "VPN"},
	} {
		rules, _ := bucketRules(group.list, group.target)
		var names []string
		for _, rule := range rules {
			parts := strings.Split(rule, ",")
			if len(parts) >= 2 && parts[0] == "PROCESS-NAME" {
				names = append(names, parts[1])
			}
		}
		if len(names) > 0 {
			if len(names) > 3 {
				names = append(names[:3], "…")
			}
			groups = append(groups, "«"+group.label+"»: "+strings.Join(names, ", "))
		}
	}
	return strings.Join(groups, "; ")
}

// A VPN process rule can be enforced by the managed Mihomo TUN. Its
// encrypted transport and fake-IP range are excluded from winws separately.
// Direct process rules still cannot be enforced by an address-only filter.
func managedVPNProcessProtection(c Config) bool {
	if c.mode() != "generated" || c.DNSMode == "redir-host" || c.TrafficMode == TrafficModeDirect {
		return false
	}
	bk := c.activeBuckets()
	_, direct := bucketRules(bk.Direct, "DIRECT")
	_, vpn := bucketRules(bk.VPN, "VPN")
	return vpn && !direct
}

// Packet filters cannot distinguish a DIRECT PROCESS-NAME or a redir-host
// TUN leg from the same real destination on the direct interface.
func pausedZapretScope(c Config) bool {
	if c.TrafficMode != TrafficModeVPN {
		return false
	}
	domains, ips := zapretScopeContent(c)
	return len(domains)+len(ips) == 0
}

func zapretPolicyConstraint(c Config) error {
	if err := zapretConflict(c); err != nil {
		return fmt.Errorf("Zapret остановлен. %w", err)
	}
	if c.TrafficMode == TrafficModeVPN {
		if _, proc := bucketRules(c.activeBuckets().Zapret, "DIRECT"); proc {
			app.Logf("routing: PROCESS-NAME в списке «Через Zapret» не поддерживается winws; применяются только домены и IP/CIDR")
		}
	}
	return nil
}

func zapretConflict(c Config) error {
	bk := c.activeBuckets()
	if c.mode() == "mixomo" {
		return fmt.Errorf("В Mixomo маршруты задаёт собственный файл. Zapret не может определить, какой трафик нужно исключить из обработки")
	}
	if c.mode() != "off" && c.DNSMode == "redir-host" {
		return fmt.Errorf("В режиме DNS redir-host Zapret не может отличить трафик VPN от прямого. Для совместной работы выберите fake-ip")
	}
	if hasProtectedProcess(bk) && !managedVPNProcessProtection(c) {
		return fmt.Errorf("В «VPN и маршруты» есть правила приложений (PROCESS-NAME) %s. Zapret различает адреса, но не программы. В «Напрямую» замените правило .exe на домен или IP сайта", protectedProcessDescription(bk))
	}
	return nil
}

func joinScopeLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}
