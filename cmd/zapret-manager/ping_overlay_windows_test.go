//go:build windows

package main

import (
	"github.com/zapretmanager/zmwin/internal/app"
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
	if idle < 300*time.Millisecond || idle > 500*time.Millisecond {
		t.Fatalf("idle poll=%s, want 300-500ms", idle)
	}
	if active > 150*time.Millisecond || active <= 0 || active >= idle {
		t.Fatalf("active preview poll=%s, idle=%s", active, idle)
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
