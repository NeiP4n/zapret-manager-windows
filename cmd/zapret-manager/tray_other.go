//go:build !windows

package main

// No tray outside Windows (dev builds): the commands exist but do
// nothing.
func runTray() int { return 0 }

func startHostTray() {}
