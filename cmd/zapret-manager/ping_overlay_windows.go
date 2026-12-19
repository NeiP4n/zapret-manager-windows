//go:build windows

package main

import (
	"context"
	"fmt"
	"math"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
	"golang.org/x/sys/windows"
)

const pingOverlayUpdate = 0x8055
const pingMoveTimer = 73
const pingMonitorTimer = 74

var (
	overlayMonitorFromPoint  = user32.NewProc("MonitorFromPoint")
	overlayMonitorFromWindow = user32.NewProc("MonitorFromWindow")
	overlayForeground        = user32.NewProc("GetForegroundWindow")
	overlayGetMonitorInfo    = user32.NewProc("GetMonitorInfoW")
	overlayThreadDPI         = user32.NewProc("SetThreadDpiAwarenessContext")
	overlayPost              = user32.NewProc("PostMessageW")
	overlayShow              = user32.NewProc("ShowWindow")
	overlayBegin             = user32.NewProc("BeginPaint")
	overlayEnd               = user32.NewProc("EndPaint")
	overlayRect              = user32.NewProc("GetClientRect")
	overlayFill              = user32.NewProc("FillRect")
	overlayInvalidate        = user32.NewProc("InvalidateRect")
	overlayLayer             = user32.NewProc("SetLayeredWindowAttributes")
	overlayCallback          uintptr
	overlayWindow            *pingWindow
)

type overlayMonitorInfo struct {
	Size          uint32
	Monitor, Work trayRect
	Flags         uint32
}

func pingMonitorPosition(bounds trayRect, width, height, x, y int) (int, int) {
	spanX := int(bounds.Right-bounds.Left) - width
	spanY := int(bounds.Bottom-bounds.Top) - height
	if spanX < 0 {
		spanX = 0
	}
	if spanY < 0 {
		spanY = 0
	}
	return int(bounds.Left) + spanX*x/1000, int(bounds.Top) + spanY*y/1000
}

// Monitor bounds use virtual desktop coordinates, which may be negative.
func overlayMonitor(screen string) (uintptr, trayRect) {
	if overlayMonitorFromPoint.Find() == nil && overlayGetMonitorInfo.Find() == nil {
		var monitor uintptr
		if screen != "primary" {
			foreground, _, _ := overlayForeground.Call()
			if foreground != 0 {
				monitor, _, _ = overlayMonitorFromWindow.Call(foreground, 2) // nearest monitor
			}
		}
		if monitor == 0 {
			monitor, _, _ = overlayMonitorFromPoint.Call(0, 1) // primary
		}
		info := overlayMonitorInfo{}
		info.Size = uint32(unsafe.Sizeof(info))
		if monitor != 0 {
			ok, _, _ := overlayGetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info)))
			if ok != 0 && info.Monitor.Right > info.Monitor.Left && info.Monitor.Bottom > info.Monitor.Top {
				return monitor, overlayUsableBounds(info)
			}
		}
	}
	w, _, _ := procGetSystemMetrics.Call(0)
	h, _, _ := procGetSystemMetrics.Call(1)
	return 0, trayRect{Right: int32(w), Bottom: int32(h)}
}

func overlayUsableBounds(info overlayMonitorInfo) trayRect {
	w, m := info.Work, info.Monitor
	if w.Left >= m.Left && w.Top >= m.Top && w.Right <= m.Right && w.Bottom <= m.Bottom && w.Right > w.Left && w.Bottom > w.Top {
		return w
	}
	return m
}

const pingMoveDuration = 55 * time.Millisecond

func overlayPositionInterval(active bool) time.Duration {
	if active {
		return 30 * time.Millisecond
	}
	// Tick only while enabled; discover the first preview promptly.
	return 60 * time.Millisecond
}

func overlayMoveProgress(elapsed time.Duration) float64 {
	t := math.Max(0, math.Min(1, float64(elapsed)/float64(pingMoveDuration)))
	return t * (2 - t)
}

type overlayPeerCache struct {
	path, peer string
	at         time.Time
}

