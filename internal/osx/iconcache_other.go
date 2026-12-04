//go:build !windows

package osx

// Dev-mode stand-ins for the icon-cache refresh (1.3.16): the shell
// icon cache is a Windows-only concept.

func NotifyIconRefresh(exePath string) {}

func RefreshIconCacheOnce(exePath, version string) bool { return false }
