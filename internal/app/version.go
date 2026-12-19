package app

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"time"
)

// ServiceMode is set by the entry point when this process runs as the
// Windows service (see cmd/zapret-manager). Only in this mode may the
// process record the installed version and settle the self-update marker:
// a foreground or debug run is not the installation and must not pose as it.
var ServiceMode bool

// NewerVersion reports a > b for dotted versions ("1.10.0" > "1.9.3").
// A leading "v" is ignored on both sides. A prerelease suffix makes a
// version older than the same version without it: 1.4.0-beta.1 < 1.4.0.
func NewerVersion(a, b string) bool {
	pa, pb := parseVersion(a), parseVersion(b)
	for i := 0; i < len(pa.core) || i < len(pb.core); i++ {
		var x, y int
		if i < len(pa.core) {
			x, _ = strconv.Atoi(pa.core[i])
		}
		if i < len(pb.core) {
			y, _ = strconv.Atoi(pb.core[i])
		}
		if x != y {
			return x > y
		}
	}
	if pa.pre == "" && pb.pre == "" {
		return false
	}
	if pa.pre == "" {
		return true
	}
	if pb.pre == "" {
		return false
	}
	return comparePrerelease(pa.pre, pb.pre) > 0
}

type versionParts struct {
	core []string
	pre  string
}

func parseVersion(v string) versionParts {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	v = strings.SplitN(v, "+", 2)[0]
	if i := strings.IndexByte(v, '-'); i >= 0 {
		return versionParts{core: strings.Split(v[:i], "."), pre: v[i+1:]}
	}
	return versionParts{core: strings.Split(v, ".")}
}

func comparePrerelease(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] == pb[i] {
			continue
		}
		na, ea := strconv.Atoi(pa[i])
		nb, eb := strconv.Atoi(pb[i])
		switch {
		case ea == nil && eb == nil:
			if na < nb {
				return -1
			}
			return 1
		case ea == nil:
			return -1 // numeric identifiers sort before alphanumeric ones
		case eb == nil:
			return 1
		case pa[i] < pb[i]:
			return -1
		default:
			return 1
		}
	}
	if len(pa) == len(pb) {
		return 0
	}
	if len(pa) < len(pb) {
		return -1
	}
	return 1
}

// ---- the installed-version record (state/installed_version.json) ----
//
// The running service writes its own version here at every boot. launch()
// reads it to refuse a silent downgrade: an older exe started by hand must
// not reinstall itself over a newer installed copy (the self-update loop).

type installedVersionRec struct {
	Version string `json:"version"`
	Ts      int64  `json:"ts"`
}

func installedVersionPath() string { return P("state", "installed_version.json") }

// NoteInstalledVersion records the running service's own version.
func NoteInstalledVersion() {
	_ = NewKV("installed_version").Save(installedVersionRec{Version: Version, Ts: time.Now().Unix()})
}

// ReadInstalledVersion returns the version recorded by the service. The
// second result is false when there is no trustworthy record: the file is
// absent (first run after the fix ships — the caller falls back to the
// legacy behaviour) or corrupt (logged; the service rewrites the record at
// its next boot, so the state self-heals).
func ReadInstalledVersion() (string, bool) {
	p := installedVersionPath()
	if !Exists(p) {
		return "", false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		Logf("installed_version: чтение: %v", err)
		return "", false
	}
	var rec installedVersionRec
	if err := json.Unmarshal(b, &rec); err != nil || rec.Version == "" {
		Logf("installed_version: запись повреждена — игнорируем")
		return "", false
	}
	return rec.Version, true
}