func (c *overlayPeerCache) lookup(now time.Time, path string, scan func(string) string) string {
	if path == "" {
		*c = overlayPeerCache{}
		return ""
	}
	if !strings.EqualFold(c.path, path) || c.at.IsZero() || now.Sub(c.at) >= 4*time.Second {
		c.path, c.peer, c.at = path, scan(path), now
	}
	return c.peer
}

type pingWindow struct {
	mu                           sync.Mutex
	pending                      app.PingOverlay
	pendingText                  string
	pendingVPN                   string
	closed                       bool
	config                       app.PingOverlay
	text                         string
	vpnText                      string
	mainWidth                    int
	windowWidth, windowHeight    int
	hwnd                         uintptr
	stop                         chan struct{}
	visible                      bool
	monitor                      uintptr
	bounds                       trayRect
	x, y, fromX, fromY, toX, toY float64
	moveStart                    time.Time
}

func (p *pingWindow) queueUpdate(cfg app.PingOverlay, text, vpn string, post func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	p.pending, p.pendingText, p.pendingVPN = cfg, text, vpn
	post()
}

func (p *pingWindow) move(hwnd uintptr, x, y int) {
	if !p.visible {
		p.x, p.y, p.toX, p.toY = float64(x), float64(y), float64(x), float64(y)
		return
	}
	if p.toX == float64(x) && p.toY == float64(y) {
		return
	}
	// Keep the timer running across pointer samples. Re-arming it for
	// each target delays the next frame and stutters under a steady drag.
	startTimer := p.moveStart.IsZero()
	p.fromX, p.fromY, p.toX, p.toY = p.x, p.y, float64(x), float64(y)
	p.moveStart = time.Now()
	if startTimer {
		procSetTimer.Call(hwnd, pingMoveTimer, 16, 0)
	}
}

func (p *pingWindow) animate(hwnd uintptr) {
	if p.moveStart.IsZero() {
		return
	}
	ease := overlayMoveProgress(time.Since(p.moveStart))
	p.x, p.y = p.fromX+(p.toX-p.fromX)*ease, p.fromY+(p.toY-p.fromY)*ease
	procSetWindowPos.Call(hwnd, 0, uintptr(int(math.Round(p.x))), uintptr(int(math.Round(p.y))), 0, 0, 0x15) // no size, no z-order, no activate
	if ease >= 1 {
		p.stopMove(hwnd)
	}
}

func (p *pingWindow) stopMove(hwnd uintptr) {
	procKillTimer.Call(hwnd, pingMoveTimer)
	p.moveStart = time.Time{}
}

type overlayPaint struct {
	DC                   uintptr
	Erase                int32
	Rect                 trayRect
	Restore, Incremental int32
	Reserved             [32]byte
}

