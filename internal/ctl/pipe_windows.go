package ctl

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
	"golang.org/x/sys/windows"
)

// The control pipe (part D): created by the host with an ACL of
// SYSTEM + the interactive user only (D4) — other users' processes
// cannot even open it. The FIRST host creates it with
// FILE_FLAG_FIRST_PIPE_INSTANCE (Р-14): if creation fails, another
// host already owns the channel and this instance serves without it
// (its tray degrades to opening the panel).

const fileFlagFirstPipeInstance = 0x00080000

var (
	advapi32      = windows.NewLazySystemDLL("advapi32")
	procConvertSD = advapi32.NewProc("ConvertStringSecurityDescriptorToSecurityDescriptorW")
	kernel32      = windows.NewLazySystemDLL("kernel32")
	procLocalFree = kernel32.NewProc("LocalFree")
	procWaitPipe  = kernel32.NewProc("WaitNamedPipeW")
)

// pipeSDDL: SYSTEM full, interactive users read+write only.
// GA for IU also granted WRITE_DAC/WRITE_OWNER, letting any
// interactive process rewrite the pipe ACL; the channel needs
// only GENERIC_READ|GENERIC_WRITE.
func pipeSDDL(sid string) string {
	s := "D:(A;;GA;;;SY)(A;;GRGW;;;IU)"
	if sid != "" {
		s += "(A;;GRGW;;;" + sid + ")"
	}
	return s
}

func pipeSecurityAttributes() (*windows.SecurityAttributes, uintptr, error) {
	// SY + IU (INTERACTIVE, S-1-5-4: any user logged on at the
	// console) + the concrete interactive user's SID when it can be
	// resolved. The IU ACE is load-bearing (1.3.9): the host usually
	// starts at boot, BEFORE logon, when InteractiveUserSID finds no
	// explorer.exe and returns "". The old ACL was then SYSTEM-only —
	// and since an unopenable first instance is never consumed, its
	// ACL never refreshed: the companion got ACCESS_DENIED for the
	// host's whole life and the tray showed «Состояние неизвестно»
	// forever. The pipe executes only the six fixed commands, and an
	// interactively logged-on user is exactly the trust class the
	// per-SID ACE always meant to grant.
	sdStr := pipeSDDL(osx.InteractiveUserSID())
	p, err := windows.UTF16PtrFromString(sdStr)
	if err != nil {
		return nil, 0, err
	}
	var sd unsafe.Pointer
	r, _, callErr := procConvertSD.Call(uintptr(unsafe.Pointer(p)), 1,
		uintptr(unsafe.Pointer(&sd)), 0)
	if r == 0 {
		return nil, 0, callErr
	}
	sa := &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: (*windows.SECURITY_DESCRIPTOR)(sd),
	}
	return sa, uintptr(sd), nil
}

func createPipe(first bool) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(pipeName)
	if err != nil {
		return 0, err
	}
	sa, sd, err := pipeSecurityAttributes()
	if err != nil {
		return 0, err
	}
	defer procLocalFree.Call(sd)
	mode := uint32(windows.PIPE_ACCESS_DUPLEX)
	if first {
		mode |= fileFlagFirstPipeInstance
	}
	return windows.CreateNamedPipe(name, mode,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT,
		windows.PIPE_UNLIMITED_INSTANCES, 4096, 4096, 0, sa)
}

// readLine reads one '\n'-terminated line (bounded) from the pipe.
// The protocol is one line per connection in each direction, so a
// chunked read may drop bytes past the newline — there are none by
// design. It used to read ONE BYTE per ReadFile; that slow drain is
// half of the 1.3.11 defect (see serveOne): hundreds of syscalls
// against a server that disconnects the moment it has written.
const (
	maxRequestLine  = 8192
	maxResponseLine = 65536
)

func readLine(h windows.Handle, max int) (string, error) {
	var sb strings.Builder
	buf := make([]byte, 4096)
	for sb.Len() < max {
		var n uint32
		if err := windows.ReadFile(h, buf, &n, nil); err != nil {
			return sb.String(), err
		}
		if n == 0 {
			return sb.String(), nil
		}
		chunk := buf[:n]
		if sb.Len()+len(chunk) > max && strings.IndexByte(string(chunk), '\n') < 0 {
			return sb.String(), errors.New("ctl: line too long")
		}
		if i := strings.IndexByte(string(chunk), '\n'); i >= 0 {
			sb.Write(chunk[:i])
			return sb.String(), nil
		}
		sb.Write(chunk)
	}
	return sb.String(), nil
}

