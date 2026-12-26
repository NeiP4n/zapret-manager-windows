package astra

import (
	"crypto/rand"
	"errors"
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
	// The return port must be available to both the TCP and UDP sides of
	// the managed listener. Only reserve it while constructing the config.
	// On Windows, consecutive UDP ports can fall inside an entire TCP
	// exclusion range (and vice versa). Let the OS choose a free TCP port
	// first and try the same port for UDP while the TCP listener is held.
	var exit netip.AddrPort
	var lastErr error
	for range 256 {
		tcp, e := net.ListenTCP("tcp4", &net.TCPAddr{IP: localUDP.AsSlice()})
		if e != nil {
			lastErr = e
			break
		}
		ep := tcp.Addr().(*net.TCPAddr).AddrPort()
		candidate, e := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(ep))
		tcp.Close()
		if e == nil {
			candidate.Close()
			exit = ep
			break
		}
		lastErr = e
	}
	if !exit.IsValid() {
		in.Close()
		return nil, errors.Join(errors.New("нет порта для UDP ASTRA"), lastErr)
	}
	d := &Datagram{in: in, exit: exit, Password: rand.Text(), peers: make(map[netip.AddrPort]*net.UDPConn)}
	d.wg.Add(1)
	go d.receive()
	return d, nil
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