func pingOverlayProc(hwnd uintptr, msg uint32, wparam, lparam uintptr) uintptr {
	p := overlayWindow
	if p == nil {
		r, _, _ := procDefWindowProc.Call(hwnd, uintptr(msg), wparam, lparam)
		return r
	}
	switch msg {
	case 0x007E, 0x02E0: // WM_DISPLAYCHANGE / WM_DPICHANGED
		overlayPost.Call(hwnd, pingOverlayUpdate, 0, 0)
		return 0
	case wmTimer:
		if wparam == pingMonitorTimer {
			if p.visible {
				monitor, bounds := overlayMonitor(p.config.Screen)
				if monitor != p.monitor || bounds != p.bounds {
					overlayPost.Call(hwnd, pingOverlayUpdate, 0, 0)
				}
			}
			return 0
		}
		if wparam == pingMoveTimer {
			p.animate(hwnd)
			return 0
		}
	case pingOverlayUpdate:
		p.mu.Lock()
		cfg, text, vpnText := p.pending, p.pendingText, p.pendingVPN
		p.mu.Unlock()
		oldCfg, oldText, oldVPN := p.config, p.text, p.vpnText
		p.config, p.text, p.vpnText = cfg, text, vpnText
		oldCfg.X, oldCfg.Y = cfg.X, cfg.Y
		repaint := !p.visible || oldCfg != cfg || oldText != text || oldVPN != vpnText
		if !cfg.Enabled {
			p.stopMove(hwnd)
			p.visible = false
			overlayShow.Call(hwnd, 0)
			return 0
		}
		widthFor := func(t string) int { return int(float64(cfg.Size)*0.72*float64(utf8.RuneCountInString(t))) + 24 }
		p.mainWidth = widthFor(pingSlotText(cfg.Mode, text))
		width, height := p.mainWidth, cfg.Size+18
		if vpnText != "" {
			width += widthFor("VPN 9999 мс") + cfg.Size + 12
		}
		if repaint {
			alpha := uintptr(255 * cfg.Opacity / 100)
			if cfg.Transparent {
				overlayLayer.Call(hwnd, 0x030201, alpha, 3)
			} else {
				overlayLayer.Call(hwnd, 0, alpha, 2)
			}
		}
		monitor, bounds := overlayMonitor(cfg.Screen)
		x, y := pingMonitorPosition(bounds, width, height, cfg.X, cfg.Y)
		changedMonitor := p.monitor != monitor || p.bounds != bounds
		p.monitor, p.bounds = monitor, bounds
		if changedMonitor {
			p.stopMove(hwnd)
			p.x, p.y, p.toX, p.toY = float64(x), float64(y), float64(x), float64(y)
		} else {
			p.move(hwnd, x, y)
		}
		// Keep the window at its current animated position while updating its size.
		if !p.visible || changedMonitor || p.windowWidth != width || p.windowHeight != height {
			procSetWindowPos.Call(hwnd, ^uintptr(0), uintptr(int(math.Round(p.x))), uintptr(int(math.Round(p.y))), uintptr(width), uintptr(height), 0x50)
			p.windowWidth, p.windowHeight = width, height
		}
		p.visible = true
		if repaint {
			overlayInvalidate.Call(hwnd, 0, 1)
		}
		return 0
	case 0x0014:
		return 1 // WM_ERASEBKGND
	case 0x000F: // WM_PAINT
		var ps overlayPaint
		dc, _, _ := overlayBegin.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if dc != 0 {
			var rect trayRect
			overlayRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))
			color := uintptr(0x282522)
			if p.config.Transparent {
				color = 0x030201
			}
			brush, _, _ := procCreateBrush.Call(color)
			if brush != 0 {
				overlayFill.Call(dc, uintptr(unsafe.Pointer(&rect)), brush)
				procDeleteObject.Call(brush)
			}
			fontName, _ := windows.UTF16PtrFromString(p.config.Font)
			font, _, _ := procCreateFont.Call(uintptr(int32(-p.config.Size)), 0, 0, 0, 500, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(fontName)))
			var old uintptr
			if font != 0 {
				old, _, _ = procSelectObject.Call(dc, font)
			}
			procSetTextColor.Call(dc, 0xF5F4EF)
			procSetBkMode.Call(dc, 1)
			if p.vpnText != "" {
				mainRect := rect
				mainRect.Right = int32(p.mainWidth)
				rect = mainRect
			}
			text, _ := windows.UTF16PtrFromString(p.text)
			if text != nil {
				procDrawText.Call(dc, uintptr(unsafe.Pointer(text)), ^uintptr(0), uintptr(unsafe.Pointer(&rect)), 0x25)
			}
			if font != 0 {
				if p.vpnText != "" {
					var full trayRect
					overlayRect.Call(hwnd, uintptr(unsafe.Pointer(&full)))
					full.Left = int32(p.mainWidth)
					drawVPNShield(dc, full.Left+4, (full.Bottom-int32(p.config.Size))/2, int32(p.config.Size), p.vpnText != "VPN —")
					full.Left += int32(p.config.Size) + 8
					label, _ := windows.UTF16PtrFromString(p.vpnText)
					if label != nil {
						procDrawText.Call(dc, uintptr(unsafe.Pointer(label)), ^uintptr(0), uintptr(unsafe.Pointer(&full)), 0x25)
					}
				}
				procSelectObject.Call(dc, old)
				procDeleteObject.Call(font)
			}
		}
		overlayEnd.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, uintptr(msg), wparam, lparam)
	return r
}

