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
// A leading "v" is ignored on both sides.
func NewerVersion(a, b string) bool {
	pa, pb := strings.Split(strings.TrimPrefix(a, "v"), "."), strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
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
