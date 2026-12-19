package netmeasure

import (
	"reflect"
	"testing"
)

func TestChooseRealPeers(t *testing.T) {
	p := Choose([]string{"127.0.0.1", "198.18.0.10", "192.0.2.3", "192.0.2.3", "2001:db8::3", "192.0.2.4"}, nil, true)
	if p.State != "no_reply" || p.Address != "192.0.2.3" || !reflect.DeepEqual(p.Peers, []string{"192.0.2.3", "2001:db8::3"}) {
		t.Fatalf("%+v", p)
	}
}
func TestChooseUnmeasurable(t *testing.T) {
	for _, tc := range []struct {
		addr  []string
		udp   bool
		state string
	}{
		{[]string{"::ffff:198.19.1.1", "127.0.0.1"}, true, Fake},
		{[]string{"::1", "fe80::1"}, false, Local}, {nil, true, UDP}, {[]string{"::", "255.255.255.255"}, false, Unknown},
	} {
		p := Choose(tc.addr, nil, tc.udp)
		if p.State != tc.state || len(p.Peers) != 0 || p.TCP != nil {
			t.Fatalf("%+v", p)
		}
	}
}
func TestChooseMeasuredSocket(t *testing.T) {
	p := Choose([]string{"198.18.0.8", "192.0.2.6", "2001:db8::4"}, map[string]int{"198.18.0.8": 0, "2001:db8::4": 13}, false)
	if p.Address != "2001:db8::4" || p.State != "tcp" || p.TCP == nil || *p.TCP != 13 || p.Peers != nil {
		t.Fatalf("%+v", p)
	}
}
