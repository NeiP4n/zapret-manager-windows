package core

import (
	"context"
	"net"
	"strconv"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/byetube"
	"github.com/zapretmanager/zmwin/internal/doh"
)

// Fetch-path wiring (1.3.16): app is the base layer and cannot import
// doh/byetube (they import app), so the assembly layer hands the
// fallback-path providers down at process start. Every entry point
// imports core, so no launch mode misses the wiring; contexts that
// never import core (unit tests) see a zero app.Paths — direct path
// only — and stub the fields they exercise.
func init() {
	app.Paths = app.PathDeps{
		LookupIPs: lookupIPsViaDoH,
		SOCKSAddr: localByeDPISOCKSAddr,
		DialSOCKS: byetube.DialSOCKS5,
	}
}

// lookupIPsViaDoH resolves a host through encrypted DNS (the doh
// package's machinery), bypassing a poisoned or hijacked system
// resolver. Best effort: nil on any failure.
func lookupIPsViaDoH(ctx context.Context, host string) []string {
	if net.ParseIP(host) != nil {
		return nil
	}
	cctx, cancel := context.WithTimeout(ctx, app.DoHLookupTimeout)
	defer cancel()
	ips, err := doh.Query(cctx, app.DoHProviderURL, host, app.DoHBootstrapIPs)
	if err != nil {
		return nil
	}
	return ips
}

// localByeDPISOCKSAddr is the local ByeDPI (ciadpi) SOCKS5 address
// when ByeTube is up, "" when it is not.
func localByeDPISOCKSAddr() string {
	st := byetube.Status()
	if st.Running && st.Config.Port > 0 {
		return "127.0.0.1:" + strconv.Itoa(st.Config.Port)
	}
	return ""
}
