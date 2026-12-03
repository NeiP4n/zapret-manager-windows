package zapret

import (
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Foreign-VPN ipset exclusion (1.3.6, part B / Р-1 / Р-11): the servers of
// other VPN clients working next to the manager must not receive winws
// fakes. winws cannot exclude by process (its WinDivert filter is ports
// only), so the exclusion is by address: routing's detection snapshot
// owns the content of the manager's file, and BOTH argument builders add
// --ipset-exclude=<file> next to every --ipset= token.

// ForeignExcludePath is the manager-owned exclude file. It lives in the
// manager's state, never inside the zapret core folders: the core may be
// reinstalled, the manager rewrites this file from its snapshot anyway.
func ForeignExcludePath() string { return app.P("state", "foreign-vpn-ipset-exclude.txt") }

// foreignIpsetArg materializes the exclude file (possibly empty) and
// returns the argument. Materialization happens HERE, inside the
// builders, so the file exists before every validation path — checkBody
// at strategy application time calls buildArgs, and missingArgFiles
// would otherwise flag the manager's own argument as a missing file
// (НБ1). The content belongs to routing's snapshot; the builders only
// guarantee existence and never rewrite it.
func foreignIpsetArg() string {
	if !app.Exists(ForeignExcludePath()) {
		_ = app.WriteText(ForeignExcludePath(), "")
	}
	return "--ipset-exclude=" + ForeignExcludePath()
}

// insertIpsetExclude returns fields with arg inserted immediately after
// the first --ipset= field — token-level, not line-level (Р-11): in
// Zapret2 bodies a section separator --new sits INSIDE the line at its
// end, so appending at the line's end would drop the exclusion into the
// NEXT section, where it excludes nothing. Sections without --ipset=
// are returned unchanged.
func insertIpsetExclude(fields []string, arg string) []string {
	for i, f := range fields {
		if strings.HasPrefix(f, "--ipset=") {
			out := make([]string, 0, len(fields)+1)
			out = append(out, fields[:i+1]...)
			out = append(out, arg)
			out = append(out, fields[i+1:]...)
			return out
		}
	}
	return fields
}
