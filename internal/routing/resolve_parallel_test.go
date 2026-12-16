package routing

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func TestResolveOwnEndpointsBoundedParallel(t *testing.T) {
	p1312Base(t)
	const count = 24
	c := vpnCfg(VPNSub{ID: "parallel-resolve", Name: "fixture", Enabled: true})
	nodes := make([]ParsedNode, count)
	for i := range nodes {
		nodes[i] = goodNode(fmt.Sprintf("node-%d", i))
		nodes[i].Proxy["server"] = fmt.Sprintf("parallel-%d.example.com", i)
	}
	if err := saveCache("parallel-resolve", nodes); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(vpnCachePath("parallel-resolve"))
	var active, peak atomic.Int32
	p1318Resolver(t, func(ctx context.Context, host string) ([]string, error) {
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old && !peak.CompareAndSwap(old, n); old = peak.Load() {
		}
		select {
		case <-time.After(25 * time.Millisecond):
			return []string{"192.0.2.1"}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	ips, err := resolvedOwnEndpoints(c)
	if err != nil || len(ips) != 1 {
		t.Fatalf("resolve: %v %v", ips, err)
	}
	if n := peak.Load(); n < 2 || n > 8 {
		t.Fatalf("unexpected concurrency %d", n)
	}
}
