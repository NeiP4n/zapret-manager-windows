package main

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/ctl"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/web"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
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
	gdi32     = windows.NewLazySystemDLL("gdi32")
	kernel32w = windows.NewLazySystemDLL("kernel32")

	procShellNotifyIcon        = shell32.NewProc("Shell_NotifyIconW")
	procShellNotifyIconGetRect = shell32.NewProc("Shell_NotifyIconGetRect")
	procTrayMonitorFromRect    = user32.NewProc("MonitorFromRect")
	procTrayMonitorFromWindow  = user32.NewProc("MonitorFromWindow")
	procFindWindowEx           = user32.NewProc("FindWindowExW")
	procRegisterClassEx        = user32.NewProc("RegisterClassExW")
	procCreateWindowEx         = user32.NewProc("CreateWindowExW")
	procDefWindowProc          = user32.NewProc("DefWindowProcW")
	procGetMessage             = user32.NewProc("GetMessageW")
	procTranslateMsg           = user32.NewProc("TranslateMessage")
	procDispatchMsg            = user32.NewProc("DispatchMessageW")
	procPostQuitMsg            = user32.NewProc("PostQuitMessage")
	procSetTimer               = user32.NewProc("SetTimer")
	procCreatePopupMenu        = user32.NewProc("CreatePopupMenu")
	procSetMenuInfo            = user32.NewProc("SetMenuInfo")
	procAppendMenu             = user32.NewProc("AppendMenuW")
	procDestroyMenu            = user32.NewProc("DestroyMenu")
	procTrackPopupMenu         = user32.NewProc("TrackPopupMenu")
	procGetCursorPos           = user32.NewProc("GetCursorPos")
	procSetForeground          = user32.NewProc("SetForegroundWindow")
	procDestroyWindow          = user32.NewProc("DestroyWindow")
	procCreateIconRes          = user32.NewProc("CreateIconFromResourceEx")
	procGetDpiForWindow        = user32.NewProc("GetDpiForWindow")
	procGetSystemMetricsForDpi = user32.NewProc("GetSystemMetricsForDpi")
	procGetSystemMetrics       = user32.NewProc("GetSystemMetrics")
	procGetModuleHandle        = kernel32w.NewProc("GetModuleHandleW")
	procRegisterMessage        = user32.NewProc("RegisterWindowMessageW")
	procUnregisterClass        = user32.NewProc("UnregisterClassW")
	procKillTimer              = user32.NewProc("KillTimer")
	procDestroyIcon            = user32.NewProc("DestroyIcon")
	procRtlMoveMemory          = kernel32w.NewProc("RtlMoveMemory")
	procCreateBrush            = gdi32.NewProc("CreateSolidBrush")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procSetTextColor           = gdi32.NewProc("SetTextColor")
	procSetBkMode              = gdi32.NewProc("SetBkMode")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procCreateFont             = gdi32.NewProc("CreateFontW")
	procDrawText               = user32.NewProc("DrawTextW")
	procFillRect               = user32.NewProc("FillRect")
	procEllipse                = gdi32.NewProc("Ellipse")
	procRoundRect              = gdi32.NewProc("RoundRect")
	procCreatePen              = gdi32.NewProc("CreatePen")
	procDwmSetWindowAttribute  = windows.NewLazySystemDLL("dwmapi").NewProc("DwmSetWindowAttribute")
	procFindWindow             = user32.NewProc("FindWindowW")
	procGetWindowThread        = user32.NewProc("GetWindowThreadProcessId")
	procEnumThreadWindows      = user32.NewProc("EnumThreadWindows")
	procGetClassName           = user32.NewProc("GetClassNameW")
	procGetWindowLongPtr       = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtr       = user32.NewProc("SetWindowLongPtrW")
	procSetWindowPos           = user32.NewProc("SetWindowPos")
)

