package routing

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sort"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

// Test seam: a failed optional bucket preflight must happen before the
// desired config is written or the existing packet gate is changed.
var bucketDNSPrecheck = preflightBucketDNS

func runningBucketEngines(previous Config) bool {
	st := app.S()
	if st.DirectAll || !EngineRunning() {
		return false
	}
	// A paused or disabled filter is healthy only if it is actually stopped.
	paused := pausedZapretScope(previous)
	return osx.ProcRunning(zapret.ProcName) == (st.ZapretEnabled && !paused) &&
		osx.ProcRunning(zapret.Proc2Name) == (st.Zapret2Enabled && !paused)
}

func observeForeignForBucketPreflight() ForeignSnapshot {
	// Observe only; a rejected edit must not persist even the display snapshot.
	foreignMu.Lock()
	defer foreignMu.Unlock()
	return detectForeign()
}

func samePublishedBucketTransport(previous, next, applied []string, seen, want ForeignSnapshot) bool {
	return slices.Equal(previous, next) && slices.Equal(previous, applied) && foreignMaterialEqual(seen, want)
}

func sortedBucketEndpoints(c Config) []string {
	nodes := ownNodeEndpoints(c)
	sort.Strings(nodes)
	return nodes
}

// Called with routingApplyMu. Preserving an old healthy runtime is allowed
// only by rejecting this edit before save, never by applying an unchecked
// new policy or continuing on an unrelated/unverified publication.
func preflightBucketDNS(ctx context.Context, previous, proposed Config) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if previous.mode() != "generated" || proposed.mode() != "generated" || !recentBucketPublication(foreignAppliedAt, time.Now()) || !runningBucketEngines(previous) || !zapret.RoutingPolicyHealthy() {
		return nil
	}
	prevNodes, nextNodes := sortedBucketEndpoints(previous), sortedBucketEndpoints(proposed)
	if len(prevNodes) == 0 || !slices.Equal(prevNodes, nextNodes) || !slices.Equal(prevNodes, foreignAppliedNodes) {
		return nil
	}
	snap := observeForeignForBucketPreflight()
	if !samePublishedBucketTransport(prevNodes, nextNodes, foreignAppliedNodes, snap, foreignApplied) {
		return nil
	}
	previous.Foreign = &snap
	previous.OwnEndpoints = foreignAppliedIPs
	domains, ips := zapretScopeContent(previous)
	expected := zapret.RoutingPolicyFiles{
		Scoped:      previous.TrafficMode == TrafficModeVPN,
		HostExclude: bucketHostExcludeContent(previous),
		IPExclude:   tunnelPolicyContent(previous, snap, foreignAppliedIPs),
	}
	if expected.Scoped {
		expected.ScopeHost = joinScopeLines(domains)
		expected.ScopeIP = joinScopeLines(ips)
	}
	if !zapret.RoutingPolicyMatches(expected) {
		return nil
	}
	cfg, err := Generate(previous)
	if err != nil {
		return nil
	}
	jsonBytes, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil || sha256.Sum256(jsonBytes) != launchedConfig {
		return nil
	}
	onDisk, err := os.ReadFile(genConf())
	if err != nil || sha256.Sum256(onDisk) != launchedConfig {
		return nil
	}

	return bucketDNSFailureBeforeSave(ctx, func() error {
		_, err := resolvedOwnEndpoints(proposed, ctx)
		return err
	}, func() bool {
		// Re-observe after the potentially slow DNS read. A new endpoint
		// set, stopped engine, or changed policy takes the existing
		// fail-closed reconciliation path instead of reusing proof.
		if !recentBucketPublication(foreignAppliedAt, time.Now()) || !runningBucketEngines(previous) || !zapret.RoutingPolicyMatches(expected) {
			return false
		}
		onDisk, err := os.ReadFile(genConf())
		return err == nil && sha256.Sum256(onDisk) == launchedConfig &&
			samePublishedBucketTransport(sortedBucketEndpoints(previous), sortedBucketEndpoints(proposed), foreignAppliedNodes, observeForeignForBucketPreflight(), foreignApplied)
	})
}

func recentBucketPublication(at, now time.Time) bool {
	age := now.Sub(at)
	return !at.IsZero() && age >= 0 && age <= 2*resolveCacheTTL
}

func bucketDNSFailureBeforeSave(ctx context.Context, lookup func() error, unchanged func() bool) error {
	err := lookup()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil || !unchanged() {
		return nil
	}
	return errors.New("DNS не подтвердил адреса VPN-узлов. Изменение маршрутов не сохранено; прежние защищённые маршруты продолжают работать.")
}