func writeAll(h windows.Handle, b []byte) error {
	for len(b) > 0 {
		var n uint32
		if err := windows.WriteFile(h, b, &n, nil); err != nil {
			return err
		}
		if n == 0 {
			return errors.New("ctl: write made no progress")
		}
		b = b[n:]
	}
	return nil
}

// serveOne handles ONE connection on h. It does NOT disconnect or
// close h — serveConn owns the handle's whole lifecycle, so a
// watchdog can force the handle shut exactly once. onConnect fires
// the moment a client is attached: Serve uses it to raise the next
// listening instance at once, and serveConn starts the watchdog
// there — an instance still waiting for its first client is
// healthy, not hung, and must never be reaped (1.3.14).
func serveOne(h windows.Handle, onConnect func()) {
	if err := windows.ConnectNamedPipe(h, nil); err != nil && err != windows.Errno(535) {
		return // ERROR_PIPE_CONNECTED (535): the client was already there
	}
	onConnect()
	line, err := readLine(h, maxRequestLine)
	if err != nil && line == "" {
		return
	}
	var req Request
	if json.Unmarshal([]byte(line), &req) != nil {
		out, _ := json.Marshal(Response{OK: false, Version: ProtocolVersion, Error: "ctl: bad request"})
		_ = writeAll(h, append(out, '\n'))
		_ = windows.FlushFileBuffers(h)
		return
	}
	out, _ := json.Marshal(Handle(req))
	if err := writeAll(h, append(out, '\n')); err != nil {
		return
	}
	// THE 1.3.11 ROOT CAUSE: DisconnectNamedPipe DISCARDS whatever
	// the client has not read yet. The old code disconnected the
	// moment WriteFile returned, while the companion drains the
	// response slowly (it used to read byte-by-byte) — it got a
	// few bytes, then ERROR_BROKEN_PIPE and a truncated JSON, so
	// EVERY status call failed and the tray painted «канал
	// управления недоступен» forever, with connect and ACL fine.
	// FlushFileBuffers blocks until the client has actually read
	// everything (or gone away) — the only safe point to hang up.
	// Its own hang risk (a client that never reads) is bounded by
	// serveConn's watchdog.
	_ = windows.FlushFileBuffers(h)
}

// serveConnDeadline bounds one connection's service FROM THE
// MOMENT A CLIENT CONNECTS. A client that connects and then never
// sends (or never reads) must not hold its connection forever —
// but an instance still waiting for its first client is the
// channel being open, not a hang, and is never reaped (1.3.14:
// before, the watchdog also timed the idle wait, and one slow
// connection muted the channel for its whole 45 s because Serve
// was a single serial loop).
const serveConnDeadline = 45 * time.Second

// maxConns bounds concurrent pipe connections (each holds a
// goroutine and a handle for up to serveConnDeadline). Without
// it an interactive process could open instances without limit
// and exhaust handles; the tray needs one, a few spare cover
// polls racing a menu action.
const maxConns = 8

var connSem = make(chan struct{}, maxConns)

// serveConn runs serveOne under the watchdog and then releases
// the handle. It closes busy the moment a client attaches (or the
// instance dies trying) — Serve waits on it before raising the
// next instance, so a listening instance exists at all times and
// connections are served CONCURRENTLY: one hung connection burns
// only its own watchdog now, never the channel (1.3.14). On
// timeout it disconnects and closes the handle — that fails
// serveOne's blocked pipe call; a short grace lets the goroutine
// actually exit.
func serveConn(h windows.Handle, busy chan struct{}) {
	defer func() { <-connSem }()
	var once sync.Once
	mark := func() { once.Do(func() { close(busy) }) }
	done := make(chan struct{})
	go func() {
		defer close(done)
		serveOne(h, mark)
	}()
	served := false
	select {
	case <-done:
		served = true // finished, or died before any client
	case <-busy:
		// A client is attached: bound the whole exchange from here.
		select {
		case <-done:
			served = true
		case <-time.After(serveConnDeadline):
			app.Logf("ctl: соединение канала управления превысило %v — принудительно закрываю", serveConnDeadline)
		}
	}
	mark() // a pre-connect death must not stall Serve's loop
	windows.DisconnectNamedPipe(h)
	windows.CloseHandle(h)
	if !served {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			// serveOne is stuck in Handle itself, not in pipe I/O.
			// The channel is already serving other connections —
			// a late answer into a closed handle just errors out.
		}
	}
}

