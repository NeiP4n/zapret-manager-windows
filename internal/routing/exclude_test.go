package routing

import (
	"strings"
	"testing"
)

// 1.3.17: the winws exclusion file always carries the whole tunnel
// set — the fake-ip pool (the TUN leg), the manager's own node
// endpoints and the foreign VPN endpoints — sorted and deduplicated,
// whatever the inputs look like.
func TestTunnelExcludeContent(t *testing.T) {
	got := tunnelExcludeContent(
		[]string{"10.0.0.9", " 10.0.0.9 ", "", "193.32.16.5"},
		[]string{"87.242.102.192", "10.0.0.9"},
		[]string{"203.0.113.7", "87.242.102.192"},
	)
	want := "10.0.0.9\n193.32.16.5\n198.18.0.1/16\n203.0.113.7\n87.242.102.192\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
	if !strings.Contains(got, fakeIPRange) {
		t.Fatal("fake-ip pool missing from the exclusion")
	}
}

// Even with nothing detected and no subscriptions, the pool is there:
// an empty-looking file would leave the TUN leg unprotected.
func TestTunnelExcludeContentEmptyInputs(t *testing.T) {
	if got := tunnelExcludeContent(nil, nil, nil); got != fakeIPRange+"\n" {
		t.Fatalf("got %q, want just the fake-ip pool", got)
	}
}
