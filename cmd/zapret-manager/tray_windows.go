package main

import (
	_ "embed"
	"os"
	"runtime"
	"time"
	"unsafe"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/ctl"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/web"
	"golang.org/x/sys/windows"
)

// The tray (1.3.6, part D-final): the SAME exe under the hidden `tray`
// command. Pure WinAPI — a message-only window, one Shell_NotifyIcon
// icon, a six-item menu rebuilt from live facts at every open. The
// icon exists only while the program works: «Выключить всё» stops the
// host and the companion leaves with it; a host that dies from outside
// is noticed by the poll (grace period + two dead readings, НМ1).

//go:embed tray.ico
var trayIconData []byte

var (
	shell32   = windows.NewLazySystemDLL("shell32")
	user32    = windows.NewLazySystemDLL("user32")
	kernel32w = windows.NewLazySystemDLL("kernel32")

	procShellNotifyIcon = shell32.NewProc("Shell_NotifyIconW")
	procRegisterClassEx = user32.NewProc("RegisterClassExW")
	procCreateWindowEx  = user32.NewProc("CreateWindowExW")
	procDefWindowProc   = user32.NewProc("DefWindowProcW")
	procGetMessage      = user32.NewProc("GetMessageW")
	procTranslateMsg    = user32.NewProc("TranslateMessage")
	procDispatchMsg     = user32.NewProc("DispatchMessageW")
	procPostQuitMsg     = user32.NewProc("PostQuitMessage")
	procSetTimer        = user32.NewProc("SetTimer")
	procCreatePopupMenu = user32.NewProc("CreatePopupMenu")
	procAppendMenu      = user32.NewProc("AppendMenuW")
	procDestroyMenu     = user32.NewProc("DestroyMenu")
	procTrackPopupMenu  = user32.NewProc("TrackPopupMenu")
	procGetCursorPos    = user32.NewProc("GetCursorPos")
	procSetForeground   = user32.NewProc("SetForegroundWindow")
	procDestroyWindow   = user32.NewProc("DestroyWindow")
	procCreateIconRes   = user32.NewProc("CreateIconFromResourceEx")
	procGetModuleHandle = kernel32w.NewProc("GetModuleHandleW")
)

const (
	trayCallbackMsg   = 0x8001 // WM_APP + 1
	wmRButtonUp       = 0x0205
	wmContextMenu     = 0x007B
	wmTimer           = 0x0113
	wmDestroy         = 0x0002
	wmQueryEndSession = 0x0011

	nimAdd    = 0
	nimModify = 1
	nimDelete = 2

	nifMessage = 0x1
	nifIcon    = 0x2
	nifTip     = 0x4

	mfString    = 0x0
	mfChecked   = 0x8
	mfDisabled  = 0x2
	mfGrayed    = 0x1
	mfSeparator = 0x800

	tpmReturnCmd = 0x0100
	tpmRightBtn  = 0x0002

	menuOpen      = 1002
	menuZapret    = 1003
	menuVPN       = 1004
	menuShutdown  = 1005
	menuAutostart = 1006
)

type notifyIconData struct {
	CbSize           uint32
	Hwnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     uintptr
}

type wndClassEx struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type point struct{ X, Y int32 }

type msgStruct struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
	Private uint32
}

var tray struct {
	backend    trayBackend
	hwnd       uintptr
	hicon      uintptr
	started    time.Time
	deadStreak int
	transSince time.Time
	quit       bool
	iconAdded  bool
}

// acquireTrayMutex enforces the single tray instance per session.
var trayMutex windows.Handle

func acquireTrayMutex() bool {
	name, _ := windows.UTF16PtrFromString(`Local\ZapretManagerTray`)
	h, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		return false // ERROR_ALREADY_EXISTS or worse: another tray lives
	}
	trayMutex = h
	return true
}

func trayHIcon() uintptr {
	// pick the largest entry from the embedded .ico and build an HICON
	// from its image blob
	if len(trayIconData) < 6 {
		return 0
	}
	count := int(trayIconData[4]) | int(trayIconData[5])<<8
	bestOff, bestSize, bestW := 0, 0, -1
	for i := 0; i < count; i++ {
		e := 6 + i*16
		if e+16 > len(trayIconData) {
			break
		}
		w := int(trayIconData[e])
		if w == 0 {
			w = 256
		}
		size := int(trayIconData[e+8]) | int(trayIconData[e+9])<<8 | int(trayIconData[e+10])<<16 | int(trayIconData[e+11])<<24
		off := int(trayIconData[e+12]) | int(trayIconData[e+13])<<8 | int(trayIconData[e+14])<<16 | int(trayIconData[e+15])<<24
		if w > bestW && off+size <= len(trayIconData) {
			bestW, bestOff, bestSize = w, off, size
		}
	}
	if bestSize == 0 {
		return 0
	}
	h, _, _ := procCreateIconRes.Call(
		uintptr(unsafe.Pointer(&trayIconData[bestOff])), uintptr(bestSize),
		1, 0x00030000, 0, 0, 0)
	return h
}

