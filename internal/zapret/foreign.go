package zapret

import (
	"fmt"
	"os"
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Tunnel exclusion for winws (1.3.6 part B / Р-1 / Р-11, widened in
// 1.3.17): the traffic of the manager's own tunnels and of other VPN
// clients working next to the manager must not receive winws fakes.
// winws cannot exclude by process or by interface (its WinDivert
// filter is ports only), so the exclusion is by address: routing owns
// the content of the manager's file (foreign endpoints + the
// manager's own node endpoints + the fake-ip pool — see routing's
// exclude.go), and BOTH argument builders add --ipset-exclude=<file>
// to every strategy section.

// ForeignExcludePath is the manager-owned exclude file. It lives in
// the manager's state, never inside the zapret core folders: the core
// may be reinstalled, the manager rewrites this file from its state
// anyway. (The name predates 1.3.17, when the file carried only the
// foreign endpoints.)
func ForeignExcludePath() string { return app.P("state", "foreign-vpn-ipset-exclude.txt") }

// A failed read/write must not silently become an empty exclusion.
func foreignIpsetArg() (string, error) {
	path := ForeignExcludePath()
	if _, err := os.ReadFile(path); err != nil {
		if !os.IsNotExist(err) {
			return "", fmt.Errorf("не удалось прочитать исключения Zapret: %w", err)
		}
		mode, err := persistedTrafficMode()
		if err != nil {
			return "", err
		}
		if mode != "" {
			return "", errScopeInvalid
		}
		// A standalone preview may omit an unpublished exclusion.
		// Never create a policy file from a builder/validator.
		if appliedPolicy.Load() != nil {
			return "", errScopeInvalid
		}
		return "", nil
	}
	return "--ipset-exclude=" + path, nil
}

// insertExcludeEverywhere returns fields with arg inserted exactly
// once into every section: immediately after the section's first
// --ipset= field when it has one, otherwise right after the section's
// first field. Sections are delimited by --new tokens (which may sit
// inside a line in Zapret2 bodies, Р-11); a section that already
// already carries the exact manager argument is left alone.
//
// Until 1.3.17 the insertion (insertIpsetExclude) served only
// sections WITH --ipset= — and the winws1 contour's Flowseal sections
// carry no --ipset at all, so in that contour the exclusion silently
// did nothing while winws desynced the manager's own tunnel.
func insertExcludeEverywhere(fields []string, arg string) []string {
	var out []string
	var sec []string
	flush := func() {
		if len(sec) == 0 {
			return
		}
		hasExclude, ipsetAt := false, -1
		for i, f := range sec {
			if f == arg {
				hasExclude = true
			}
			if ipsetAt < 0 && strings.HasPrefix(f, "--ipset=") {
				ipsetAt = i
			}
		}
		switch {
		case hasExclude:
			out = append(out, sec...)
		case ipsetAt >= 0:
			out = append(out, sec[:ipsetAt+1]...)
			out = append(out, arg)
			out = append(out, sec[ipsetAt+1:]...)
		default:
			out = append(out, sec[0], arg)
			out = append(out, sec[1:]...)
		}
		sec = nil
	}
	for _, f := range fields {
		if f == "--new" {
			flush()
			out = append(out, f)
			continue
		}
		sec = append(sec, f)
	}
	flush()
	return out
}

// The protected domain file is optional only when absent, not
// unreadable. Keep author exclusions and append the manager's own.
func vpnHostlistExcludeArg() (string, bool, error) {
	if err := checkBuildPolicy(); err != nil {
		return "", false, err
	}
	b, err := os.ReadFile(VPNHostlistExcludePath())
	if os.IsNotExist(err) {
		if p := appliedPolicy.Load(); p != nil && p.HostExclude != "" {
			return "", false, errScopeInvalid
		}
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("не удалось прочитать исключения доменов Zapret: %w", err)
	}
	if !hasEntry(string(b)) {
		return "", false, nil
	}
	return "--hostlist-exclude=" + VPNHostlistExcludePath(), true, nil
}

func insertHostlistExcludeEverywhere(fields []string, arg string) []string {
	var out []string
	var sec []string
	flush := func() {
		if len(sec) == 0 {
			return
		}
		hasArg, hlAt := false, -1
		for i, f := range sec {
			if f == arg {
				hasArg = true
			}
			if hlAt < 0 && strings.HasPrefix(f, "--hostlist=") {
				hlAt = i
			}
		}
		switch {
		case hasArg:
			out = append(out, sec...)
		case hlAt >= 0:
			out = append(out, sec[:hlAt+1]...)
			out = append(out, arg)
			out = append(out, sec[hlAt+1:]...)
		default:
			out = append(out, sec[0], arg)
			out = append(out, sec[1:]...)
		}
		sec = nil
	}
	for _, f := range fields {
		if f == "--new" {
			flush()
			out = append(out, f)
			continue
		}
		sec = append(sec, f)
	}
	flush()
	return out
}