const (
	trayCallbackMsg   = 0x8001 // WM_APP + 1
	wmRButtonUp       = 0x0205
	wmContextMenu     = 0x007B
	wmTimer           = 0x0113
	wmDPIChanged      = 0x02E0
	wmDestroy         = 0x0002
	wmQueryEndSession = 0x0011
	wmMeasureItem     = 0x002C
	wmDrawItem        = 0x002B
	wmLButtonUp       = 0x0202
	wmLButtonDblClk   = 0x0203

	nimDelete = 2

	wsPopup         = 0x80000000
	wsExToolWindow  = 0x80
	wsBorder        = 0x00800000
	gwlStyle        = ^uintptr(15) // -16
	gwlExStyle      = ^uintptr(19) // -20
	menuNoCheck     = 0x80000000
	mimStyle        = 0x10
	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020

	nifMessage = 0x1
	nifIcon    = 0x2
	nifTip     = 0x4

	mfString    = 0x0
	mfDisabled  = 0x2
	mfGrayed    = 0x1
	mfOwnerDraw = 0x100

	mimBackground = 0x2
	psSolid       = 0

	odtMenu     = 1
	odsSelected = 0x0001
	odsDisabled = 0x0004

	dtSingleLine  = 0x20
	dtVCenter     = 0x04
	dtLeft        = 0x00
	dtRight       = 0x02
	dtEndEllipsis = 0x8000

	tpmReturnCmd = 0x0100
	tpmRightBtn  = 0x0002

	menuOpen                  = 1002
	menuZapret                = 1003
	menuVPN                   = 1004
	menuShutdown              = 1005
	menuAutostart             = 1006
	menuStatus                = 1001
	menuGap                   = 1007
	menuAdminTerminal         = 1010
	dwmWindowCornerPreference = 33
	dwmBorderColor            = 34
	dwmCornerRound            = 2
	dwmColorNone              = 0xFFFFFFFE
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
type trayRect struct{ Left, Top, Right, Bottom int32 }
type menuInfo struct {
	CbSize        uint32
	FMask         uint32
	DwStyle       uint32
	CyMax         uint32
	HbrBack       uintptr
	DwContextHelp uint32
	DwMenuData    uintptr
}
type measureItemStruct struct {
	CtlType, CtlID, ItemID, ItemWidth, ItemHeight uint32
	ItemData                                      uintptr
}
type drawItemStruct struct {
	CtlType, CtlID, ItemID, ItemAction, ItemState uint32
	HwndItem, HDC                                 uintptr
	RcItem                                        trayRect
	ItemData                                      uintptr
}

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
	iconID         string
	classicAccent  string
	iconSize       int
	wantedIcon     string
	iconReply      chan trayAppearance
	appearance     trayAppearance
	iconPending    bool
	healthReply    chan trayHealthResult
	healthPending  bool
	exeIdentity    os.FileInfo
	exeProbeError  string
	taskbarCreated uint32
	drawItems      map[uint]ctl.MenuItem
	styledPopup    uintptr
}

var tray trayState
var trayWindowCallback uintptr

var trayPopupEnumCallback = windows.NewCallback(func(hwnd, _ uintptr) uintptr {
	var name [64]uint16
	procGetClassName.Call(hwnd, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	if windows.UTF16ToString(name[:]) != "#32768" {
		return 1
	}
	if tray.styledPopup == hwnd {
		return 1
	}
	tray.styledPopup = hwnd
	style, _, _ := procGetWindowLongPtr.Call(hwnd, gwlStyle)
	exStyle, _, _ := procGetWindowLongPtr.Call(hwnd, gwlExStyle)
	if clean := exStyle &^ uintptr(0x301); clean != exStyle {
		procSetWindowLongPtr.Call(hwnd, gwlExStyle, clean)
		procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoZOrder|swpNoActivate|swpFrameChanged)
	}
	if style&wsBorder != 0 {
		procSetWindowLongPtr.Call(hwnd, gwlStyle, style&^uintptr(wsBorder))
		procSetWindowPos.Call(hwnd, 0, 0, 0, 0, 0, swpNoSize|swpNoMove|swpNoZOrder|swpNoActivate|swpFrameChanged)
	}
	corner := uint32(dwmCornerRound)
	procDwmSetWindowAttribute.Call(hwnd, dwmWindowCornerPreference, uintptr(unsafe.Pointer(&corner)), unsafe.Sizeof(corner))
	bg, _, _, _, _, _ := trayColors()
	color := uint32(bg)
	procDwmSetWindowAttribute.Call(hwnd, dwmBorderColor, uintptr(unsafe.Pointer(&color)), unsafe.Sizeof(color))
	runtime.KeepAlive(&corner)
	runtime.KeepAlive(&color)
	return 1
})

func styleTrayPopupWindow() {
	procEnumThreadWindows.Call(uintptr(windows.GetCurrentThreadId()), trayPopupEnumCallback, 0)
}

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

