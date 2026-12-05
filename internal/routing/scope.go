package routing

import (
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
	seen := map[string]bool{}
	for _, l := range splitLines(c.activeBuckets().Zapret) {
		r, ok := bucketEntry(l, "DIRECT")
		if !ok {
			continue
		}
		parts := strings.SplitN(r, ",", 3)
		switch parts[0] {
		case "DOMAIN-SUFFIX":
			if d := parts[1]; !seen["d:"+d] {
				seen["d:"+d] = true
				domains = append(domains, d)
			}
		case "IP-CIDR", "IP-CIDR6":
			if ip := parts[1]; !seen["i:"+ip] {
				seen["i:"+ip] = true
				ips = append(ips, ip)
			}
		}
	}
	sort.Strings(domains)
	sort.Strings(ips)
	return domains, ips
}

// WriteScope maintains the scope files for the current config. The
// files are written even when the bucket is empty — presence is the
// signal: an empty scope refuses the engine start (zapret's
// checkScope) instead of letting the full strategy loose.
func WriteScope(c Config) {
	switch c.TrafficMode {
	case TrafficModeVPN, TrafficModeDirect:
		domains, ips := zapretScopeContent(c)
		_ = app.WriteText(zapret.ScopeHostlistPath(), joinScopeLines(domains))
		_ = app.WriteText(zapret.ScopeIpsetPath(), joinScopeLines(ips))
	default: // "" (not chosen) and TrafficModeZapret: no scope
		_ = os.Remove(zapret.ScopeHostlistPath())
		_ = os.Remove(zapret.ScopeIpsetPath())
	}
}

func joinScopeLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}
