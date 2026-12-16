package zapret

import (
	"github.com/zapretmanager/zmwin/internal/app"
	"testing"
)

func TestRoutingPolicyMatchesOnlyVerifiedPublication(t *testing.T) {
	p := RoutingPolicyFiles{IPExclude: "192.0.2.1\n"}
	publishTestPolicy(t, p)
	if !RoutingPolicyMatches(p) {
		t.Fatal("unchanged policy should not stop running processes")
	}
	other := p
	other.IPExclude = "192.0.2.2\n"
	if RoutingPolicyMatches(other) {
		t.Fatal("changed policy accepted")
	}
	if err := app.WriteText(ForeignExcludePath(), "truncated"); err != nil {
		t.Fatal(err)
	}
	if RoutingPolicyMatches(p) {
		t.Fatal("corrupted policy accepted")
	}
}
