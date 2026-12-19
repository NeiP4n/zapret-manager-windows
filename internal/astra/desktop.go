package astra

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/zapretmanager/zmwin/internal/astra/sdk/pkg/transport"
	"golang.org/x/net/proxy"
)

// Desktop connects two private loopback endpoints. Mihomo selects the application
// and owns DNS and the final outbound. There is deliberately no direct dial here.
type Desktop struct {
	UDP                                                *Datagram
	Port, ExitPort                                     int
	Password, ExitPassword                             string
	server                                             *http.Server
	cancel                                             context.CancelFunc
	dial                                               proxy.ContextDialer
	slots                                              chan struct{}
	active, opened, failed, fragmented, sent, received atomic.Int64
	closed                                             atomic.Bool
}

type Metrics struct {
	UDPSent     int64 `json:"udp_sent"`
	UDPReceived int64 `json:"udp_received"`
	UDPFailed   int64 `json:"udp_failed"`
	UDPActive   int   `json:"udp_active"`
	UDPOpened   int64 `json:"udp_opened"`
	Active      int64 `json:"active"`
	Opened      int64 `json:"opened"`
	Failed      int64 `json:"failed"`
	Fragmented  int64 `json:"fragmented"`
	Sent        int64 `json:"sent"`
	Received    int64 `json:"received"`
}

func (d *Desktop) Metrics() Metrics {
	m := Metrics{Active: d.active.Load(), Opened: d.opened.Load(), Failed: d.failed.Load(), Fragmented: d.fragmented.Load(), Sent: d.sent.Load(), Received: d.received.Load()}
	if u := d.UDP; u != nil {
		u.mu.Lock()
		m.UDPActive = len(u.peers)
		u.mu.Unlock()
		m.UDPSent = u.sent.Load()
		m.UDPReceived = u.received.Load()
		m.UDPFailed = u.failed.Load()
		m.UDPOpened = u.opened.Load()
	}
	return m
}

func StartDesktop() (*Desktop, error) { return StartTransport(false) }

func StartTransport(udp bool) (*Desktop, error) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	exit, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		ln.Close()
		return nil, err
	}
	defer exit.Close() // Mihomo binds this port when the validated config is applied.
	d := &Desktop{Port: ln.Addr().(*net.TCPAddr).Port, ExitPort: exit.Addr().(*net.TCPAddr).Port,
		Password: rand.Text(), ExitPassword: rand.Text(), slots: make(chan struct{}, 256)}
	dial, err := proxy.SOCKS5("tcp", exit.Addr().String(), &proxy.Auth{User: "astra", Password: d.ExitPassword}, &net.Dialer{Timeout: 8 * time.Second})
	if err != nil {
		ln.Close()
		return nil, err
	}
	if udp {
		d.UDP, err = startDatagram()
		if err != nil {
			ln.Close()
			return nil, err
		}
	}
	d.dial = dial.(proxy.ContextDialer)
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	d.server = &http.Server{Handler: d, ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 8192, WriteTimeout: 18 * time.Second, IdleTimeout: 10 * time.Second,
		ErrorLog: log.New(io.Discard, "", 0), BaseContext: func(net.Listener) context.Context { return ctx }}
	go func() { defer cancel(); defer d.closed.Store(true); _ = d.server.Serve(ln) }()
	return d, nil
}

// ExitReady checks negotiation only, without sending a destination or credentials.
func (d *Desktop) ExitReady(ctx context.Context) bool {
	if !d.Running() {
		return false
	}
	c, err := (&net.Dialer{Timeout: 350 * time.Millisecond}).DialContext(ctx, "tcp4", "127.0.0.1:"+strconv.Itoa(d.ExitPort))
	if err != nil {
		return false
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(500 * time.Millisecond))
	if _, err = c.Write([]byte{5, 2, 0, 2}); err != nil {
		return false
	}
	var choice [2]byte
	_, err = io.ReadFull(c, choice[:])
	return err == nil && choice == [2]byte{5, 2}
}

func (d *Desktop) Running() bool {
	return d != nil && !d.closed.Load() && (d.UDP == nil || !d.UDP.closed.Load())
}
func (d *Desktop) Close() {
	if d == nil {
		return
	}
	d.closed.Store(true)
	d.cancel() // Server.Close does not own hijacked sockets.
	_ = d.server.Close()
	d.UDP.close()
}

