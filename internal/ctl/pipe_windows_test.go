package ctl

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// TestPipeSlowReaderGetsFullResponse is the 1.3.11 regression
// test. The incident: the host wrote the status response and
// disconnected at once; DisconnectNamedPipe discards whatever the
// client has not read yet, and the companion — draining the
// response byte-by-byte — kept a few bytes and a broken pipe, so
// EVERY status call failed with a truncated JSON while connect
// and ACL were fine. This test's client deliberately reads one
// byte at a time with pauses (far slower than the real readLine
// ever was): without FlushFileBuffers on the server it receives a
// prefix and ERROR_BROKEN_PIPE; with it, the full line arrives.
func TestPipeSlowReaderGetsFullResponse(t *testing.T) {
	old := pipeName
	pipeName = fmt.Sprintf(`\\.\pipe\ZapretManagerCtlTest-%d`, os.Getpid())
	defer func() { pipeName = old }()
	go Serve()

	line := slowCall(t, `{"cmd":"status"}`+"\n")
	var resp Response
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		t.Fatalf("response is not valid JSON: %v (line %q)", err, line)
	}
	if !resp.OK || resp.Status == nil {
		t.Fatalf("response not OK: %+v", resp)
	}

	// The fast path (the real client) must work against the same
	// server instance loop.
	resp2, err := Call(Request{Cmd: CmdStatus})
	if err != nil {
		t.Fatalf("Call failed: %v", err)
	}
	if !resp2.OK || resp2.Status == nil {
		t.Fatalf("Call response not OK: %+v", resp2)
	}
}

// TestPipeHungClientDoesNotBlockNext is the 1.3.14 regression
// test for the serial accept loop: a client that connects and then
// never sends used to occupy the ONLY pipe instance, so every
// later call — the companion's status polls included — failed or
// waited out the 45 s watchdog, and the tray painted «канал
// управления недоступен» over a healthy host. With concurrent
// serving, the next call is answered at once.
func TestPipeHungClientDoesNotBlockNext(t *testing.T) {
	old := pipeName
	pipeName = fmt.Sprintf(`\\.\pipe\ZapretManagerCtlTest-hung-%d`, os.Getpid())
	defer func() { pipeName = old }()
	go Serve()

	hung := connectTestPipe(t) // connects and then sends nothing
	defer windows.CloseHandle(hung)

	start := time.Now()
	resp, err := Call(Request{Cmd: CmdStatus})
	if err != nil {
		t.Fatalf("Call behind a hung client failed: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("Call behind a hung client took %v — the channel is still serial", elapsed)
	}
	if !resp.OK || resp.Status == nil {
		t.Fatalf("response not OK: %+v", resp)
	}
}

// TestPipeBurstCalls: a burst of quick sequential calls — the
// companion's poll/retry pattern — must all be answered, starting
// with the very first one right after Serve starts.
func TestPipeBurstCalls(t *testing.T) {
	old := pipeName
	pipeName = fmt.Sprintf(`\\.\pipe\ZapretManagerCtlTest-burst-%d`, os.Getpid())
	defer func() { pipeName = old }()
	go Serve()

	start := time.Now()
	for i := 0; i < 10; i++ {
		resp, err := Call(Request{Cmd: CmdStatus})
		if err != nil {
			t.Fatalf("call %d failed: %v", i, err)
		}
		if !resp.OK || resp.Status == nil {
			t.Fatalf("call %d: response not OK: %+v", i, resp)
		}
	}
	if elapsed := time.Since(start); elapsed > 20*time.Second {
		t.Fatalf("10 calls took %v", elapsed)
	}
}

// connectTestPipe dials the test pipe the way Call does (busy
// instances are waited out) and returns the raw handle.
func connectTestPipe(t *testing.T) windows.Handle {
	t.Helper()
	name, err := windows.UTF16PtrFromString(pipeName)
	if err != nil {
		t.Fatal(err)
	}
	var h windows.Handle
	deadline := time.Now().Add(5 * time.Second)
	for {
		h, err = windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
			0, nil, windows.OPEN_EXISTING, 0, 0)
		if err == nil {
			return h
		}
		if time.Now().After(deadline) {
			t.Fatalf("connect: %v", err)
		}
		if err == windows.ERROR_PIPE_BUSY {
			procWaitPipe.Call(uintptr(unsafe.Pointer(name)), 500)
		} else {
			time.Sleep(100 * time.Millisecond)
		}
	}
}

// slowCall connects like Call does, writes the request, then reads
// the response one byte per ReadFile with a 2 ms pause between
// bytes — the drain pattern that lost the disconnect race.
func slowCall(t *testing.T, req string) string {
	t.Helper()
	h := connectTestPipe(t)
	defer windows.CloseHandle(h)
	if err := writeAll(h, []byte(req)); err != nil {
		t.Fatalf("write: %v", err)
	}
	type res struct {
		line string
		err  error
	}
	ch := make(chan res, 1)
	go func() {
		var out []byte
		buf := make([]byte, 1)
		for {
			var n uint32
			err := windows.ReadFile(h, buf, &n, nil)
			if err != nil {
				ch <- res{string(out), err}
				return
			}
			if n == 0 {
				ch <- res{string(out), nil}
				return
			}
			if buf[0] == '\n' {
				ch <- res{string(out), nil}
				return
			}
			out = append(out, buf[0])
			time.Sleep(2 * time.Millisecond)
		}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			t.Fatalf("slow read failed after %d bytes (%q): %v — the server hung up before the client drained the response", len(r.line), r.line, r.err)
		}
		return r.line
	case <-time.After(20 * time.Second):
		t.Fatal("slow read timed out: no complete response in 20s")
		return ""
	}
}
