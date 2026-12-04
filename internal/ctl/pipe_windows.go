package ctl

import (
	"encoding/json"
	"strings"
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
	sdStr := "D:(A;;GA;;;SY)(A;;GA;;;IU)"
	if sid := osx.InteractiveUserSID(); sid != "" {
		sdStr += "(A;;GA;;;" + sid + ")"
	}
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
	name, err := windows.UTF16PtrFromString(PipeName)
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
func readLine(h windows.Handle) (string, error) {
	var sb strings.Builder
	buf := make([]byte, 1)
	for sb.Len() < 8192 {
		var n uint32
		if err := windows.ReadFile(h, buf, &n, nil); err != nil {
			return sb.String(), err
		}
		if n == 0 || buf[0] == '\n' {
			return sb.String(), nil
		}
		sb.WriteByte(buf[0])
	}
	return sb.String(), nil
}

func writeAll(h windows.Handle, b []byte) error {
	for len(b) > 0 {
		var n uint32
		if err := windows.WriteFile(h, b, &n, nil); err != nil {
			return err
		}
		b = b[n:]
	}
	return nil
}

func serveOne(h windows.Handle) {
	defer windows.CloseHandle(h)
	if err := windows.ConnectNamedPipe(h, nil); err != nil && err != windows.Errno(535) {
		return // ERROR_PIPE_CONNECTED (535): the client was already there
	}
	defer windows.DisconnectNamedPipe(h)
	line, err := readLine(h)
	if err != nil && line == "" {
		return
	}
	var req Request
	if json.Unmarshal([]byte(line), &req) != nil {
		return
	}
	out, _ := json.Marshal(Handle(req))
	_ = writeAll(h, append(out, '\n'))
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
		h, err := createPipe(first)
		if err != nil {
			if !failed {
				app.Logf("ctl: канал управления не создан (%v) — повторяю попытки", err)
				failed = true
			}
			time.Sleep(5 * time.Second)
			continue
		}
		failed = false
		first = false
		serveOne(h)
	}
}

// Call sends one command to the host's pipe and returns its response.
func Call(req Request) (Response, error) {
	name, err := windows.UTF16PtrFromString(PipeName)
	if err != nil {
		return Response{}, err
	}
	var h windows.Handle
	deadline := time.Now().Add(3 * time.Second)
	for {
		h, err = windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
			0, nil, windows.OPEN_EXISTING, 0, 0)
		if err == nil {
			break
		}
		// Busy: the one instance is serving another call — wait for
		// the next. Missing: the server is between instances (or
		// still starting) — a menu opened in that gap used to fail
		// outright and paint «Состояние неизвестно» (1.3.9).
		busy := err == windows.ERROR_PIPE_BUSY
		missing := err == windows.ERROR_FILE_NOT_FOUND
		if (!busy && !missing) || time.Now().After(deadline) {
			return Response{}, err
		}
		if busy {
			procWaitPipe.Call(uintptr(unsafe.Pointer(name)), 1000)
		} else {
			time.Sleep(150 * time.Millisecond)
		}
	}
	defer windows.CloseHandle(h)
	out, _ := json.Marshal(req)
	if err := writeAll(h, append(out, '\n')); err != nil {
		return Response{}, err
	}
	line, err := readLine(h)
	if err != nil && line == "" {
		return Response{}, err
	}
	var resp Response
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		return Response{}, err
	}
	return resp, nil
}