func startPingOverlay(b trayBackend) func() {
	// Windows dispatches messages to this window using its creation DPI context.
	// Keep the tray window's existing DPI context unchanged.
	if overlayThreadDPI.Find() == nil {
		old, _, _ := overlayThreadDPI.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2 (-4)
		if old != 0 {
			defer overlayThreadDPI.Call(old)
		}
	}
	hinst, _, _ := procGetModuleHandle.Call(0)
	name, _ := windows.UTF16PtrFromString("ZapretManagerPingOverlay")
	if overlayCallback == 0 {
		overlayCallback = windows.NewCallback(pingOverlayProc)
	}
	wc := wndClassEx{LpfnWndProc: overlayCallback, HInstance: hinst, LpszClassName: name}
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	atom, _, _ := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		return func() {}
	}
	p := &pingWindow{stop: make(chan struct{})}
	overlayWindow = p
	title, _ := windows.UTF16PtrFromString("Ping")
	// LAYERED | TOPMOST | TOOLWINDOW | NOACTIVATE | TRANSPARENT, WS_POPUP.
	hwnd, _, _ := procCreateWindowEx.Call(0x080800A8, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(title)), 0x80000000, 0, 0, 1, 1, 0, 0, hinst, 0)
	if hwnd == 0 {
		overlayWindow = nil
		procUnregisterClass.Call(uintptr(unsafe.Pointer(name)), hinst)
		return func() {}
	}
	p.hwnd = hwnd
	overlayLayer.Call(hwnd, 0, 255, 2)
	procSetTimer.Call(hwnd, pingMonitorTimer, 750, 0)
	go func() {
		type result struct {
			target string
			ms     int
			ok     bool
		}
		results := make(chan result, 1)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		// Probe independently of painting and settings polling. Only one
		// measurement can be in flight, even when the network is slow.
		probeTick := time.NewTicker(500 * time.Millisecond)
		defer probeTick.Stop()
		positionTick := time.NewTicker(overlayPositionInterval(false))
		positionTick.Stop()
		defer positionTick.Stop()
		var positionC <-chan time.Time
		type positionResult struct {
			position *app.PingPosition
			ok       bool
		}
		positions := make(chan positionResult, 1)
		positionPending := false
		var target, measuredTarget, focusPath, serverText string
		var peers overlayPeerCache
		var lastPoll, lastOK time.Time
		var probing bool
		var probeCancel context.CancelFunc
		defer func() {
			if probeCancel != nil {
				probeCancel()
			}
		}()
		var cfg app.PingOverlay
		var preview *app.PingPosition
		var vpn int
		var published bool
		var lastDisplay app.PingOverlay
		var lastText, lastVPN string
		publish := func() {
			text := serverText
			if cfg.Enabled && cfg.Mode == "focus" {
				text = "Окно · —"
				if focusPath != "" {
					text = filepath.Base(focusPath) + " · —"
					if measuredTarget == target && serverText != "" && serverText != "Ping —" {
						text = filepath.Base(focusPath) + " · " + strings.TrimPrefix(serverText, "Ping ")
					}
				}
			}
			if text == "" {
				text = "Ping —"
			}
			vpnText := ""
			if cfg.VPNPanel {
				vpnText = "VPN —"
				if vpn > 0 {
					vpnText = fmt.Sprintf("VPN %d мс", vpn)
				}
			}
			display := cfg
			if preview != nil && cfg.Enabled {
				display.X, display.Y = preview.X, preview.Y
			}
			if published && display == lastDisplay && text == lastText && vpnText == lastVPN {
				return
			}
			published, lastDisplay, lastText, lastVPN = true, display, text, vpnText
			p.queueUpdate(display, text, vpnText, func() { overlayPost.Call(hwnd, pingOverlayUpdate, 0, 0) })
		}
		refresh := func() {
			if cfg.Enabled || time.Since(lastPoll) >= 4*time.Second {
				lastPoll = time.Now()
				current, delay, ok := b.Overlay()
				if ok {
					cfg, vpn, lastOK = current.Normalized(), delay, time.Now()
				} else if time.Since(lastOK) > 10*time.Second {
					cfg.Enabled, vpn = false, 0
				}
			}
			if !cfg.Enabled {
				preview = nil
				positionTick.Stop()
				positionC = nil
				peers = overlayPeerCache{}
			} else if positionC == nil {
				positionTick.Reset(overlayPositionInterval(false))
				positionC = positionTick.C
			}
			publish()
		}
		probe := func() {
			next := ""
			if cfg.Enabled {
				if cfg.Mode == "focus" {
					focusPath = osx.ForegroundProcessPath()
					next = peers.lookup(time.Now(), focusPath, func(path string) string {
						// Only enumerate sockets. monitor.Read also calculates
						// routes and probes other applications unnecessarily.
						for _, row := range osx.UserNetworkApps() {
							if !strings.EqualFold(row.Path, path) || len(row.Addresses) == 0 {
								continue
							}
							address := row.Addresses[0]
							ip := net.ParseIP(address)
							if ip != nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
								return address
							}
						}
						return ""
					})
				} else {
					peers = overlayPeerCache{}
					next = cfg.Target
				}
			}
			if next != target {
				target, measuredTarget, serverText = next, "", "Ping —"
				if probeCancel != nil {
					probeCancel()
				}
			}
			if next != "" && !probing {
				probing = true
				host := next
				ctx, cancel := context.WithTimeout(context.Background(), 900*time.Millisecond)
				probeCancel = cancel
				go func() {
					defer cancel()
					ms, err := osx.PingHost(ctx, host)
					select {
					case results <- result{host, ms, err == nil}:
					case <-p.stop:
					}
				}()
			}
			publish()
		}
		refresh()
		probe()
		for {
			select {
			case <-p.stop:
				return
			case <-tick.C:
				refresh()
			case <-probeTick.C:
				probe()
			case <-positionC:
				if cfg.Enabled && !positionPending {
					positionPending = true
					go func() {
						position, ok := b.Position()
						positions <- positionResult{position, ok}
					}()
				}
			case pos := <-positions:
				positionPending = false
				if !pos.ok {
					continue
				}
				next := pos.position
				if cfg.Enabled {
					if (next == nil) != (preview == nil) || (next != nil && preview != nil && *next != *preview) {
						preview = next
						positionTick.Reset(overlayPositionInterval(next != nil))
						// The next regular refresh picks up the committed position.
						if next != nil {
							publish()
						} else {
							refresh()
						}
					}
				}
			case r := <-results:
				probing = false
				if r.target == target {
					measuredTarget = r.target
					serverText = "Ping —"
					if r.ok {
						serverText = fmt.Sprintf("Ping %d мс", r.ms)
					}
					publish()
				}
			}
		}
	}()
	return func() {
		p.mu.Lock()
		p.closed = true
		close(p.stop)
		p.mu.Unlock()
		procDestroyWindow.Call(hwnd)
		overlayWindow = nil
		procUnregisterClass.Call(uintptr(unsafe.Pointer(name)), hinst)
	}
}

// Vector shield mirrors the SVG shown in the panel.
func drawVPNShield(dc uintptr, x, y, size int32, ready bool) {
	type point struct{ X, Y int32 }
	pts := []point{{x + size/2, y}, {x + size, y + size/5}, {x + size*9/10, y + size*3/5}, {x + size/2, y + size}, {x + size/10, y + size*3/5}, {x, y + size/5}, {x + size/2, y}}
	color := uintptr(0xAAA9A6)
	if ready {
		color = 0x86D6A4
	}
	pen, _, _ := procCreatePen.Call(0, 2, color)
	if pen == 0 {
		return
	}
	old, _, _ := procSelectObject.Call(dc, pen)
	line := gdi32.NewProc("Polyline")
	line.Call(dc, uintptr(unsafe.Pointer(&pts[0])), uintptr(len(pts)))
	if !ready {
		return
	}
	check := []point{{x + size/4, y + size/2}, {x + size*9/20, y + size*7/10}, {x + size*3/4, y + size/3}}
	line.Call(dc, uintptr(unsafe.Pointer(&check[0])), uintptr(len(check)))
	procSelectObject.Call(dc, old)
	procDeleteObject.Call(pen)
}
