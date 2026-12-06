package zapret

import (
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

// foreignIpsetArg materializes the exclude file (possibly empty) and
// returns the argument. Materialization happens HERE, inside the
// builders, so the file exists before every validation path — checkBody
// at strategy application time calls buildArgs, and missingArgFiles
// would otherwise flag the manager's own argument as a missing file
// (НБ1). The content belongs to routing; the builders only guarantee
// existence and never rewrite it.
func foreignIpsetArg() string {
	if !app.Exists(ForeignExcludePath()) {
		_ = app.WriteText(ForeignExcludePath(), "")
	}
	return "--ipset-exclude=" + ForeignExcludePath()
}

// insertExcludeEverywhere returns fields with arg inserted exactly
// once into every section: immediately after the section's first
// --ipset= field when it has one, otherwise right after the section's
// first field. Sections are delimited by --new tokens (which may sit
// inside a line in Zapret2 bodies, Р-11); a section that already
// carries an --ipset-exclude= is left alone.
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
			if strings.HasPrefix(f, "--ipset-exclude=") {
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

// vpnHostlistExcludeArg returns the --hostlist-exclude argument for
// the «Через VPN» bucket's domains when routing maintains a
// non-empty file (1.3.18). Unlike foreignIpsetArg it does NOT
// materialize the file: absence is meaningful — no live VPN group
// or no domains in the bucket, nothing to exclude.
func vpnHostlistExcludeArg() (string, bool) {
	if !hasEntry(app.ReadText(VPNHostlistExcludePath())) {
		return "", false
	}
	return "--hostlist-exclude=" + VPNHostlistExcludePath(), true
}

// insertHostlistExcludeEverywhere returns fields with arg inserted
// into every section: right after the section's first --hostlist=
// field when it has one, otherwise right after the section's first
// field. A section already carrying this arg is left alone, and so
// is a section with its own --hostlist-exclude (a strategy's own
// list, or the user's exclude list from a <HOSTLIST> placeholder):
// nfqws list options are not guaranteed to merge when repeated,
// and the strategy author's exclusions win over the manager's
// addition — a recorded limitation: the VPN bucket's domains are
// not appended to such sections.
func insertHostlistExcludeEverywhere(fields []string, arg string) []string {
	var out []string
	var sec []string
	flush := func() {
		if len(sec) == 0 {
			return
		}
		hasArg, hlAt := false, -1
		for i, f := range sec {
			if f == arg || strings.HasPrefix(f, "--hostlist-exclude") {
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
