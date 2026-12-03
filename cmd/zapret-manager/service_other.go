//go:build !windows

package main

import "github.com/zapretmanager/zmwin/internal/app"

func isService() bool { return false }

// runService on non-Windows (dev mode) just runs in the foreground; in dev
// this process is the only "service" there is, so it takes service mode.
func runService() {
	app.ServiceMode = true
	_ = runForeground()
}
