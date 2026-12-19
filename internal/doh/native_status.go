package doh

import (
	"net"
	"strings"
)

// nativeDNSStatus describes only the observed adapter resolver settings.
// Matching addresses neither prove encryption nor verify DNS reachability.
func nativeDNSStatus(configured []string, observed []Adapter, skip, readFailed, direct bool) string {
	if direct {
		return "suspended"
	}
	want := make(map[string]bool, len(configured))
	for _, text := range configured {
		if ip := net.ParseIP(strings.TrimSpace(text)); ip != nil {
			want[ip.String()] = true
		}
	}
	if len(want) == 0 {
		return "unapplied"
	}
	if skip {
		return "unverified"
	}
	if readFailed {
		return "unavailable"
	}
	if len(observed) == 0 {
		return "no_adapters"
	}
	for _, a := range observed {
		got := map[string]bool{}
		for _, text := range strings.Split(a.Current, ",") {
			text = strings.TrimSpace(text)
			if text == "" {
				continue
			}
			ip := net.ParseIP(text)
			if ip == nil || !want[ip.String()] {
				return "different"
			}
			got[ip.String()] = true
		}
		if len(got) != len(want) {
			return "different"
		}
	}
	return "matches"
}
