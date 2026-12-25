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
	if err != nil || !ep.IsValid() || calls < 10 || calls > datagramExitAttempts || len(candidates) != calls {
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
	if ep.IsValid() || !errors.Is(err, denied) || count < 2 || count > datagramExitAttempts {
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
	if ep.IsValid() || !errors.Is(err, denied) || calls < 1 || calls > datagramExitAttempts {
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
	var tcpEphemeral, udpFirst, tcpDenied int
	udpSelected := map[uint16]bool{}
	ep, err := probeDatagramExit(func(ep netip.AddrPort) (net.Listener, error) {
		if ep.Port() == 0 {
			tcpEphemeral++
		}
		if udpSelected[ep.Port()] {
			tcpDenied++
			return nil, denied
		}
		return testTCP(ep)
	}, func(ep netip.AddrPort) (*net.UDPConn, error) {
		conn, err := testUDP(ep)
		if ep.Port() == 0 && err == nil {
			udpFirst++
			udpSelected[conn.LocalAddr().(*net.UDPAddr).AddrPort().Port()] = true
		}
		return conn, err
	})
	if err != nil || !ep.IsValid() || udpFirst != 0 || tcpDenied != 0 || tcpEphemeral == 0 {
		t.Errorf("TCP permissions: valid=%v UDP-first=%d TCP denied=%d ephemeral=%d err=%v", ep.IsValid(), udpFirst, tcpDenied, tcpEphemeral, err)
	}
}

// A kernel allocator can return a long consecutive run of ports usable by
// TCP, but denied by UDP. Only a dispersed explicit candidate can recover.
func TestDatagramAllocatorDispersesKernelDenial(t *testing.T) {
	denied := errors.New("synthetic opposite-protocol permission denied")
	kernel := false
	var kernelCalls int
	explicit := map[uint16]bool{}
	ep, err := probeDatagramExit(func(ep netip.AddrPort) (net.Listener, error) {
		kernel = ep.Port() == 0
		if kernel {
			kernelCalls++
		} else {
			if explicit[ep.Port()] {
				t.Errorf("duplicate explicit port %d", ep.Port())
			}
			explicit[ep.Port()] = true
			if len(explicit) <= 8 {
				return nil, denied
			}
		}
		return testTCP(ep)
	}, func(ep netip.AddrPort) (*net.UDPConn, error) {
		if kernel || len(explicit) <= 16 {
			return nil, denied
		}
		return testUDP(ep)
	})
	if err != nil || !ep.IsValid() || kernelCalls != 4 || len(explicit) < 17 || len(explicit) > 128 {
		t.Errorf("dispersed recovery: valid=%v kernel=%d explicit=%d err=%v", ep.IsValid(), kernelCalls, len(explicit), err)
	}
}

func TestDatagramAllocatorBoundedDistinctProbes(t *testing.T) {
	denied := errors.New("synthetic no shared port")
	var kernel int
	explicit := map[uint16]bool{}
	ep, err := probeDatagramExit(func(ep netip.AddrPort) (net.Listener, error) {
		if ep.Port() == 0 {
			kernel++
		} else {
			if ep.Port() < 49152 || explicit[ep.Port()] {
				t.Errorf("invalid or duplicate explicit port %d", ep.Port())
			}
			explicit[ep.Port()] = true
		}
		return nil, denied
	}, func(netip.AddrPort) (*net.UDPConn, error) {
		t.Error("UDP attempted when TCP failed")
		return nil, denied
	})
	if ep.IsValid() || !errors.Is(err, denied) || kernel != 4 || len(explicit) != 128 {
		t.Errorf("bounded failure: valid=%v kernel=%d explicit=%d raw=%v", ep.IsValid(), kernel, len(explicit), errors.Is(err, denied))
	}
}
