//go:build windows

package astra

import (
	"bytes"
	"net"
	"net/netip"
	"runtime"
	"runtime/debug"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Short Windows lifecycle test. No TUN, DNS, registry or external peers.
// The fixture echoes opaque datagrams. TestASTRAHTTP3 separately verifies
// framing, TLS and application replies using real Mihomo.
func TestASTRAShortStress(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	// ProcessHandleCount includes the Go runtime's worker threads. Keep the
	// worker budget constant and record the cold and warm counts separately.
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(2))
	handles := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetProcessHandleCount")
	sample := func() (uint32, uint64) {
		debug.FreeOSMemory()
		var h uint32
		if ok, _, err := handles.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&h))); ok == 0 {
			t.Fatal(err)
		}
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		threads, _ := runtime.ThreadCreateProfile(nil)
		t.Logf("threads created=%d goroutines=%d heap=%d handles=%d", threads, runtime.NumGoroutine(), m.HeapAlloc, h)
		return h, m.HeapAlloc
	}
	run := func() {
		d, err := StartTransport(true)
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		addr := d.UDP.in.LocalAddr().(*net.UDPAddr)
		echo, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(d.UDP.exit))
		if err != nil {
			t.Fatal(err)
		}
		defer echo.Close()
		done := make(chan struct{})
		go func() {
			defer close(done)
			msg := make([]byte, 1600)
			for {
				n, from, err := echo.ReadFromUDPAddrPort(msg)
				if err != nil {
					return
				}
				if _, err = echo.WriteToUDPAddrPort(msg[:n], from); err != nil {
					return
				}
			}
		}()
		var group sync.WaitGroup
		for i := range 4 {
			group.Add(1)
			go func() {
				defer group.Done()
				conn, err := net.DialUDP("udp4", nil, addr)
				if err != nil {
					t.Error(err)
					return
				}
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(4 * time.Second))
				data := bytes.Repeat([]byte{byte(i + 1)}, 1232)
				buf := make([]byte, len(data))
				for j := range 16 {
					data[0] = byte(j)
					if _, err = conn.Write(data); err != nil {
						t.Error(err)
						return
					}
					if n, err := conn.Read(buf); err != nil || !bytes.Equal(data, buf[:n]) {
						t.Errorf("UDP echo mismatch %d %v", n, err)
						return
					}
				}
			}()
		}
		group.Wait()
		in, _ := d.UDP.Ports()
		d.Close()
		echo.Close()
		<-done
		m := d.Metrics()
		if m.UDPActive != 0 || m.UDPSent != 64 || m.UDPReceived != 64 || m.UDPFailed != 0 {
			t.Fatal(m)
		}
		check, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(localUDP, in)))
		if err != nil {
			t.Fatal(err)
		}
		check.Close()
	}
	sample()
	for range 100 {
		run()
	}
	time.Sleep(100 * time.Millisecond)
	h0, heap0 := sample()
	for round := 0; round < 6; round++ {
		for range 100 {
			run()
		}
		time.Sleep(100 * time.Millisecond)
		sample()
	}
	time.Sleep(200 * time.Millisecond)
	h1, heap1 := sample()
	t.Logf("600 restarts, 2400 flows, 38400 round trips, handles %d -> %d, live heap %d -> %d bytes", h0, h1, heap0, heap1)
	if h1 > h0+12 {
		t.Fatalf("unexpected open handles %d -> %d", h0, h1)
	}
}
