//go:build windows

package main

import (
	"github.com/zapretmanager/zmwin/internal/app"
	"golang.org/x/sys/windows"
	"runtime"
	"testing"
	"time"
	"unsafe"
)

func TestPingMonitorPosition(t *testing.T) {
	cases := []struct {
		name                              string
		bounds                            trayRect
		width, height, x, y, wantX, wantY int
	}{
		{"primary", trayRect{Right: 1920, Bottom: 1080}, 200, 40, 1000, 1000, 1720, 1040},
		{"left monitor", trayRect{Left: -2560, Top: 0, Right: 0, Bottom: 1440}, 200, 40, 500, 500, -1380, 700},
		{"upper monitor", trayRect{Left: 0, Top: -1200, Right: 1920, Bottom: 0}, 200, 40, 0, 1000, 0, -40},
		{"oversized window", trayRect{Left: -100, Top: -100, Right: 0, Bottom: 0}, 200, 200, 1000, 1000, -100, -100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			x, y := pingMonitorPosition(tc.bounds, tc.width, tc.height, tc.x, tc.y)
			if x != tc.wantX || y != tc.wantY {
				t.Fatalf("got (%d,%d), want (%d,%d)", x, y, tc.wantX, tc.wantY)
			}
		})
	}
}

func TestOverlayUsesMonitorWorkArea(t *testing.T) {
	monitor, got := overlayMonitor("primary")
	if monitor == 0 {
		t.Skip("primary monitor unavailable")
	}
	info := overlayMonitorInfo{}
	info.Size = uint32(unsafe.Sizeof(info))
	ok, _, _ := overlayGetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		t.Skip("monitor information unavailable")
	}
	if info.Work == info.Monitor {
		t.Skip("no reserved work area on this display")
	}
	if got != info.Work {
		t.Fatalf("overlay bounds %+v, want work area %+v", got, info.Work)
	}
}

func TestOverlayWorkAreaFixture(t *testing.T) {
	info := overlayMonitorInfo{Monitor: trayRect{Left: -1920, Top: 0, Right: 0, Bottom: 1080}, Work: trayRect{Left: -1920, Top: 28, Right: 0, Bottom: 1044}}
	got := overlayUsableBounds(info)
	x, y := pingMonitorPosition(got, 200, 40, 1000, 1000)
	if x != -200 || y != 1004 {
		t.Fatalf("position=(%d,%d), want (-200,1004)", x, y)
	}
	info.Work = trayRect{}
	if got := overlayUsableBounds(info); got != info.Monitor {
		t.Fatalf("invalid work area fallback=%+v", got)
	}
}

func TestOverlayIdlePositionPollingBudget(t *testing.T) {
	idle, active := overlayPositionInterval(false), overlayPositionInterval(true)
	if idle < 40*time.Millisecond || idle > 80*time.Millisecond {
		t.Errorf("idle poll=%s, want 40-80ms when overlay is visible", idle)
	}
	if active < 16*time.Millisecond || active > 40*time.Millisecond || active >= idle {
		t.Errorf("active preview poll=%s, idle=%s", active, idle)
	}
}
func TestOverlayPeerCacheLimitsScans(t *testing.T) {
	var c overlayPeerCache
	now := time.Unix(100, 0)
	calls := 0
	scan := func(path string) string {
		calls++
		if path == "game.exe" {
			return "192.0.2.1"
		}
		return ""
	}
	if got := c.lookup(now, "", scan); got != "" || calls != 0 {
		t.Fatalf("empty focus got=%q calls=%d", got, calls)
	}
	for i := 0; i < 8; i++ {
		if got := c.lookup(now.Add(time.Duration(i)*500*time.Millisecond), "game.exe", scan); got != "192.0.2.1" {
			t.Fatal(got)
		}
	}
	if calls != 1 {
		t.Fatalf("eight probes performed %d socket scans", calls)
	}
	if got := c.lookup(now.Add(4*time.Second), "game.exe", scan); got != "192.0.2.1" || calls != 2 {
		t.Fatalf("refresh got=%q calls=%d", got, calls)
	}
	if got := c.lookup(now.Add(4100*time.Millisecond), "other.exe", scan); got != "" || calls != 3 {
		t.Fatalf("changed focus got=%q calls=%d", got, calls)
	}
}

func TestOverlayClosedWindowRejectsLateUpdate(t *testing.T) {
	var p pingWindow
	calls := 0
	post := func() { calls++ }
	p.queueUpdate(app.PingOverlay{Enabled: true}, "first", "", post)
	if calls != 1 || p.pendingText != "first" {
		t.Fatalf("initial update calls=%d text=%q", calls, p.pendingText)
	}
	p.closed = true
	p.queueUpdate(app.PingOverlay{}, "late", "", post)
	if calls != 1 || p.pendingText != "first" {
		t.Fatalf("closed window accepted late update: calls=%d text=%q", calls, p.pendingText)
	}
}

func TestOverlayNativeWindowMovesWithinFrame(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, err := windows.UTF16PtrFromString("STATIC")
	if err != nil {
		t.Fatal(err)
	}
	hinst, _, _ := procGetModuleHandle.Call(0)
	hwnd, _, winErr := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(class)), 0, 0x80000000, 20, 20, 160, 36, 0, 0, hinst, 0)
	if hwnd == 0 {
		t.Fatalf("test window unavailable: %v", winErr)
	}
	defer procDestroyWindow.Call(hwnd)
	p := &pingWindow{x: 20, y: 20, toX: 20, toY: 20, visible: true}
	p.move(hwnd, 320, 120)
	p.moveStart = time.Now().Add(-16 * time.Millisecond)
	p.animate(hwnd)
	rect := user32.NewProc("GetWindowRect")
	var r trayRect
	if ok, _, e := rect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		t.Fatal(e)
	}
	if r.Left < 100 || r.Left >= 320 || r.Top <= 20 || r.Right-r.Left != 160 {
		t.Fatalf("first native frame: %+v", r)
	}
	first := r.Left
	p.move(hwnd, 20, 20)
	p.moveStart = time.Now().Add(-16 * time.Millisecond)
	p.animate(hwnd)
	rect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	if r.Left <= 20 || r.Left >= first {
		t.Fatalf("reversed frame: %+v, previous %d", r, first)
	}
	p.moveStart = time.Now().Add(-pingMoveDuration)
	p.animate(hwnd)
	rect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	if r.Left != 20 || r.Top != 20 || !p.moveStart.IsZero() {
		t.Fatalf("final window bounds %+v or running timer", r)
	}
}

func BenchmarkOverlayPositionFrames(b *testing.B) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, err := windows.UTF16PtrFromString("STATIC")
	if err != nil {
		b.Fatal(err)
	}
	hinst, _, _ := procGetModuleHandle.Call(0)
	hwnd, _, winErr := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(class)), 0, 0x80000000, 20, 20, 160, 36, 0, 0, hinst, 0)
	if hwnd == 0 {
		b.Fatalf("test window unavailable: %v", winErr)
	}
	defer procDestroyWindow.Call(hwnd)
	p := &pingWindow{x: 20, y: 20, toX: 20, toY: 20, visible: true}
	defer p.stopMove(hwnd)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p.move(hwnd, 20+(i%251), 20+(i%173))
		p.moveStart = time.Now().Add(-16 * time.Millisecond)
		p.animate(hwnd)
	}
	b.StopTimer()
}
