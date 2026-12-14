package main

import (
	_ "embed"
	"fmt"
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
// command. Pure WinAPI — a hidden top-level window, one Shell_NotifyIcon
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
	procRegisterMessage = user32.NewProc("RegisterWindowMessageW")
	procUnregisterClass = user32.NewProc("UnregisterClassW")
	procKillTimer       = user32.NewProc("KillTimer")
	procDestroyIcon     = user32.NewProc("DestroyIcon")
)

const (
	trayCallbackMsg   = 0x8001 // WM_APP + 1
	wmRButtonUp       = 0x0205
	wmContextMenu     = 0x007B
	wmTimer           = 0x0113
	wmDestroy         = 0x0002
	wmQueryEndSession = 0x0011

	nimDelete = 2

	wsPopup        = 0x80000000
	wsExToolWindow = 0x80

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

type trayState struct {
	backend        trayBackend
	hwnd           uintptr
	hicon          uintptr
	started        time.Time
	deadStreak     int
	transSince     time.Time
	quit           bool
	iconAdded      bool
	iconAttempted  bool
	taskbarCreated uint32
}

var tray trayState
var trayWindowCallback uintptr

// acquireTrayMutex enforces the single tray instance per session.
var trayMutex windows.Handle

func acquireTrayMutex() bool {
	name, _ := windows.UTF16PtrFromString(`Local\ZapretManagerTray`)
	h, err := windows.CreateMutex(nil, false, name)
	if err != nil || h == 0 {
		// CreateMutex can return a valid handle AND ERROR_ALREADY_EXISTS.
		// Do not leak it: that would keep the session name alive even
		// after the real companion exits, blocking the console host.
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return false
	}
	trayMutex = h
	return true
}

func releaseTrayMutex() {
	if trayMutex != 0 {
		_ = windows.CloseHandle(trayMutex)
		trayMutex = 0
	}
}

func trayHIcon() uintptr {
	// Use a small DIB from the embedded tray.ico first, rather than
	// always decoding its largest (PNG) image. Try the other entries
	// if the preferred image cannot be loaded by this shell.
	for _, image := range trayIconResources(trayIconData) {
		// CreateIconFromResourceEx requires DWORD-aligned resource bits.
		// The offset of an image inside an ICO need not be aligned.
		aligned := make([]uint32, (len(image)+3)/4)
		copy(unsafe.Slice((*byte)(unsafe.Pointer(&aligned[0])), len(aligned)*4), image)
		h, _, _ := procCreateIconRes.Call(
			uintptr(unsafe.Pointer(&aligned[0])), uintptr(len(image)),
			1, 0x00030000, 0, 0, 0)
		runtime.KeepAlive(aligned)
		if h != 0 {
			return h
		}
	}
	return 0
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

// All registration calls run on the window's OS thread. A successful
// ADD is not a permanent guarantee: Explorer can discard its icons.
func traySyncIcon(shellRecreated bool) {
	if tray.quit || tray.hwnd == 0 {
		return
	}
	if tray.hicon == 0 {
		tray.hicon = trayHIcon()
		if tray.hicon == 0 {
			if !tray.iconAttempted {
				app.Logf("tray: не удалось загрузить tray.ico; повторим")
			}
			tray.iconAttempted = true
			tray.iconAdded = false
			return
		}
	}
	wasAdded := tray.iconAdded
	tray.iconAdded = syncTrayRegistration(wasAdded, shellRecreated, trayNotify)
	if tray.iconAdded && (!wasAdded || shellRecreated) {
		app.Logf("tray: значок зарегистрирован")
	} else if !tray.iconAdded && (!tray.iconAttempted || wasAdded) {
		app.Logf("tray: Shell_NotifyIcon не зарегистрировал значок; повторим")
	}
	tray.iconAttempted = true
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
	// MODIFY also detects a lost icon if the elevated window missed
	// the shell broadcast. Retry ADD while Explorer is unavailable.
	traySyncIcon(false)
	if _, direct := tray.backend.(directBackend); direct {
		// This tray belongs to the host itself. During a slow core
		// boot the panel may not answer yet; do not mistake that for
		// a dead host and remove its only icon.
		if app.ExitRequested() {
			trayQuit()
		}
		return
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
	if tray.taskbarCreated != 0 && m == tray.taskbarCreated {
		// Explorer recreated the taskbar (or changed primary DPI).
		// Treat any previous ADD as stale, and register immediately.
		traySyncIcon(true)
		return 0
	}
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
		if !tray.quit {
			procPostQuitMsg.Call(0)
		}
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, uintptr(m), w, l)
	return r
}

func trayLoop(b trayBackend) error {
	tray = trayState{backend: b, started: time.Now()}
	taskbarName, _ := windows.UTF16PtrFromString("TaskbarCreated")
	msg, _, msgErr := procRegisterMessage.Call(uintptr(unsafe.Pointer(taskbarName)))
	tray.taskbarCreated = uint32(msg)
	if msg == 0 {
		app.Logf("tray: RegisterWindowMessageW(TaskbarCreated): %v; используем опрос", msgErr)
	}
	hinst, _, _ := procGetModuleHandle.Call(0)
	className, _ := windows.UTF16PtrFromString("ZapretManagerTray")
	if trayWindowCallback == 0 {
		trayWindowCallback = windows.NewCallback(trayWndProc)
	}
	wc := &wndClassEx{
		LpfnWndProc:   trayWindowCallback,
		HInstance:     hinst,
		LpszClassName: className,
	}
	wc.CbSize = uint32(unsafe.Sizeof(*wc))
	atom, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(wc)))
	if atom == 0 {
		return fmt.Errorf("RegisterClassExW: %v", err)
	}
	defer func() {
		procUnregisterClass.Call(uintptr(unsafe.Pointer(className)), hinst)
		runtime.KeepAlive(className)
	}()
	// HWND_MESSAGE windows do not receive broadcast messages. An
	// unshown top-level tool window receives TaskbarCreated and the
	// existing end-session messages without a visible window/button.
	title, _ := windows.UTF16PtrFromString("Zapret Manager")
	hwnd, _, err := procCreateWindowEx.Call(wsExToolWindow, uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)), wsPopup, 0, 0, 0, 0, 0, 0, hinst, 0)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW: %v", err)
	}
	tray.hwnd = hwnd
	defer func() {
		tray.quit = true // cleanup must not post a second WM_QUIT
		procKillTimer.Call(hwnd, 1)
		trayNotify(nimDelete)
		procDestroyWindow.Call(hwnd)
		if tray.hicon != 0 {
			procDestroyIcon.Call(tray.hicon)
		}
		tray.hwnd, tray.hicon = 0, 0
		tray.iconAdded = false
	}()
	timer, _, err := procSetTimer.Call(hwnd, 1, 3000, 0)
	if timer == 0 {
		return fmt.Errorf("SetTimer: %v", err)
	}
	traySyncIcon(false)
	var m msgStruct
	for {
		r, _, err := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		switch int32(r) {
		case -1:
			return fmt.Errorf("GetMessageW: %v", err)
		case 0:
			if tray.quit {
				return nil
			}
			return fmt.Errorf("окно трея завершилось неожиданно")
		}
		procTranslateMsg.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMsg.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// runTray is the companion entry (hidden `tray` command): user
// session, no elevation, the pipe backend.
func runTray() int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !acquireTrayMutex() {
		return 0 // another tray owns this session's registration
	}
	defer releaseTrayMutex()
	self, _ := os.Executable()
	if osx.ServiceInstalled() {
		osx.TrayRunEnsureSelf(self) // Р-14 self-heal of the Run entry
	}
	// The existing cache refresh may wait for Explorer; do not let
	// it block the tray's registration and message loop.
	go osx.RefreshIconCacheOnce(app.ExePath(), app.Version)
	if err := trayLoop(pipeBackend{}); err != nil {
		app.Logf("tray: %v", err)
		return 1
	}
	return 0
}

// startHostTray hosts the tray inside the console process (direct
// backend): no pipe round-trip for its own icon. If an old companion
// holds the session mutex, keep trying until it leaves; never create
// a second icon and never permanently skip the host's tray.
func startHostTray() {
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		cacheStarted := false
		waitLogged := false
		for !app.ExitRequested() {
			if acquireTrayMutex() {
				if !cacheStarted {
					cacheStarted = true
					go osx.RefreshIconCacheOnce(app.ExePath(), app.Version)
				}
				err := trayLoop(directBackend{})
				releaseTrayMutex()
				if err == nil {
					return
				}
				app.Logf("tray: %v; повторим запуск трея", err)
			} else if !waitLogged {
				waitLogged = true
				app.Logf("tray: мьютекс сеанса недоступен; ждём освобождения")
			}
			time.Sleep(3 * time.Second)
		}
	}()
}
