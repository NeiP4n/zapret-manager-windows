package zapret

import (
	"errors"
	"os"
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Traffic-mode scope (1.3.17, the user's second report): in the
// «Только VPN» and «Напрямую» traffic modes the default route is NOT
// Zapret, so a manually started engine must not chew the whole
// traffic with the full strategy — it may process only the explicit
// «Через Zapret» bucket. routing owns the mode and the bucket, so it
// maintains the two scope files below (routing's scope.go); the
// builders here only read them:
//
//   - no scope files: no scope — the full strategy (mode «Только
//     Zapret», or the mode was never chosen);
//   - scope files present: the strategy shrinks to the bucket —
//     sections are kept only when they select by hostlist/ipset, and
//     their lists are replaced by the scope files;
//   - scope files present but both empty: the bucket is empty, the
//     engine has nothing lawful to do — starting it is refused with
//     errScopeEmpty instead of silently taking all traffic.

// ScopeHostlistPath is the scope file with the bucket's domains.
func ScopeHostlistPath() string { return app.P("state", "zapret-scope-hostlist.txt") }

// ScopeIpsetPath is the scope file with the bucket's IPs/CIDRs.
func ScopeIpsetPath() string { return app.P("state", "zapret-scope-ipset.txt") }

// VPNHostlistExcludePath is the state file routing fills with the
// «Через VPN» bucket's domains (1.3.18). Unscoped builds insert it
// as a --hostlist-exclude into every section: the bucket outranks
// Zapret, so in the «Только Zapret» mode the full strategy must not
// desync destinations mihomo sends into the tunnel. Scoped builds
// never read it — the scope subtraction already removed the bucket
// from the scope lists themselves.
func VPNHostlistExcludePath() string { return app.P("state", "zapret-vpn-hostlist-exclude.txt") }

// errScopeEmpty refuses an engine start in a scoped mode with an
// empty «Через Zapret» bucket.
var errScopeEmpty = errors.New("сейчас выбран режим трафика, где основной трафик идёт не через Zapret, поэтому Zapret может работать только по списку «Через Zapret» — а он пуст. Добавьте сайты в список «Через Zapret» на странице VPN или переключите режим трафика на «Только Zapret»")

// errScopeNoSections refuses a scoped start when the chosen strategy
// has no list-based section to shrink to the bucket.
var errScopeNoSections = errors.New("в выбранной стратегии нет секций со списком сайтов — в этом режиме трафика Zapret может работать только по списку «Через Zapret», а эта стратегия так не умеет")

// scopeState reports whether routing maintains a scope and whether
// its hostlist / ipset parts carry at least one entry.
func scopeState() (scoped, hostlist, ipset bool) {
	hb, herr := os.ReadFile(ScopeHostlistPath())
	ib, ierr := os.ReadFile(ScopeIpsetPath())
	if herr != nil && ierr != nil {
		return false, false, false
	}
	return true, herr == nil && hasEntry(string(hb)), ierr == nil && hasEntry(string(ib))
}

func hasEntry(content string) bool {
	for _, l := range strings.Split(content, "\n") {
		if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") {
			return true
		}
	}
	return false
}

// checkScope is the SetEnabled gate: in a scoped mode with an empty
// bucket the start is refused BEFORE the enabled flag flips, so the
// panel toggle stays honest.
func checkScope() error {
	scoped, hl, ip := scopeState()
	if scoped && !hl && !ip {
		return errScopeEmpty
	}
	return nil
}

// applyScope rewrites the body token stream for a scoped traffic
// mode; unscoped, the stream passes through untouched.
func applyScope(bodyArgs *[]string) error {
	scoped, hl, ip := scopeState()
	if !scoped {
		return nil
	}
	if !hl && !ip {
		return errScopeEmpty
	}
	hlPath, ipPath := "", ""
	if hl {
		hlPath = ScopeHostlistPath()
	}
	if ip {
		ipPath = ScopeIpsetPath()
	}
	out := scopeSections(*bodyArgs, hlPath, ipPath)
	if len(out) == 0 {
		return errScopeNoSections
	}
	*bodyArgs = out
	return nil
}

// scopeSections filters a whole strategy token stream down to the
// sections the bucket can lawfully drive: a section survives only
// when the scope replaces its --hostlist (bucket domains) and/or its
// --ipset (bucket addresses); a section carrying the scope ipset but
// selected by hostlist gains the ipset next to the replaced hostlist,
// so domain and address entries of the bucket both apply. Catch-all
// sections (no list of their own) are dropped — they are exactly the
// «весь трафик» the mode forbids.
func scopeSections(fields []string, hostlistPath, ipsetPath string) []string {
	var out []string
	var sec []string
	flush := func() {
		if len(sec) == 0 {
			return
		}
		hlAt, ipAt := -1, -1
		for i, f := range sec {
			if hlAt < 0 && strings.HasPrefix(f, "--hostlist=") {
				hlAt = i
			}
			if ipAt < 0 && strings.HasPrefix(f, "--ipset=") {
				ipAt = i
			}
		}
		keep := false
		var nsec []string
		for i, f := range sec {
			switch {
			case i == hlAt && hostlistPath != "":
				nsec = append(nsec, "--hostlist="+hostlistPath)
				keep = true
			case i == hlAt:
				// no domains in the bucket: the section's own list must
				// not leak into a scoped run — the token is stripped
			case i == ipAt && ipsetPath != "":
				nsec = append(nsec, "--ipset="+ipsetPath)
				keep = true
			case i == ipAt:
				// same for addresses
			default:
				nsec = append(nsec, f)
			}
		}
		if ipsetPath != "" && ipAt < 0 && keep {
			// hostlist-kept section: the bucket's addresses join it
			// right after the replaced hostlist
			for j, f := range nsec {
				if strings.HasPrefix(f, "--hostlist=") {
					nsec = append(nsec[:j+1], append([]string{"--ipset=" + ipsetPath}, nsec[j+1:]...)...)
					break
				}
			}
		}
		if !keep {
			return
		}
		if len(out) > 0 {
			out = append(out, "--new")
		}
		out = append(out, nsec...)
	}
	for _, f := range fields {
		if f == "--new" {
			flush()
			sec = nil
			continue
		}
		sec = append(sec, f)
	}
	flush()
	return out
}
