//go:build !windows

package osx

// Dev mode never creates icon files for desktop shortcuts or invokes a shell.
func prepareAppShortcutIcon(id string) (string, error) { return id, nil }
func updateAppShortcuts(string) error                  { return nil }
