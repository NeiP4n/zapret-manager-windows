package routing

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Hostname resolution for the tunnel exclusions (1.3.18). A winws
// ipset entry — and mihomo's tun.route-exclude-address — understands
// only IP/CIDR, but subscription nodes are often spelled by
// hostname. Until 1.3.18 the server string was written into the
// exclusion file as-is, under a comment claiming the winws loader
// resolves names at engine start; it does not — a hostname entry
// silently excluded nothing, and the tunnel's transport to such a
// node stayed inside the strategies' capture. Resolution therefore
// happens here, when the exclusions are built: results — failures
// included — are cached for resolveCacheTTL and refreshed on every
// Restart, and a failed lookup is logged and skipped — never
// written into the file as a name. Caching failures matters: the
// exclusions are rebuilt far more often than Restart (panel polls,
// writers), and an uncached dead name flooded the log with a
// lookup line every couple of seconds (1.3.20).

const (
	resolveTimeout  = 3 * time.Second
	resolveCacheTTL = 5 * time.Minute
)

// resolveHost is the lookup seam (tests substitute it).
var resolveHost = func(ctx context.Context, host string) ([]string, error) {
	return net.DefaultResolver.LookupHost(ctx, host)
}

type resolveCacheEntry struct {
	ips []string
	at  time.Time
}

var (
	resolveMu    sync.Mutex
	resolveCache = map[string]resolveCacheEntry{}
)

// resolvedOwnEndpoints returns the manager's own tunnel endpoints
// as plain IPs: IP spellings pass through, hostnames are resolved.
// The same list feeds the winws exclusion file (exclude.go) and
// the generated config's route-exclude-address (engine.go).
func resolvedOwnEndpoints(c Config) ([]string, error) {
	seen := map[string]bool{}
	seenHosts := map[string]bool{}
	var out []string
	var errs []error
	for _, s := range ownNodeEndpoints(c) {
		host := strings.ToLower(strings.TrimSuffix(serverHost(s), "."))
		if host == "" || seenHosts[host] {
			continue
		}
		seenHosts[host] = true
		ips := resolveEndpointIPs(s)
		if len(ips) == 0 {
			errs = append(errs, fmt.Errorf("не удалось разрешить адрес VPN-узла %s для исключений Zapret", host))
			continue
		}
		for _, ip := range ips {
			if !seen[ip] {
				seen[ip] = true
				out = append(out, ip)
			}
		}
	}
	sort.Strings(out)
	return out, errors.Join(errs...)
}

// A policy refresh may reuse a still-valid lookup. Do not extend
// its effective lifetime merely because another snapshot was applied.
func ownResolutionStale(nodes []string, now time.Time) bool {
	resolveMu.Lock()
	defer resolveMu.Unlock()
	for _, node := range nodes {
		host := serverHost(node)
		if net.ParseIP(host) != nil {
			continue
		}
		entry, ok := resolveCache[host]
		if !ok || now.Sub(entry.at) >= resolveCacheTTL {
			return true
		}
	}
	return false
}

// resolveEndpointIPs turns one server value into IPs. An optional
// port is stripped; an unresolvable hostname yields nil (and a log
// line), never the name itself.
func resolveEndpointIPs(server string) []string {
	host := serverHost(server)
	if host == "" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil {
		return []string{host}
	}
	resolveMu.Lock()
	if e, ok := resolveCache[host]; ok && time.Since(e.at) < resolveCacheTTL {
		ips := e.ips
		resolveMu.Unlock()
		return ips
	}
	resolveMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), resolveTimeout)
	defer cancel()
	addrs, err := resolveHost(ctx, host)
	if err != nil {
		resolveMu.Lock()
		resolveCache[host] = resolveCacheEntry{ips: nil, at: time.Now()}
		resolveMu.Unlock()
		app.Logf("routing: не удалось разрешить адрес узла %s: %v — узел не попадёт в исключения winws", host, err)
		return nil
	}
	var ips []string
	seen := map[string]bool{}
	for _, a := range addrs {
		if ip := net.ParseIP(a); ip != nil && !seen[a] {
			seen[a] = true
			ips = append(ips, a)
		}
	}
	sort.Strings(ips)
	resolveMu.Lock()
	resolveCache[host] = resolveCacheEntry{ips: ips, at: time.Now()}
	resolveMu.Unlock()
	return ips
}

// serverHost strips an optional port from a server value: "host",
// "host:443", "[2001:db8::1]:443" and a bare IPv6 all yield the
// host part.
func serverHost(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		return h
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		return s[1 : len(s)-1]
	}
	// A bare value with exactly one colon is host:port with a
	// hostname or IPv4 host; several colons mean a bare IPv6.
	if strings.Count(s, ":") == 1 {
		return strings.SplitN(s, ":", 2)[0]
	}
	return s
}

// routePrefixes normalizes exclusion entries for mihomo's
// tun.route-exclude-address. mihomo parses every entry with
// netip.ParsePrefix, so a plain IP — the form resolvedOwnEndpoints
// returns, correct for the winws ipset file — is rejected there
// and fails the WHOLE config test: the engine never starts
// (1.3.19, found live: ParsePrefix("144.31.1.243"): no '/').
// Plain IPs gain their full-length prefix, entries already
// carrying a mask pass through, an optional port is stripped,
// and anything unparsable is dropped with a log line — never
// written into the config as-is.
func routePrefixes(entries []string) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if strings.Contains(e, "/") {
			if _, err := netip.ParsePrefix(e); err == nil {
				out = append(out, e)
			} else {
				app.Logf("routing: исключение %s не похоже на IP/CIDR — пропущено для route-exclude-address", e)
			}
			continue
		}
		host := serverHost(e)
		if addr, err := netip.ParseAddr(host); err == nil {
			bits := 32
			if !addr.Is4() {
				bits = 128
			}
			out = append(out, netip.PrefixFrom(addr, bits).String())
		} else {
			app.Logf("routing: исключение %s не похоже на IP/CIDR — пропущено для route-exclude-address", e)
		}
	}
	return out
}
