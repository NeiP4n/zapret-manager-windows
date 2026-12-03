package osx

import (
	"strings"
)

// Shared types and pure helpers for the 1.3.6 foreign-VPN detection and
// the panel app picker. The platform halves live in foreign_windows.go /
// foreign_other.go (stubs), per the package's usual split.

// AppProc is one running program: its image path ("" when Windows denies
// it — a service or another user's elevated process) and its pids.
type AppProc struct {
	Path string
	PIDs []int
}

// InstalledApp is one entry of the Uninstall registry keys. Exe is the
// basename derived from DisplayIcon ("" when no exe can be derived — the
// picker shows such entries greyed out instead of hiding them).
type InstalledApp struct {
	Name string
	Exe  string
}

// AdapterInfo is one network adapter without any filtering (the DoH
// package keeps its own filtered view; detection needs the raw list).
type AdapterInfo struct {
	Name string
	Desc string
	Up   bool
}

// ParseDisplayIconExe extracts the exe basename from an Uninstall
// DisplayIcon value: quoted path, an unquoted path with a ",N" icon
// index suffix, or a bare path. Returns "" when no .exe can be derived.
// Environment variables must already be expanded by the caller.
func ParseDisplayIconExe(icon string) string {
	s := strings.TrimSpace(icon)
	if s == "" {
		return ""
	}
	if s[0] == '"' {
		end := strings.Index(s[1:], `"`)
		if end < 0 {
			return ""
		}
		s = s[1 : 1+end]
	} else if i := strings.Index(strings.ToLower(s), ".exe"); i >= 0 {
		s = s[:i+4]
	} else {
		return ""
	}
	if i := max(strings.LastIndex(s, `\`), strings.LastIndex(s, "/")); i >= 0 {
		s = s[i+1:]
	}
	if !strings.HasSuffix(strings.ToLower(s), ".exe") {
		return ""
	}
	return s
}
