package web

import (
	"strings"
	"testing"
)

// The expected snapshot is a compare-and-swap token, not a new policy.
// A malformed legacy row must be removable without bypassing validation.
func TestIntegrationProcessLegacyExpectation(t *testing.T) {
	old := map[string]any{"vpn": "foo,bar.exe", "direct": "", "zapret": ""}
	off := map[string]any{"vpn": "", "direct": "", "zapret": ""}
	a := Args{"buckets": map[string]any{"vpn": "safe.exe"}, "off": off, "expected": map[string]any{"buckets": old, "off": off}}
	b, _, err := decodeVPNBuckets(a)
	if err != nil || b.VPN != "safe.exe" {
		t.Fatalf("valid replacement failed: %v", err)
	}
	expected, err := vpnRuleExpectation(a)
	if err != nil || expected.Buckets.VPN != "foo,bar.exe" {
		t.Fatalf("cannot remove legacy rule: %v", err)
	}
	if _, _, err := decodeVPNBuckets(Args{"buckets": old, "off": off}); err == nil || !strings.Contains(err.Error(), "PROCESS-NAME") {
		t.Fatal("malformed rule accepted for new save")
	}
}
