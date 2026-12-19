package doh

import (
	"testing"
)

func TestWindowsStatusDoesNotClaimProxyRunning(t *testing.T) {
	isolatedStatusConfig(t)
	resetDoH(Config{Enabled: true, Mode: "windows", Provider: "https://192.0.2.1/dns-query", NativeIPs: []string{"192.0.2.1"}})
	st := Status(false)
	if !st.Enabled || st.Mode != "windows" {
		t.Fatalf("test config was not loaded: %+v", st)
	}
	if st.Running || st.NativeDNS != "unverified" || st.BootCheck.Need {
		t.Fatal("a configured Windows mode without an adapter observation is not a running proxy")
	}
}

func TestNativeDNSObservation(t *testing.T) {
	want := []string{"192.0.2.1", "192.0.2.2"}
	for _, c := range []struct {
		name                 string
		configured           []string
		adapters             []Adapter
		skip, failed, direct bool
		status               string
	}{
		{name: "configured but not observed", configured: want, skip: true, status: "unverified"},
		{name: "cannot enumerate", configured: want, failed: true, status: "unavailable"},
		{name: "no active adapters", configured: want, status: "no_adapters"},
		{name: "empty recorded resolver list", status: "unapplied"},
		{name: "direct mode", configured: want, direct: true, status: "suspended"},
		{name: "matches with order and duplicates", configured: want, adapters: []Adapter{{Current: "192.0.2.2, 192.0.2.1,192.0.2.1"}}, status: "matches"},
		{name: "an adapter has unrelated IPv6", configured: want, adapters: []Adapter{{Current: "192.0.2.2,192.0.2.1"}, {Current: "192.0.2.1,192.0.2.2,2001:db8::1"}}, status: "different"},
		{name: "an adapter has no resolvers", configured: want, adapters: []Adapter{{Current: "192.0.2.2,192.0.2.1"}, {Current: ""}}, status: "different"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := nativeDNSStatus(c.configured, c.adapters, c.skip, c.failed, c.direct); got != c.status {
				t.Fatalf("status = %q, want %q", got, c.status)
			}
		})
	}
}

func TestDecodeAdapterSnapshotDistinguishesReadErrors(t *testing.T) {
	for _, c := range []struct {
		input string
		want  int
		fail  bool
	}{
		{input: "[]", want: 0},
		{input: "[{\"idx\":2,\"name\":\"Ethernet\",\"current\":\"192.0.2.1\"}]", want: 1},
		{input: "{\"idx\":2,\"name\":\"Ethernet\"}", want: 1},
		{input: "", fail: true},
		{input: "null", fail: true},
		{input: "[{},{}]", fail: true},
		{input: "unexpected warning from the adapter shell", fail: true},
	} {
		got, err := decodeAdapterSnapshot(c.input)
		if (err != nil) != c.fail || len(got) != c.want {
			t.Errorf("%q: got %d items and %v, want %d items, fail=%t", c.input, len(got), err, c.want, c.fail)
		}
	}
}
