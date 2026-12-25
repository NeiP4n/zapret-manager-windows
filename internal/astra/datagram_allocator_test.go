package astra

import (
	"errors"
	"net"
	"net/netip"
	"testing"
)

func testTCP(ep netip.AddrPort) (net.Listener, error) {
	return net.Listen("tcp4", ep.String())
}
func testUDP(ep netip.AddrPort) (*net.UDPConn, error) {
	return net.ListenUDP("udp4", net.UDPAddrFromAddrPort(ep))
}

func TestDatagramAllocatorRecoversCollision(t *testing.T) {
	// All sockets are local and ephemeral; failures are injected, not
	// caused by changing the host's available port ranges.
	collision := errors.New("synthetic UDP port collision")
	calls := 0
	var candidates []netip.AddrPort
	tcp := func(ep netip.AddrPort) (net.Listener, error) {
		if ep.Port() != 0 {
			t.Error("TCP port must be selected by the kernel first")
		}
		l, err := testTCP(ep)
		if err == nil {
			candidates = append(candidates, l.Addr().(*net.TCPAddr).AddrPort())
		}
		return l, err
	}
	udp := func(ep netip.AddrPort) (*net.UDPConn, error) {
		calls++
		if ep.Port() == 0 {
			t.Error("UDP must probe the selected TCP endpoint")
		}
		if calls <= 9 {
			return nil, collision
		}
		return testUDP(ep)
	}
	ep, err := probeDatagramExit(tcp, udp)
	if err != nil || !ep.IsValid() || calls < 10 || calls > 32 || len(candidates) != calls {
		t.Errorf("collision recovery: valid=%v calls=%d TCP probes=%d err=%v", ep.IsValid(), calls, len(candidates), err)
	}
	// Both protocol reservations (successful and unsuccessful) must be
	// released before handing the port to the managed listener.
	for _, c := range candidates {
		ln, err := testTCP(c)
		if err != nil {
			t.Errorf("TCP probe leaked: %v", err)
		} else {
			ln.Close()
		}
	}
	if ep.IsValid() {
		u, err := testUDP(ep)
		if err != nil {
			t.Errorf("UDP probe leaked: %v", err)
		} else {
			u.Close()
		}
	}
}

func TestDatagramAllocatorPreservesFailure(t *testing.T) {
	denied := errors.New("synthetic bind denial")
	count := 0
	var candidates []netip.AddrPort
	tcp := func(ep netip.AddrPort) (net.Listener, error) {
		l, err := testTCP(ep)
		if err == nil {
			candidates = append(candidates, l.Addr().(*net.TCPAddr).AddrPort())
		}
		return l, err
	}
	udp := func(netip.AddrPort) (*net.UDPConn, error) {
		count++
		return nil, denied
	}
	ep, err := probeDatagramExit(tcp, udp)
	if ep.IsValid() || !errors.Is(err, denied) || count < 2 || count > 32 {
		t.Errorf("bounded failure: valid=%v calls=%d raw error retained=%v", ep.IsValid(), count, errors.Is(err, denied))
	}
	for _, c := range candidates {
		l, err := testTCP(c)
		if err != nil {
			t.Errorf("failed probe leaked: %v", err)
		} else {
			l.Close()
		}
	}
}

func TestDatagramAllocatorReportsTCPFailure(t *testing.T) {
	denied := errors.New("synthetic TCP allocation denial")
	calls := 0
	ep, err := probeDatagramExit(func(netip.AddrPort) (net.Listener, error) {
		calls++
		return nil, denied
	}, testUDP)
	if ep.IsValid() || !errors.Is(err, denied) || calls < 1 || calls > 32 {
		t.Errorf("TCP failure: valid=%v attempts=%d raw error=%v", ep.IsValid(), calls, errors.Is(err, denied))
	}
}

// Exercise the actual StartTransport entry point with repeated dual protocol
// loopback binds. The independent Windows stress also verifies echo traffic,
// memory and handles, so this is not a replacement for that acceptance gate.
func TestDatagramAllocatorLoopbackRestarts(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	for i := 0; i < 700; i++ {
		d, err := StartTransport(true)
		if err != nil {
			t.Fatalf("restart %d: %v", i, err)
		}
		ep := d.UDP.exit
		in, _ := d.UDP.Ports()
		tcp, err := testTCP(ep)
		if err != nil {
			d.Close()
			t.Fatalf("restart %d TCP handoff: %v", i, err)
		}
		udp, err := testUDP(ep)
		if err != nil {
			tcp.Close()
			d.Close()
			t.Fatalf("restart %d UDP handoff: %v", i, err)
		}
		udp.Close()
		tcp.Close()
		d.Close()
		check, err := testUDP(netip.AddrPortFrom(localUDP, in))
		if err != nil {
			t.Fatalf("restart %d ingress leaked: %v", i, err)
		}
		check.Close()
	}
	t.Log("700/700 actual dual-protocol binds and ingress release")
}

// Mirrors Nee's Windows raw failure: UDP allocation succeeds, but binding
// the chosen UDP-first port for TCP is forbidden by the OS. The actual
// system exclusion policy is not assumed or changed by this test fixture.
func TestDatagramAllocatorTCPDeniedUDPFirst(t *testing.T) {
	denied := errors.New("synthetic TCP permission denied for UDP-first port")
	var tcpEphemeral, tcpExplicit int
	ep, err := probeDatagramExit(func(ep netip.AddrPort) (net.Listener, error) {
		if ep.Port() != 0 {
			tcpExplicit++
			return nil, denied
		}
		tcpEphemeral++
		return testTCP(ep)
	}, testUDP)
	if err != nil || !ep.IsValid() || tcpExplicit != 0 || tcpEphemeral == 0 {
		t.Errorf("TCP permissions: valid=%v explicit=%d ephemeral=%d err=%v", ep.IsValid(), tcpExplicit, tcpEphemeral, err)
	}
}
