package web

import (
	"errors"
	"testing"

	"github.com/zapretmanager/zmwin/internal/routing"
)

func TestTrafficModePreservesZapretPreference(t *testing.T) {
	for _, mode := range []string{routing.TrafficModeVPN, routing.TrafficModeDirect, routing.TrafficModeZapret} {
		for _, enabled := range []bool{false, true} {
			for _, has2 := range []bool{false, true} {
				calls1, calls2 := 0, 0
				set1 := func(on bool) error {
					if !on {
						t.Fatal("traffic mode must not disable Zapret")
					}
					calls1++
					return nil
				}
				set2 := func(on bool) error {
					if !on {
						t.Fatal("traffic mode must not disable Zapret2")
					}
					calls2++
					return nil
				}
				if err := applyTrafficModeZapret(mode, enabled, func() bool { return has2 }, set1, set2); err != nil {
					t.Fatal(err)
				}
				want1, want2 := 0, 0
				if mode == routing.TrafficModeZapret && !enabled {
					if has2 {
						want2 = 1
					} else {
						want1 = 1
					}
				}
				if calls1 != want1 || calls2 != want2 {
					t.Fatalf("mode=%s enabled=%v installed2=%v: calls=(%d,%d), want=(%d,%d)", mode, enabled, has2, calls1, calls2, want1, want2)
				}
			}
		}
	}
}

func TestTrafficModeZapretStartError(t *testing.T) {
	want := errors.New("start failed")
	set := func(bool) error { return want }
	if got := applyTrafficModeZapret(routing.TrafficModeZapret, false, func() bool { return false }, set, set); !errors.Is(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
