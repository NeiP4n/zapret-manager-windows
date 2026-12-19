package doh

import "testing"

// A saved adapter that is currently absent must keep its Saved entry
// (original DNS) for a later restore, and must never be restored by
// its stale interface index.
func TestRestoreSystemKeepsAbsentAdapter(t *testing.T) {
	c := Config{Saved: []Adapter{{Idx: 9999, Name: "gone", GUID: "{00000000-0000-0000-0000-000000000001}", Static4: "192.0.2.53"}}}
	_ = restoreSystem(&c)
	if len(c.Saved) != 1 {
		t.Fatalf("Saved entry for absent adapter lost: %+v", c.Saved)
	}
}