// Serve accepts tray commands until the process ends. Run it in a
// goroutine from the host entry points. A creation failure is NOT
// fatal (1.3.9): during a self-update the previous host can still
// own the pipe name for a while, and the old code logged once and
// exited — the new host then served its whole life without a
// control channel («Состояние неизвестно» in the tray). Retry
// until the name frees.
func Serve() {
	first := true
	failed := false
	for {
		connSem <- struct{}{}
		h, err := createPipe(first)
		if err != nil {
			<-connSem
			if !failed {
				app.Logf("ctl: канал управления не создан (%v) — повторяю попытки", err)
				failed = true
			}
			time.Sleep(5 * time.Second)
			continue
		}
		failed = false
		first = false
		busy := make(chan struct{})
		go serveConn(h, busy)
		<-busy // next instance as soon as this one has a client (or died)
	}
}

// callTimeout bounds the whole write+read exchange once the
// connection is up. It did not exist (1.3.11): Call blocked in
// readLine forever when the host accepted and then never answered,
// and the companion — which polls synchronously — froze on that
// one call for life. Generous on purpose: engine toggles executed
// host-side can legitimately take seconds.
const callTimeout = 30 * time.Second

// Call sends one command to the host's pipe and returns its response.
func Call(req Request) (Response, error) {
	if req.Version == 0 {
		req.Version = ProtocolVersion
	}
	name, err := windows.UTF16PtrFromString(pipeName)
	if err != nil {
		return Response{}, err
	}
	var h windows.Handle
	connectTimeout, responseTimeout := 3*time.Second, callTimeout
	busyWait, retrySleep := uintptr(1000), 150*time.Millisecond
	if req.Cmd == CmdPingPosition {
		// Coordinates are disposable. Skip a busy sample rather than
		// blocking the overlay worker behind an unrelated tray action.
		connectTimeout, responseTimeout = 35*time.Millisecond, 75*time.Millisecond
		busyWait, retrySleep = 10, 8*time.Millisecond
	}
	deadline := time.Now().Add(connectTimeout)
	for {
		h, err = windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
			0, nil, windows.OPEN_EXISTING, 0, 0)
		if err == nil {
			break
		}
		// Busy: the one instance is serving another call — wait for
		// the next. Missing: the server is between instances (or
		// still starting) — a menu opened in that gap used to fail
		// outright and paint «Состояние неизвестно» (1.3.9). NoProcess
		// (233): the client caught an instance in the gap between
		// the server writing its answer and closing the handle —
		// same retry class, proven live by the 1.3.11 probe (1 of 10
		// calls failed with exactly this before the retry was added).
		busy := err == windows.ERROR_PIPE_BUSY
		missing := err == windows.ERROR_FILE_NOT_FOUND
		gap := err == windows.Errno(233) // ERROR_NO_PROCESS_ON_OTHER_END_PIPE (not in this x/sys)
		if (!busy && !missing && !gap) || time.Now().After(deadline) {
			return Response{}, err
		}
		if busy {
			procWaitPipe.Call(uintptr(unsafe.Pointer(name)), busyWait)
		} else {
			time.Sleep(retrySleep)
		}
	}
	// The exchange runs in a goroutine so the read can be bounded:
	// on timeout the handle is closed (that fails the goroutine's
	// pending ReadFile) and its result is drained — the handle is
	// closed exactly once, here, on every path.
	type result struct {
		resp Response
		err  error
	}
	resCh := make(chan result, 1)
	go func() {
		resp, err := exchange(h, req)
		resCh <- result{resp, err}
	}()
	select {
	case res := <-resCh:
		windows.CloseHandle(h)
		return res.resp, res.err
	case <-time.After(responseTimeout):
		windows.CloseHandle(h)
		<-resCh
		return Response{}, errors.New("канал управления не отвечает")
	}
}

// exchange is Call's write+read half (no handle lifecycle).
func exchange(h windows.Handle, req Request) (Response, error) {
	out, _ := json.Marshal(req)
	if err := writeAll(h, append(out, '\n')); err != nil {
		return Response{}, err
	}
	line, err := readLine(h, maxResponseLine)
	if err != nil {
		// A truncated line is not a response: report the read
		// failure itself. The old code fell through to Unmarshal
		// and blamed JSON («unexpected end of JSON input»), which
		// hid the 1.3.11 disconnect defect behind a parser error.
		return Response{}, err
	}
	var resp Response
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		return Response{}, err
	}
	return resp, nil
}
