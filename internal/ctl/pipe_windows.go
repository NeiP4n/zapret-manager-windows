package ctl

import (
	"encoding/json"
	"strings"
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
	sdStr := "D:(A;;GA;;;SY)"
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
// goroutine from the host entry points.
func Serve() {
	first := true
	for {
		h, err := createPipe(first)
		if err != nil {
			app.Logf("ctl: канал управления не создан (%v) — трей будет работать через панель", err)
			return
		}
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
	for i := 0; ; i++ {
		h, err = windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
			0, nil, windows.OPEN_EXISTING, 0, 0)
		if err == nil {
			break
		}
		if err == windows.ERROR_PIPE_BUSY && i == 0 {
			procWaitPipe.Call(uintptr(unsafe.Pointer(name)), 5000)
			continue
		}
		return Response{}, err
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
