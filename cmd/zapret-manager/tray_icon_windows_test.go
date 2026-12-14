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
