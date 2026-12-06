package routing

import (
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
