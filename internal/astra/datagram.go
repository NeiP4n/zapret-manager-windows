package astra

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

// Datagram carries opaque, authenticated frames between two localhost Mihomo
// endpoints. Only Mihomo knows the IP/port inside a frame. QUIC packets,
// including retransmissions, stay under the application's control.
type Datagram struct {
	in                             *net.UDPConn
	exit                           netip.AddrPort
	Password                       string
	mu                             sync.Mutex
	peers                          map[netip.AddrPort]*net.UDPConn
	wg                             sync.WaitGroup
	closed                         atomic.Bool
	sent, received, failed, opened atomic.Int64
}

const maxPeers = 512
const udpIdle = 90 * time.Second

var localUDP = netip.MustParseAddr("127.0.0.1")

func bindDatagram() (*net.UDPConn, error) {
	return net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(localUDP, 0)))
}
func startDatagram() (*Datagram, error) {
	in, err := bindDatagram()
	if err != nil {
		return nil, err
	}
	exit, err := probeDatagramExit(
		func(ep netip.AddrPort) (net.Listener, error) { return net.Listen("tcp4", ep.String()) },
		func(ep netip.AddrPort) (*net.UDPConn, error) {
			return net.ListenUDP("udp4", net.UDPAddrFromAddrPort(ep))
		},
	)
	if err != nil {
		in.Close()
		return nil, err
	}
	d := &Datagram{in: in, exit: exit, Password: rand.Text(), peers: make(map[netip.AddrPort]*net.UDPConn)}
	d.wg.Add(1)
	go d.receive()
	return d, nil
}

// A managed mixed listener needs the same port for TCP and UDP. Ask the
// kernel for a TCP ephemeral port first (the TCP and UDP available ranges
// can differ), then check UDP while that TCP listener is still reserved.
// A transient rejection must not poison the next attempt. This is a probe,
// not a reservation across the later external managed-listener handoff.
const datagramExitAttempts = 32

func probeDatagramExit(tcpListen func(netip.AddrPort) (net.Listener, error), udpListen func(netip.AddrPort) (*net.UDPConn, error)) (netip.AddrPort, error) {
	var failures []error
	for attempt := 1; attempt <= datagramExitAttempts; attempt++ {
		tcp, err := tcpListen(netip.AddrPortFrom(localUDP, 0))
		if err != nil {
			failures = append(failures, fmt.Errorf("attempt %d TCP allocate: %w", attempt, err))
			continue
		}
		ep := tcp.Addr().(*net.TCPAddr).AddrPort()
		udp, err := udpListen(ep)
		if err != nil {
			tcp.Close()
			failures = append(failures, fmt.Errorf("attempt %d UDP probe: %w", attempt, err))
			continue
		}
		udp.Close()
		tcp.Close()
		return ep, nil
	}
	return netip.AddrPort{}, fmt.Errorf("нет порта для UDP ASTRA (%d попыток): %w", datagramExitAttempts, errors.Join(failures...))
}

func (d *Datagram) Ports() (uint16, uint16) {
	return d.in.LocalAddr().(*net.UDPAddr).AddrPort().Port(), d.exit.Port()
}
func (d *Datagram) receive() {
	defer d.wg.Done()
	defer d.closed.Store(true)
	buf := make([]byte, 65536)
	for {
		n, src, err := d.in.ReadFromUDPAddrPort(buf)
		if err != nil {
			if !errors.Is(err, net.ErrClosed) {
				d.failed.Add(1)
			}
			return
		}
		if src.Addr() != localUDP || src == d.exit || n < 32 {
			d.failed.Add(1)
			continue
		}
		d.mu.Lock()
		if d.closed.Load() {
			d.mu.Unlock()
			return
		}
		up := d.peers[src]
		if up == nil && len(d.peers) < maxPeers {
			up, err = net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(d.exit))
			if err == nil {
				d.peers[src] = up
				d.opened.Add(1)
				d.wg.Add(1)
				go d.replies(src, up)
			}
		}
		if up != nil {
			_ = up.SetReadDeadline(time.Now().Add(udpIdle))
		}
		d.mu.Unlock()
		if up == nil {
			d.failed.Add(1)
			continue
		}
		if _, err = up.Write(buf[:n]); err != nil {
			d.failed.Add(1)
			continue
		}
		d.sent.Add(1)
	}
}
func (d *Datagram) replies(src netip.AddrPort, up *net.UDPConn) {
	defer d.wg.Done()
	defer func() {
		d.mu.Lock()
		delete(d.peers, src)
		d.mu.Unlock()
		up.Close()
	}()
	buf := make([]byte, 65536)
	for {
		n, err := up.Read(buf)
		if err != nil {
			if e, ok := err.(net.Error); !d.closed.Load() && (!ok || !e.Timeout()) {
				d.failed.Add(1)
			}
			return
		}
		if _, err = d.in.WriteToUDPAddrPort(buf[:n], src); err != nil {
			if !d.closed.Load() {
				d.failed.Add(1)
			}
			return
		}
		d.received.Add(1)
		_ = up.SetReadDeadline(time.Now().Add(udpIdle))
	}
}
func (d *Datagram) close() {
	if d == nil {
		return
	}
	d.closed.Store(true)
	d.in.Close()
	d.mu.Lock()
	for _, up := range d.peers {
		up.Close()
	}
	d.mu.Unlock()
	d.wg.Wait()
}