func trayNID() *notifyIconData {
	nid := &notifyIconData{
		Hwnd:             tray.hwnd,
		UID:              1,
		UFlags:           nifMessage | nifIcon | nifTip,
		UCallbackMessage: trayCallbackMsg,
		HIcon:            tray.hicon,
	}
	nid.CbSize = uint32(unsafe.Sizeof(*nid))
	tip, _ := windows.UTF16FromString("Zapret Manager")
	copy(nid.SzTip[:], tip)
	return nid
}

func trayNotify(cmd uint32) bool {
	r, _, _ := procShellNotifyIcon.Call(uintptr(cmd), uintptr(unsafe.Pointer(trayNID())))
	return r != 0
}

func trayQuit() {
	if tray.quit {
		return
	}
	tray.quit = true
	trayNotify(nimDelete)
	procPostQuitMsg.Call(0)
}

func trayPoll() {
	// A companion spawned while the shell itself is still coming up
	// (logon race, or the service-side spawn in 1.3.7) can miss its
	// first Shell_NotifyIcon ADD — the icon then never appears even
	// though the process lives. Retry the ADD on the poll until the
	// shell takes it.
	if !tray.iconAdded {
		tray.iconAdded = trayNotify(nimAdd)
	}
	svc := osx.ServiceState(app.ServiceName)
	up := panelUp()
	class := ctl.SvcAliveClass(svc)
	now := time.Now()
	if class == 2 {
		if tray.transSince.IsZero() {
			tray.transSince = now
		}
	} else {
		tray.transSince = time.Time{}
	}
	var transFor time.Duration
	if !tray.transSince.IsZero() {
		transFor = now.Sub(tray.transSince)
	}
	alive := up || class == 1 || (class == 2 && transFor <= 5*time.Minute)
	if alive {
		tray.deadStreak = 0
	} else {
		tray.deadStreak++
	}
	if ctl.CompanionShouldExit(ctl.HostFacts{ServiceState: svc, PanelUp: up},
		now.Sub(tray.started), transFor, tray.deadStreak) {
		trayQuit()
	}
}

func appendItem(menu uintptr, id uint, flags uintptr, label string) {
	p, _ := windows.UTF16PtrFromString(label)
	procAppendMenu.Call(menu, flags, uintptr(id), uintptr(unsafe.Pointer(p)))
}

// trayDownNote is what the companion can honestly say when the pipe
// gives no status (1.3.9): the panel answering means the program is
// alive and only the control channel is down; the service's own
// state separates «starting» from «not running». A bare «неизвестно»
// over a live (or a dead) program is not a status.
func trayDownNote() string {
	if panelUp() {
		return "Программа работает, но канал управления недоступен"
	}
	switch ctl.SvcAliveClass(osx.ServiceState(app.ServiceName)) {
	case 1:
		return "Программа работает, но канал управления недоступен"
	case 2:
		return "Программа запускается…"
	default:
		return "Программа не запущена"
	}
}

func trayShowMenu() {
	st, reachable := tray.backend.Status()
	note := ""
	if !reachable {
		note = trayDownNote()
	}
	items := ctl.MenuModel(st, reachable, note)
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer procDestroyMenu.Call(menu)
	for _, it := range items {
		flags := uintptr(mfString)
		if it.Checked {
			flags |= mfChecked
		}
		if !it.Enabled {
			flags |= mfDisabled | mfGrayed
		}
		switch it.ID {
		case "status":
			appendItem(menu, 0, flags, it.Label)
			procAppendMenu.Call(menu, mfSeparator, 0, 0)
		case "open":
			appendItem(menu, menuOpen, flags, it.Label)
		case "zapret":
			appendItem(menu, menuZapret, flags, it.Label)
		case "vpn":
			appendItem(menu, menuVPN, flags, it.Label)
		case "autostart":
			appendItem(menu, menuAutostart, flags, it.Label)
		case "shutdown":
			procAppendMenu.Call(menu, mfSeparator, 0, 0)
			appendItem(menu, menuShutdown, flags, it.Label)
		}
	}
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForeground.Call(tray.hwnd)
	chosen, _, _ := procTrackPopupMenu.Call(menu,
		tpmReturnCmd|tpmRightBtn, uintptr(pt.X), uintptr(pt.Y), 0, tray.hwnd, 0)
	switch chosen {
	case menuOpen:
		// PanelURL, not LoginURL: the companion is unelevated and
		// cannot read the token file — LoginURL would fabricate a
		// random token and the panel would answer «Неверный токен»
		// (1.3.7, H2). The browser's cookie does the auth.
		osx.OpenURL(web.PanelURL())
	case menuZapret:
		if st.ZapretOn {
			tray.backend.Do(ctl.CmdZapretOff)
		} else {
			tray.backend.Do(ctl.CmdZapretOn)
		}
	case menuVPN:
		if st.VPNOn {
			tray.backend.Do(ctl.CmdVPNOff)
		} else {
			tray.backend.Do(ctl.CmdVPNOn)
		}
	case menuAutostart:
		if st.Autostart {
			tray.backend.Do(ctl.CmdAutostartOff)
		} else {
			tray.backend.Do(ctl.CmdAutostartOn)
		}
	case menuShutdown:
		if tray.backend.Do(ctl.CmdShutdown) {
			trayQuit() // «Выключить всё» takes the icon down too (D-final)
		}
	}
}