// Prefer the taskbar on the monitor containing our registered icon.
// Without a trustworthy rectangle or matching taskbar, keep the primary fallback.
func trayTaskbarForMonitor(primary, monitor uintptr, monitorOf func(uintptr) uintptr, nextSecondary func(uintptr) uintptr) uintptr {
	if monitor == 0 || (primary != 0 && monitorOf(primary) == monitor) {
		return primary
	}
	var previous uintptr
	// Explorer may rebuild its windows during enumeration. Bound the walk.
	for i := 0; i < 32; i++ {
		next := nextSecondary(previous)
		if next == 0 || next == previous {
			break
		}
		if monitorOf(next) == monitor {
			return next
		}
		previous = next
	}
	return primary
}

type trayIconIdentifier struct {
	Size uint32
	Hwnd uintptr
	UID  uint32
	Guid windows.GUID
}

func trayIconTaskbar(primary uintptr) uintptr {
	if !tray.iconAdded || tray.hwnd == 0 || procShellNotifyIconGetRect.Find() != nil || procTrayMonitorFromRect.Find() != nil || procTrayMonitorFromWindow.Find() != nil || procFindWindowEx.Find() != nil {
		return primary
	}
	// Query in one DPI context on one OS thread. This does not change
	// the existing tray window's DPI awareness or any system setting.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if overlayThreadDPI.Find() == nil {
		old, _, _ := overlayThreadDPI.Call(^uintptr(3))
		if old != 0 {
			defer overlayThreadDPI.Call(old)
		}
	}
	id := trayIconIdentifier{Hwnd: tray.hwnd, UID: 1}
	id.Size = uint32(unsafe.Sizeof(id))
	var rect trayRect
	hr, _, _ := procShellNotifyIconGetRect.Call(uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&rect)))
	if uint32(hr) != 0 || rect.Right <= rect.Left || rect.Bottom <= rect.Top {
		return primary
	}
	monitor, _, _ := procTrayMonitorFromRect.Call(uintptr(unsafe.Pointer(&rect)), 0)
	secondary, _ := windows.UTF16PtrFromString("Shell_SecondaryTrayWnd")
	return trayTaskbarForMonitor(primary, monitor, func(hwnd uintptr) uintptr {
		m, _, _ := procTrayMonitorFromWindow.Call(hwnd, 0)
		return m
	}, func(after uintptr) uintptr {
		next, _, _ := procFindWindowEx.Call(0, after, uintptr(unsafe.Pointer(secondary)), 0)
		return next
	})
}

// The hidden tray window may be virtualized; use Explorer's taskbar DPI.
// Before registration, or when the shell cannot locate the icon, use primary.

func trayTargetIconSize() int {
	const smCXSMIcon = 49
	taskbarName, _ := windows.UTF16PtrFromString("Shell_TrayWnd")
	hwnd, _, _ := procFindWindow.Call(uintptr(unsafe.Pointer(taskbarName)), 0)
	hwnd = trayIconTaskbar(hwnd)
	if hwnd != 0 && procGetDpiForWindow.Find() == nil && procGetSystemMetricsForDpi.Find() == nil {
		dpi, _, _ := procGetDpiForWindow.Call(hwnd)
		if dpi != 0 {
			n, _, _ := procGetSystemMetricsForDpi.Call(smCXSMIcon, dpi)
			if n >= 8 && n <= 256 {
				return int(n)
			}
		}
	}
	n, _, _ := procGetSystemMetrics.Call(smCXSMIcon)
	if n >= 8 && n <= 256 {
		return int(n)
	}
	return 16
}

func trayHIcon() uintptr { return trayIconHandle(trayIconData, trayTargetIconSize()) }

func trayEmbeddedAssets() [][]byte {
	blue, _ := app.AppIconBytes("blue")
	graphite, _ := app.AppIconBytes("graphite")
	return [][]byte{trayIconData, blue, graphite}
}

func refreshTrayIconCache() {
	osx.RefreshIconCacheOnce(app.ExePath(), trayCacheIdentity(app.Version, trayEmbeddedAssets()...))
}

func trayIconFor(id string, size int) uintptr {
	if id == app.DefaultAppIcon {
		if data, err := trayClassicPNG(trayClassicAccent(), size); err == nil {
			if h := trayResourceHandle(data, size); h != 0 {
				return h
			}
		}
		return trayIconHandle(trayIconData, size)
	}
	data, ok := app.AppIconBytes(id)
	if !ok {
		return 0
	}
	return trayIconHandle(data, size)
}

