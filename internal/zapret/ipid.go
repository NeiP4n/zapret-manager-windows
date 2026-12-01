package zapret

import (
	"strings"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Fake-packet IP-ID masking (--ip-id=zero) for the YouTube profile — port of the
// router's _yv_ipid_* family (zapret_opt_set ipid:on|off). The router keeps the
// want-state in a flag file: no file — the body is never touched by the sync;
// "on" — every rebuild re-applies the masking; "off" — every rebuild strips it.
// Settings.Ipid mirrors that tri-state ("" = no flag file).

const ipidLine = "--ip-id=zero"

// ipidYT reports whether a profile (one --new-separated segment) is the YouTube
// profile for ipid purposes: it carries the google hostlist and a TCP filter
// (router: H and --filter-tcp= in _yv_ipid_apply's flush).
func ipidYT(seg []string) (yt, tcp bool) {
	for _, l := range seg {
		t := strings.TrimSpace(l)
		if t == "--hostlist="+GoogleList {
			yt = true
		}
		if strings.HasPrefix(t, "--filter-tcp=") {
			tcp = true
		}
	}
	return yt, tcp
}

// ipidApply rewrites the YouTube profile(s) of a body (router: _yv_ipid_apply).
// "on": any --ip-id= variant in the profile is dropped and --ip-id=zero is put
// right after the google hostlist line; "off": --ip-id=zero lines are dropped.
// Other profiles are passed through byte-exact.
func ipidApply(body []string, val string) []string {
	var out []string
	var seg []string
	flush := func() {
		yt, tcp := ipidYT(seg)
		if !yt || !tcp {
			out = append(out, seg...)
			seg = nil
			return
		}
		put := false
		for _, l := range seg {
			t := strings.TrimSpace(l)
			if val == "on" && strings.HasPrefix(t, "--ip-id=") {
				continue
			}
			if val == "off" && t == ipidLine {
				continue
			}
			out = append(out, l)
			if val == "on" && t == "--hostlist="+GoogleList && !put {
				out = append(out, ipidLine)
				put = true
			}
		}
		seg = nil
	}
	for _, l := range body {
		if l == "--new" {
			flush()
			out = append(out, l)
			continue
		}
		seg = append(seg, l)
	}
	flush()
	return out
}

// ipidSync enforces the standing ipid want-state on a rebuilt body (router:
// _yv_ipid_sync from zapret_restart). Unset — the body is left untouched, as on
// the router: several stock Yv strategies carry --ip-id=zero of their own.
func ipidSync(body []string) []string {
	switch app.S().Ipid {
	case "on", "off":
		return ipidApply(body, app.S().Ipid)
	}
	return body
}

// ipidOn reports whether the YouTube profile in the body currently carries the
// masking (router: _yv_ipid_on over _yv_ipid_scan).
func ipidOn(body []string) bool {
	var seg []string
	found := false
	flush := func() {
		yt, tcp := ipidYT(seg)
		if yt && tcp {
			for _, l := range seg {
				if strings.TrimSpace(l) == ipidLine {
					found = true
				}
			}
		}
		seg = nil
	}
	for _, l := range body {
		if l == "--new" {
			flush()
			continue
		}
		seg = append(seg, l)
	}
	flush()
	return found
}