func trayWndProc(hwnd uintptr, m uint32, w, l uintptr) uintptr {
	switch m {
	case trayCallbackMsg:
		if l == wmRButtonUp || l == wmContextMenu {
			trayShowMenu()
		}
		return 0
	case wmTimer:
		trayPoll()
		return 0
	case wmQueryEndSession:
		// Logoff / Windows shutdown (1.3.8): the windowless host has no
		// console left to receive CTRL_LOGOFF/SHUTDOWN, so its tray
		// window takes the event and asks for the same orderly
		// Shutdown as «Выключить всё». Only the host's OWN tray (the
		// direct backend) may do this: the companion must not stop the
		// service at every logoff — services outlive user sessions by
		// design, and the companion simply dies with its session.
		if _, direct := tray.backend.(directBackend); direct {
			tray.backend.Do(ctl.CmdShutdown)
		}
		return 1
	case wmDestroy:
		procPostQuitMsg.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, uintptr(m), w, l)
	return r
}

func trayLoop(b trayBackend) {
	// 1.3.16: the tray is the program's permanent resident in the
	// user's session — the right place to tell the shell once per
	// version that the exe's icon changed (updated installs kept the
	// generic placeholder from the icon cache otherwise).
	osx.RefreshIconCacheOnce(app.ExePath(), app.Version)
	tray.backend = b
	tray.started = time.Now()
	hinst, _, _ := procGetModuleHandle.Call(0)
	className, _ := windows.UTF16PtrFromString("ZapretManagerTray")
	wc := &wndClassEx{
		LpfnWndProc:   windows.NewCallback(trayWndProc),
		HInstance:     hinst,
		LpszClassName: className,
	}
	wc.CbSize = uint32(unsafe.Sizeof(*wc))
	procRegisterClassEx.Call(uintptr(unsafe.Pointer(wc)))
	hwndMessage := uintptr(^uintptr(2)) // HWND_MESSAGE = (HWND)-3
	title, _ := windows.UTF16PtrFromString("Zapret Manager")
	hwnd, _, _ := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)), 0, 0, 0, 0, 0, hwndMessage, 0, hinst, 0)
	if hwnd == 0 {
		return
	}
	tray.hwnd = hwnd
	tray.hicon = trayHIcon()
	tray.iconAdded = trayNotify(nimAdd)
	procSetTimer.Call(hwnd, 1, 3000, 0)
	var m msgStruct
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if r == 0 || r == ^uintptr(0) { // WM_QUIT or error
			break
		}
		procTranslateMsg.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMsg.Call(uintptr(unsafe.Pointer(&m)))
	}
	trayNotify(nimDelete)
	procDestroyWindow.Call(hwnd)
}

// runTray is the companion entry (hidden `tray` command): user
// session, no elevation, the pipe backend.
func runTray() int {
	runtime.LockOSThread()
	if !acquireTrayMutex() {
		return 0 // another tray already shows the icon
	}
	self, _ := os.Executable()
	if osx.ServiceInstalled() {
		osx.TrayRunEnsureSelf(self) // Р-14 self-heal of the Run entry
	}
	trayLoop(pipeBackend{})
	return 0
}

// startHostTray hosts the tray inside the console process (direct
// backend): no pipe round-trip for its own icon. If a companion
// already holds the mutex, the host skips — one icon per session.
func startHostTray() {
	go func() {
		runtime.LockOSThread()
		if !acquireTrayMutex() {
			return
		}
		trayLoop(directBackend{})
	}()
}
