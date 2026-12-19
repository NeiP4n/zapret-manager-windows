package routing

import "testing"

func TestVPNRuleExpectationRejectsConcurrentActiveOrDisabledEdits(t *testing.T) {
	old := VPNBuckets{VPN: "route.example.test", Direct: "direct.example.test"}
	off := VPNBuckets{Direct: "direct.example.test"}
	want := VPNRuleExpectation{Buckets: old, Off: off}
	if !want.matches(old, off) {
		t.Fatal("identical state refused")
	}
	active := old
	active.Zapret = "new.example.test"
	if want.matches(active, off) {
		t.Fatal("concurrent active edit lost")
	}
	if want.matches(old, VPNBuckets{}) {
		t.Fatal("concurrent disabled edit lost")
	}
	if (VPNRuleExpectation{}).matches(old, off) {
		t.Fatal("empty expected state matched populated rules")
	}
}
