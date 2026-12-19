package hosts

import (
	"strings"
	"testing"
)

// Disabling one block must not remove lines shared with another
// enabled block (blocks overlap).
func TestToggleOffKeepsSharedLines(t *testing.T) {
	needBase(t)
	var a, b, shared string
	for _, id1 := range Order {
		l1, err := blockLines(id1)
		if err != nil {
			continue
		}
		set := map[string]bool{}
		for _, l := range l1 {
			set[norm(l)] = true
		}
		for _, id2 := range Order {
			if id2 == id1 {
				continue
			}
			l2, err := blockLines(id2)
			if err != nil {
				continue
			}
			for _, l := range l2 {
				if k := norm(l); k != "" && !strings.HasPrefix(k, "#") && set[k] {
					a, b, shared = id1, id2, k
				}
			}
		}
	}
	if shared == "" {
		t.Skip("no exactly shared lines between blocks")
	}
	if err := AddBlocks([]string{a, b}); err != nil {
		t.Fatal(err)
	}
	if _, err := Toggle(a); err != nil {
		t.Fatal(err)
	}
	cur := readLines()
	have := map[string]bool{}
	for _, l := range cur {
		have[norm(l)] = true
	}
	if !have[shared] {
		t.Fatalf("shared line removed with block %s: %q", a, shared)
	}
	if !blockEnabled(b, have) {
		t.Fatalf("block %s broken by disabling %s", b, a)
	}
}
