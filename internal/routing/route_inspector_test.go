package routing

import "testing"

func TestExplainRouteConfigShowsWinningAndShadowedBuckets(t *testing.T) {
	c := Config{}
	c.VPN.Buckets = VPNBuckets{VPN: "example.test", Direct: "news.example.test"}
	current := explainRouteConfig(c, ForeignSnapshot{}, "news.example.test", "")
	if current.Winner != "vpn" || current.Route != "BLOCK" || len(current.Matches) != 2 {
		t.Fatalf("want VPN priority and two matching lists: %+v", current)
	}
	draft := c
	draft.VPN.BucketsOff.VPN = "example.test"
	preview := explainRouteConfig(draft, ForeignSnapshot{}, "news.example.test", "")
	if preview.Winner != "direct" || preview.Route != "напрямую" || len(preview.Matches) != 1 {
		t.Fatalf("disabled VPN rule must not win: %+v", preview)
	}
	if c.VPN.BucketsOff.VPN != "" {
		t.Fatal("draft changed current configuration")
	}
}