func trayIconHandle(data []byte, size int) uintptr {
	for _, image := range trayIconResources(data, size) {
		if h := trayResourceHandle(image, size); h != 0 {
			sum := sha256.Sum256(data)
			app.Logf("tray: ресурс sha256=%x target=%d HICON=%#x", sum[:8], size, h)
			return h
		}
	}
	return 0
}

func trayResourceHandle(image []byte, size int) uintptr {
	if len(image) == 0 {
		return 0
	}
	// CreateIconFromResourceEx requires DWORD-aligned resource bits.
	aligned := make([]uint32, (len(image)+3)/4)
	copy(unsafe.Slice((*byte)(unsafe.Pointer(&aligned[0])), len(aligned)*4), image)
	h, _, _ := procCreateIconRes.Call(
		uintptr(unsafe.Pointer(&aligned[0])), uintptr(len(image)),
		1, 0x00030000, uintptr(size), uintptr(size), 0)
	runtime.KeepAlive(aligned)
	return h
}

func trayClassicAccent() string {
	if p := tray.appearance.Palette.Accent; p != "" {
		return p
	}
	if trayTheme() == "light" {
		return "#c96442"
	}
	return "#e99b80"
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
	targetSize := trayTargetIconSize()
	if tray.hicon == 0 {
		tray.hicon = trayIconFor(app.DefaultAppIcon, targetSize)
		if tray.hicon != 0 {
			tray.iconID = app.DefaultAppIcon
			tray.classicAccent = trayClassicAccent()
			tray.iconSize = targetSize
		}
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
	if targetSize != tray.iconSize {
		size, handle, changed := resizeTrayIcon(tray.iconSize, tray.hicon, targetSize,
			func(n int) uintptr { return trayIconFor(tray.iconID, n) },
			func(h uintptr) bool {
				old := tray.hicon
				tray.hicon = h
				ok := syncTrayRegistration(wasAdded, shellRecreated, trayNotify)
				tray.hicon = old
				return ok
			},
			func(h uintptr) { procDestroyIcon.Call(h) })
		if changed {
			tray.iconSize, tray.hicon, tray.iconAdded, tray.iconAttempted = size, handle, true, true
			if tray.iconID == app.DefaultAppIcon {
				tray.classicAccent = trayClassicAccent()
			}
			return
		}
	}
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

// Poll the narrow, read-only host command asynchronously: a slow pipe must
// never block the tray's window thread or discard the last known selection.
func trayPollIconChoice() {
	if tray.iconPending {
		select {
		case appearance := <-tray.iconReply:
			tray.iconPending = false
			if app.ValidAppIcon(appearance.Icon) {
				tray.wantedIcon = appearance.Icon
				tray.appearance = appearance
			}
		default:
		}
	}
	if !tray.iconPending {
		tray.iconPending = true
		reply, backend := tray.iconReply, tray.backend
		go func() {
			appearance, ok := backend.Icon()
			if !ok {
				appearance = trayAppearance{}
			}
			reply <- appearance
		}()
	}
	if tray.hicon == 0 || !app.ValidAppIcon(tray.wantedIcon) {
		return
	}
	id, handle, changed := replaceTrayIcon(tray.iconID, tray.hicon, tray.wantedIcon,
		func(id string) uintptr { return trayIconFor(id, tray.iconSize) },
		func(h uintptr) bool {
			old := tray.hicon
			tray.hicon = h
			tray.iconAdded = syncTrayRegistration(tray.iconAdded, false, trayNotify)
			tray.hicon = old
			return tray.iconAdded
		},
		func(h uintptr) { procDestroyIcon.Call(h) })
	tray.iconID, tray.hicon = id, handle
	if changed {
		if id == app.DefaultAppIcon {
			tray.classicAccent = trayClassicAccent()
		} else {
			tray.classicAccent = ""
		}
		// Refresh Explorer in the actual user session, not only in session 0.
		go osx.NotifyIconRefresh(osx.ShortcutIconPath(app.ExePath(), id))
	}
	// The classic ID can stay unchanged while its palette changes. Publish a
	// fresh HICON in that case, keeping the previous one if Explorer rejects it.
	if tray.iconID == app.DefaultAppIcon && tray.classicAccent != trayClassicAccent() {
		h := trayIconFor(app.DefaultAppIcon, tray.iconSize)
		if h != 0 {
			old := tray.hicon
			tray.hicon = h
			if syncTrayRegistration(tray.iconAdded, false, trayNotify) {
				tray.iconAdded = true
				tray.classicAccent = trayClassicAccent()
				procDestroyIcon.Call(old)
			} else {
				tray.hicon = old
				procDestroyIcon.Call(h)
			}
		}
	}
}

func trayPoll() {
	trayPollIconChoice()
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
	// Never query SCM or HTTP on the message thread. At most one
	// outstanding probe; the buffered reply cannot block after exit.
	if tray.healthPending {
		select {
		case result := <-tray.healthReply:
			tray.healthPending = false
			tray.exeIdentity = result.exe.identity
			if result.err != "" && result.err != tray.exeProbeError {
				app.Logf("tray: проверка установленного EXE: %s", result.err)
			}
			tray.exeProbeError = result.err
			alive := result.panel || ctl.SvcAliveClass(result.service) != 0
			handoff, err := requestTrayHandoff(result.exe.replaced, alive, func() error {
				return osx.SpawnDetached(app.ExePath(), []string{"tray", "handoff"})
			})
			if err != nil {
				app.Logf("tray: не удалось передать значок; сохраняем старый и повторим: %v", err)
			}
			if handoff {
				app.Logf("tray: установленный EXE заменён; передаём значок новому компаньону")
				trayQuit()
				return
			}
			trayApplyHealth(result.service, result.panel)
		default:
			return
		}
	}
	if tray.quit {
		return
	}
	tray.healthPending = true
	reply, original := tray.healthReply, tray.exeIdentity
	handedOff := argAt(2) == "handoff"
	go func() {
		exe, err := observeTrayExecutable(original, app.ExePath(), handedOff, trayEmbeddedAssets()...)
		svc, up := trayHostProbe(func() string { return osx.ServiceState(app.ServiceName) }, ctl.SvcAliveClass, panelUp)
		result := trayHealthResult{service: svc, panel: up, exe: exe}
		if err != nil {
			result.err = err.Error()
		}
		reply <- result
	}()
}

type trayHealthResult struct {
	service string
	panel   bool
	exe     trayExeObservation
	err     string
}

func trayApplyHealth(svc string, up bool) {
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

func appendItem(menu uintptr, id uint, flags uintptr, item ctl.MenuItem) {
	if tray.drawItems == nil {
		tray.drawItems = map[uint]ctl.MenuItem{}
	}
	tray.drawItems[id] = item
	procAppendMenu.Call(menu, flags|mfOwnerDraw, uintptr(id), uintptr(id))
}

func trayColor(value, fallback string) uintptr {
	value = strings.TrimPrefix(value, "#")
	if len(value) != 6 {
		value = strings.TrimPrefix(fallback, "#")
	}
	n, err := strconv.ParseUint(value, 16, 32)
	if err != nil {
		n, _ = strconv.ParseUint(strings.TrimPrefix(fallback, "#"), 16, 32)
	}
	r, g, b := (n>>16)&255, (n>>8)&255, n&255
	return uintptr(r | g<<8 | b<<16)
}

func trayTheme() string {
	theme := tray.appearance.Theme
	if theme == "auto" || theme == "" {
		key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
		if err == nil {
			value, _, readErr := key.GetIntegerValue("AppsUseLightTheme")
			key.Close()
			if readErr == nil && value != 0 {
				theme = "light"
			}
		}
	}
	return theme
}

func trayColors() (bg, hover, text, muted, accent, danger uintptr) {
	p := tray.appearance.Palette
	theme := trayTheme()
	if theme == "light" {
		return trayColor(p.Sidebar, "#f3f1eb"), trayColor(p.Panel, "#e9e6de"), trayColor(p.Text, "#242321"), trayColor(p.Muted, "#77736c"), trayColor(p.Accent, "#bd6547"), trayColor("", "#a83f31")
	}
	return trayColor(p.Sidebar, "#1f1e1d"), trayColor(p.Panel, "#30302e"), trayColor(p.Text, "#f5f4ef"), trayColor(p.Muted, "#aaa69c"), trayColor(p.Accent, "#e99b80"), trayColor("", "#f29c88")
}

func drawTrayMenuItem(item drawItemStruct) uintptr {
	if item.CtlType != odtMenu {
		return 0
	}
	entry, ok := tray.drawItems[uint(item.ItemData)]
	if !ok {
		return 0
	}
	bg, hover, fg, muted, accent, danger := trayColors()
	// Paint the entire owner-drawn item, including the native menu gutters.
	background, _, _ := procCreateBrush.Call(bg)
	procFillRect.Call(item.HDC, uintptr(unsafe.Pointer(&item.RcItem)), background)
	procDeleteObject.Call(background)
	if entry.ID == "gap" {
		return 1
	}
	fill := bg
	if item.ItemState&odsSelected != 0 && entry.ID != "status" {
		fill = hover
	}
	brush, _, _ := procCreateBrush.Call(fill)
	pen, _, _ := procCreatePen.Call(psSolid, 1, fill)
	oldBrush, _, _ := procSelectObject.Call(item.HDC, brush)
	oldPen, _, _ := procSelectObject.Call(item.HDC, pen)
	procRoundRect.Call(item.HDC, uintptr(item.RcItem.Left+5), uintptr(item.RcItem.Top+1), uintptr(item.RcItem.Right-5), uintptr(item.RcItem.Bottom-1), 18, 18)
	procSelectObject.Call(item.HDC, oldPen)
	procSelectObject.Call(item.HDC, oldBrush)
	procDeleteObject.Call(pen)
	procDeleteObject.Call(brush)
	centerY := (item.RcItem.Top + item.RcItem.Bottom) / 2
	iconColor := muted
	if entry.Checked || entry.ID == "status" || entry.ID == "open" {
		iconColor = accent
	}
	if entry.ID == "shutdown" {
		iconColor = danger
	}
	drawTrayMenuIcon(item.HDC, entry.ID, item.RcItem.Left+12, centerY-9, iconColor)
	if entry.Checked {
		markBrush, _, _ := procCreateBrush.Call(accent)
		oldBrush, _, _ := procSelectObject.Call(item.HDC, markBrush)
		procEllipse.Call(item.HDC, uintptr(item.RcItem.Right-18), uintptr(centerY-3), uintptr(item.RcItem.Right-12), uintptr(centerY+3))
		procSelectObject.Call(item.HDC, oldBrush)
		procDeleteObject.Call(markBrush)
	}
	if entry.ID == "status" {
		fg = muted
	}
	if entry.ID == "shutdown" {
		fg = danger
	}
	if item.ItemState&odsDisabled != 0 {
		fg = muted
	}
	procSetBkMode.Call(item.HDC, 1)
	procSetTextColor.Call(item.HDC, fg)
	weight := uintptr(500)
	if entry.ID == "open" {
		weight = 600
	}
	fontName, _ := windows.UTF16PtrFromString("Segoe UI Variable Text")
	font, _, _ := procCreateFont.Call(uintptr(^uint32(13)), 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(fontName)))
	oldFont, _, _ := procSelectObject.Call(item.HDC, font)
	text, _ := windows.UTF16FromString(entry.Label)
	r := item.RcItem
	r.Left += 38
	r.Right -= 24
	if entry.ID == "status" {
		// Keep the live status readable below a stable brand heading.
		header := r
		header.Bottom = header.Top + 22
		brand, _ := windows.UTF16FromString("Zapret Manager")
		procSetTextColor.Call(item.HDC, accent)
		procDrawText.Call(item.HDC, uintptr(unsafe.Pointer(&brand[0])), uintptr(len(brand)-1), uintptr(unsafe.Pointer(&header)), dtSingleLine|dtVCenter|dtLeft|dtEndEllipsis)
		r.Top += 21
		procSetTextColor.Call(item.HDC, muted)
	}
	procDrawText.Call(item.HDC, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)-1), uintptr(unsafe.Pointer(&r)), dtSingleLine|dtVCenter|dtLeft|dtEndEllipsis)
	procSelectObject.Call(item.HDC, oldFont)
	procDeleteObject.Call(font)
	return 1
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
	tray.styledPopup = 0
	defer func() { tray.styledPopup = 0 }()
	st, reachable := tray.backend.Status()
	note := ""
	if !reachable {
		note = trayDownNote()
	}
	items := ctl.MenuModel(st, reachable, note)
	showAdminTerminal := trayCanOpenAdminTerminal(tray.backend)
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	bg, _, _, _, _, _ := trayColors()
	backgroundBrush, _, _ := procCreateBrush.Call(bg)
	if backgroundBrush != 0 {
		info := menuInfo{CbSize: uint32(unsafe.Sizeof(menuInfo{})), FMask: mimBackground | mimStyle, DwStyle: menuNoCheck, HbrBack: backgroundBrush}
		procSetMenuInfo.Call(menu, uintptr(unsafe.Pointer(&info)))
		runtime.KeepAlive(&info)
		defer procDeleteObject.Call(backgroundBrush)
	}
	defer procDestroyMenu.Call(menu)
	tray.drawItems = map[uint]ctl.MenuItem{}
	defer func() { tray.drawItems = nil }()
	for _, it := range items {
		flags := uintptr(0)
		if !it.Enabled {
			flags |= mfDisabled | mfGrayed
		}
		switch it.ID {
		case "status":
			appendItem(menu, menuStatus, flags, it)
			appendItem(menu, menuGap, 0, ctl.MenuItem{ID: "gap"})
		case "open":
			appendItem(menu, menuOpen, flags, it)
			if showAdminTerminal {
				appendItem(menu, menuAdminTerminal, 0, ctl.MenuItem{ID: "admin-terminal", Label: "Командная строка (админ)", Enabled: true})
			}
		case "zapret":
			appendItem(menu, menuZapret, flags, it)
		case "vpn":
			appendItem(menu, menuVPN, flags, it)
		case "autostart":
			appendItem(menu, menuAutostart, flags, it)
		case "shutdown":
			appendItem(menu, menuGap+1, 0, ctl.MenuItem{ID: "gap"})
			appendItem(menu, menuShutdown, flags, it)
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
	case menuAdminTerminal:
		if showAdminTerminal && trayCanOpenAdminTerminal(tray.backend) {
			if err := trayOpenAdminTerminal(tray.hwnd); err != nil {
				app.Logf("tray admin terminal: %v", err)
				trayReportAdminTerminalError(tray.hwnd)
			}
		}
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
	if m == wmMeasureItem && l != 0 {
		var mi measureItemStruct
		procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&mi)), l, unsafe.Sizeof(mi))
		if mi.CtlType == odtMenu {
			if _, ok := tray.drawItems[uint(mi.ItemData)]; ok {
				styleTrayPopupWindow()
				mi.ItemWidth = 280
				mi.ItemHeight = 32
				if mi.ItemID == menuStatus {
					mi.ItemHeight = 48
				}
				if mi.ItemID == menuGap || mi.ItemID == menuGap+1 {
					mi.ItemHeight = 6
				}
				procRtlMoveMemory.Call(l, uintptr(unsafe.Pointer(&mi)), unsafe.Sizeof(mi))
				return 1
			}
		}
	}
	if m == wmDrawItem && l != 0 {
		var item drawItemStruct
		procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&item)), l, unsafe.Sizeof(item))
		styleTrayPopupWindow()
		return drawTrayMenuItem(item)
	}
	switch m {
	case trayCallbackMsg:
		if l == wmRButtonUp || l == wmContextMenu || l == wmLButtonUp || l == wmLButtonDblClk {
			trayShowMenu()
		}
		return 0
	case wmTimer:
		trayPoll()
		return 0
	case wmDPIChanged:
		traySyncIcon(false)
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
	tray = trayState{backend: b, started: time.Now(), iconReply: make(chan trayAppearance, 1), healthReply: make(chan trayHealthResult, 1)}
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
	stopPingOverlay := startPingOverlay(b)
	defer stopPingOverlay()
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
	trayPollIconChoice()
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
	if argAt(2) == "handoff" {
		// The predecessor keeps its mutex until its window and HICON
		// are destroyed. A normal duplicate never waits or steals it.
		deadline := time.Now().Add(10 * time.Second)
		for !acquireTrayMutex() {
			if !time.Now().Before(deadline) {
				return 0
			}
			time.Sleep(100 * time.Millisecond)
		}
	} else if !acquireTrayMutex() {
		return 0 // another tray owns this session's registration
	}
	defer releaseTrayMutex()
	self, _ := os.Executable()
	if osx.ServiceInstalled() {
		osx.TrayRunEnsureSelf(self) // Р-14 self-heal of the Run entry
	}
	// The existing cache refresh may wait for Explorer; do not let
	// it block the tray's registration and message loop.
	go refreshTrayIconCache()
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
					go refreshTrayIconCache()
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