func (d *Desktop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	expected := "Basic " + base64.StdEncoding.EncodeToString([]byte("astra:"+d.Password))
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("Proxy-Authorization")), []byte(expected)) != 1 {
		w.Header().Set("Proxy-Authenticate", `Basic realm="ASTRA"`)
		http.Error(w, "proxy authentication required", 407)
		return
	}
	host, port, err := net.SplitHostPort(r.Host)
	p, e := strconv.ParseUint(port, 10, 16)
	if r.Method != "CONNECT" || r.ContentLength != 0 || len(r.TransferEncoding) > 0 || err != nil || e != nil || p == 0 || !transport.ValidHTTPSName(host) {
		http.Error(w, "invalid tunnel", 400)
		return
	}
	if ip, err := netip.ParseAddr(host); err == nil && (!ip.Unmap().IsGlobalUnicast() || ip.Unmap().IsPrivate()) {
		http.Error(w, "local destination", 403)
		return
	}
	select {
	case d.slots <- struct{}{}:
		defer func() { <-d.slots }()
	default:
		d.failed.Add(1)
		http.Error(w, "busy", 503)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	up, err := d.dial.DialContext(ctx, "tcp", r.Host)
	cancel()
	if err != nil {
		d.failed.Add(1)
		http.Error(w, "upstream unavailable", 502)
		return
	}
	defer up.Close()
	client, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		d.failed.Add(1)
		return
	}
	defer client.Close()
	stop := context.AfterFunc(r.Context(), func() { client.Close(); up.Close() })
	defer stop()
	_ = client.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err = io.WriteString(client, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	_ = client.SetDeadline(time.Time{})
	d.opened.Add(1)
	d.active.Add(1)
	defer d.active.Add(-1)
	done := make(chan error, 1)
	go func() {
		writer := counterWriter{up, &d.sent}
		if p == 443 {
			_ = client.SetReadDeadline(time.Now().Add(15 * time.Second))
			_ = up.SetWriteDeadline(time.Now().Add(15 * time.Second))
			split, err := firstRecord(writer, rw.Reader)
			_ = client.SetReadDeadline(time.Time{})
			_ = up.SetWriteDeadline(time.Time{})
			if split {
				d.fragmented.Add(1)
			}
			if err != nil {
				up.Close()
				done <- err
				return
			}
		}
		_, err := io.Copy(writer, rw.Reader)
		if tcp, ok := up.(interface{ CloseWrite() error }); ok && err == nil {
			_ = tcp.CloseWrite()
			_ = up.SetReadDeadline(time.Now().Add(30 * time.Second))
		} else {
			up.Close()
		}
		done <- err
	}()
	_, readErr := io.Copy(counterWriter{client, &d.received}, up)
	client.Close()
	up.Close()
	writeErr := <-done
	if r.Context().Err() == nil && (unexpected(readErr) || unexpected(writeErr)) {
		d.failed.Add(1)
	}
}

func unexpected(err error) bool {
	return err != nil && !errors.Is(err, net.ErrClosed) && !errors.Is(err, io.EOF)
}

type counterWriter struct {
	io.Writer
	count *atomic.Int64
}

func (w counterWriter) Write(b []byte) (int, error) {
	n, e := w.Writer.Write(b)
	w.count.Add(int64(n))
	return n, e
}

// A09. Reframe only a complete, unencrypted ClientHello. The application
// performs TLS, including ECH, certificate verification and ALPN. Preserve
// handshake bytes exactly and never replay a stream on error.
func firstRecord(w io.Writer, r *bufio.Reader) (bool, error) {
	first, err := r.Peek(1)
	if err != nil {
		return false, err
	}
	if first[0] != 22 {
		return false, nil
	}
	h, err := r.Peek(5)
	if err != nil {
		return false, err
	}
	n := int(binary.BigEndian.Uint16(h[3:]))
	if h[1] != 3 || h[2] > 3 || n < 64 || n > 16384 {
		return false, nil
	}
	data := make([]byte, n+5)
	if _, err = io.ReadFull(r, data); err != nil {
		return false, err
	}
	body := data[5:]
	if body[0] != 1 || int(binary.BigEndian.Uint32(body[:4])&0xffffff) != n-4 {
		_, err = w.Write(data)
		return false, err
	}
	cut := helloBoundary(body)
	if cut == 0 {
		_, err = w.Write(data)
		return false, err
	}
	out := make([]byte, 0, len(data)+5)
	for _, part := range [][]byte{body[:cut], body[cut:]} {
		out = append(out, data[:3]...)
		out = binary.BigEndian.AppendUint16(out, uint16(len(part)))
		out = append(out, part...)
	}
	_, err = w.Write(out)
	return err == nil, err
}

// Parse length-prefixed vectors without retaining or logging server names.
func helloBoundary(b []byte) int {
	if len(b) < 39 {
		return 0
	}
	i := 38
	for _, size := range []int{1, 2, 1} {
		if i+size > len(b) {
			return 0
		}
		n := int(b[i])
		if size == 2 {
			n = int(binary.BigEndian.Uint16(b[i:]))
		}
		i += size + n
	}
	if i+2 > len(b) || int(binary.BigEndian.Uint16(b[i:])) != len(b)-i-2 {
		return 0
	}
	for i += 2; i+4 <= len(b); {
		typ, n := binary.BigEndian.Uint16(b[i:]), int(binary.BigEndian.Uint16(b[i+2:]))
		i += 4
		if i+n > len(b) {
			return 0
		}
		if typ == 0 && n >= 7 && int(binary.BigEndian.Uint16(b[i:])) == n-2 && b[i+2] == 0 && int(binary.BigEndian.Uint16(b[i+3:])) == n-5 {
			return i + 5 + (n-5)/2
		}
		i += n
	}
	return 0
}
