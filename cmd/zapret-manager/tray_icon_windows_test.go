package main

import "testing"

// Native smoke without registering an icon or changing user settings.
func TestEmbeddedTrayIconLoads(t *testing.T) {
	h := trayHIcon()
	if h == 0 {
		t.Fatal("CreateIconFromResourceEx could not load embedded tray.ico")
	}
	procDestroyIcon.Call(h)
}

func TestTrayTaskbarForRegisteredIconMonitor(t *testing.T) {
	monitorOf := func(hwnd uintptr) uintptr { return map[uintptr]uintptr{10: 100, 20: 200, 30: 300}[hwnd] }
	secondary := func(after uintptr) uintptr { return map[uintptr]uintptr{0: 20, 20: 30}[after] }
	for _, tc := range []struct {
		name          string
		monitor, want uintptr
	}{
		{"primary", 100, 10}, {"secondary", 200, 20}, {"third", 300, 30}, {"missing", 400, 10}, {"unregistered", 0, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := trayTaskbarForMonitor(10, tc.monitor, monitorOf, secondary); got != tc.want {
				t.Fatalf("selected taskbar %d, want %d", got, tc.want)
			}
		})
	}
}
