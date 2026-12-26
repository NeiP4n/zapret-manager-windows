package routing

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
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
// included — are cached and refreshed on every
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
	return lookupRealEndpoint(ctx, host, engineProcRunning(), queryControllerDNS, net.DefaultResolver.LookupHost)
}

// Windows DNS can be intercepted by Mihomo's fake-IP TUN. Its controller
// query endpoint resolves through Mihomo's upstream DNS without returning
// the synthetic address handed to applications.
func queryControllerDNS(ctx context.Context, host string) ([]string, error) {
	var reply struct {
		Status int `json:"Status"`
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	path := "/dns/query?name=" + url.QueryEscape(host) + "&type=A"
	if err := doCtrl(ctx, resolveTimeout, "GET", path, nil, &reply); err != nil {
		return nil, err
	}
	if reply.Status != 0 {
		return nil, fmt.Errorf("DNS-код %d", reply.Status)
	}
	var ips []string
	for _, answer := range reply.Answer {
		if answer.Type == 1 || answer.Type == 28 {
			ips = append(ips, answer.Data)
		}
	}
	return ips, nil
}

var fakeIPPool = netip.MustParsePrefix("198.18.0.0/15")

func realEndpointIPs(values []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, value := range values {
		ip, err := netip.ParseAddr(value)
		if err != nil || ip.IsUnspecified() || fakeIPPool.Contains(ip.Unmap()) {
			continue
		}
		s := ip.Unmap().String()
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func lookupRealEndpoint(ctx context.Context, host string, controllerRunning bool,
	controller, system func(context.Context, string) ([]string, error)) ([]string, error) {
	if controllerRunning {
		// A controller warming up must leave time for the OS resolver.
		budget := resolveTimeout
		if deadline, ok := ctx.Deadline(); ok {
			budget = min(budget, time.Until(deadline))
		}
		first, cancel := context.WithTimeout(ctx, budget*2/3)
		ips, err := controller(first, host)
		cancel()
		if err == nil {
			if real := realEndpointIPs(ips); len(real) > 0 {
				return real, nil
			}
		}
	}
	ips, err := system(ctx, host)
	if err != nil {
		return nil, err
	}
	if real := realEndpointIPs(ips); len(real) > 0 {
		return real, nil
	}
	return nil, fmt.Errorf("DNS не вернул реальный адрес VPN-узла")
}

type resolveCacheEntry struct {
	ips []string
	at  time.Time
}

func (e resolveCacheEntry) fresh(now time.Time) bool {
	ttl := resolveCacheTTL
	if len(e.ips) == 0 {
		ttl = 15 * time.Second
	}
	return now.Sub(e.at) < ttl
}

var (
	resolveMu    sync.Mutex
	resolveCache = map[string]resolveCacheEntry{}
)

func endpointHost(server string) string {
	return strings.ToLower(strings.TrimSuffix(serverHost(server), "."))
}

// A freshly started controller provides a new DNS path. Keep successful
// lookups, but let the boot retry recheck failures immediately.
func forgetFailedLookups(nodes []string) {
	resolveMu.Lock()
	defer resolveMu.Unlock()
	for _, node := range nodes {
		host := endpointHost(node)
		if len(resolveCache[host].ips) == 0 {
			delete(resolveCache, host)
		}
	}
}

// resolvedOwnEndpoints returns the manager's own tunnel endpoints
// as plain IPs: IP spellings pass through, hostnames are resolved.
// The same list feeds the winws exclusion file (exclude.go) and
// the generated config's route-exclude-address (engine.go).
func resolvedOwnEndpoints(c Config, parent ...context.Context) ([]string, error) {
	ctx, cancel := context.WithTimeout(routingContext(parent...), 12*time.Second)
	defer cancel()
	hosts := map[string]bool{}
	var errs []error
	for _, server := range ownNodeEndpoints(c) {
		host := endpointHost(server)
		if !validServerAddress(server) {
			errs = append(errs, fmt.Errorf("не удалось разрешить адрес VPN-узла %s: неверный адрес сервера", host))
			continue
		}
		if host != "" {
			hosts[host] = true
		}
	}
	type result struct {
		host string
		ips  []string
	}
	jobs := make(chan string, len(hosts))
	results := make(chan result, len(hosts))
	for host := range hosts {
		jobs <- host
	}
	close(jobs)
	workers := len(hosts)
	if workers > 8 {
		workers = 8
	}
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for host := range jobs {
				if ctx.Err() != nil {
					results <- result{host: host}
					continue
				}
				results <- result{host, resolveEndpointIPsContext(ctx, host)}
			}
		}()
	}
	wg.Wait()
	close(results)
	seen := map[string]bool{}
	var out []string
	for r := range results {
		if len(r.ips) == 0 {
			errs = append(errs, fmt.Errorf("не удалось разрешить адрес VPN-узла %s для исключений Zapret", r.host))
		}
		for _, ip := range r.ips {
			if !seen[ip] {
				seen[ip] = true
				out = append(out, ip)
			}
		}
	}
	if err := ctx.Err(); err != nil {
		errs = append(errs, err)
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
		host := endpointHost(node)
		if !validServerAddress(node) {
			continue
		}
		if net.ParseIP(host) != nil {
			continue
		}
		entry, ok := resolveCache[host]
		if !ok || !entry.fresh(now) {
			return true
		}
	}
	return false
}

// resolveEndpointIPs turns one server value into IPs. An optional
// port is stripped; an unresolvable hostname yields nil (and a log
// line), never the name itself.
func resolveEndpointIPs(server string) []string {
	return resolveEndpointIPsContext(context.Background(), server)
}

func resolveEndpointIPsContext(parent context.Context, server string) []string {
	host := endpointHost(server)
	if host == "" {
		return nil
	}
	if ip := net.ParseIP(host); ip != nil {
		return realEndpointIPs([]string{host})
	}
	resolveMu.Lock()
	if e, ok := resolveCache[host]; ok && e.fresh(time.Now()) {
		ips := e.ips
		resolveMu.Unlock()
		return ips
	}
	resolveMu.Unlock()
	ctx, cancel := context.WithTimeout(parent, resolveTimeout)
	defer cancel()
	addrs, err := resolveHost(ctx, host)
	if err != nil {
		if parent.Err() != nil {
			return nil
		}
		resolveMu.Lock()
		resolveCache[host] = resolveCacheEntry{ips: nil, at: time.Now()}
		resolveMu.Unlock()
		app.Logf("routing: не удалось разрешить адрес узла %s: %v — узел не попадёт в исключения winws", host, err)
		return nil
	}
	ips := realEndpointIPs(addrs)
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
