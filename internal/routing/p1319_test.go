package routing

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// route-exclude-address entries must all be prefixes: mihomo
// parses them with netip.ParsePrefix, and a plain IP fails the
// whole config test — the engine never starts (1.3.19).
func TestRoutePrefixes(t *testing.T) {
	got := routePrefixes([]string{
		"144.31.1.243",     // plain IPv4 -> /32
		"203.0.113.5:443",  // port stripped -> /32
		"2001:db8::1",      // plain IPv6 -> /128
		"192.168.0.0/16",   // CIDR passes through
		"2001:db8::/32",    // CIDR6 passes through
		"node.example.com", // a name is dropped, never written
		"999.1.1.1",        // garbage is dropped
		"",                 // empty is dropped
	})
	want := "144.31.1.243/32,203.0.113.5/32,2001:db8::1/128,192.168.0.0/16,2001:db8::/32"
	if strings.Join(got, ",") != want {
		t.Fatalf("routePrefixes = %v", got)
	}
}

// A busy foreign client's endpoint set churns every minute; that
// alone must not count as a material change, or the minute tick
// restarts the engine forever (1.3.20).
func TestForeignMaterialEqualIncludesEndpoints(t *testing.T) {
	a := ForeignSnapshot{Names: []string{"Clash Verge"}, Exes: []string{"clash-verge.exe"}, Endpoints: []string{"203.0.113.1"}}
	b := ForeignSnapshot{Names: []string{"Clash Verge"}, Exes: []string{"clash-verge.exe"}, Endpoints: []string{"203.0.113.2", "203.0.113.3"}}
	if foreignMaterialEqual(a, b) {
		t.Fatal("new endpoint must trigger policy refresh")
	}
	b.Endpoints = a.Endpoints
	b.Exes = []string{"clash-verge.exe", "sing-box.exe"}
	if foreignMaterialEqual(a, b) {
		t.Fatal("a new foreign client must be material")
	}
	b.Exes = a.Exes
	b.ForeignTUN = true
	if foreignMaterialEqual(a, b) {
		t.Fatal("a foreign TUN appearing must be material")
	}
}

// A failed lookup is cached for the TTL: however often the
// exclusions are rebuilt, a dead name costs one lookup and one
// log line per window, not one per rebuild (1.3.20).
func TestResolveFailureIsCached(t *testing.T) {
	old := resolveHost
	defer func() { resolveHost = old }()
	calls := 0
	resolveHost = func(ctx context.Context, host string) ([]string, error) {
		calls++
		return nil, fmt.Errorf("no such host")
	}
	if got := resolveEndpointIPs("dead-1319.example.com"); got != nil {
		t.Fatalf("failed lookup must yield nil, got %v", got)
	}
	if got := resolveEndpointIPs("dead-1319.example.com"); got != nil {
		t.Fatalf("cached failure must yield nil, got %v", got)
	}
	if calls != 1 {
		t.Fatalf("resolveHost called %d times, want 1 (failure not cached)", calls)
	}
}
