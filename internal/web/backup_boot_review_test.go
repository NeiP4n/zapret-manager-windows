package web

import (
	"errors"
	"fmt"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Y01: a real component-specific startup failure must reach the mandatory
// reapply boundary, roll back files/settings and run old-state compensation.
func TestAppearanceY01BootComponentFailures(t *testing.T) {
	for _, tc := range []struct {
		name      string
		compFails bool
	}{
		{"tg", false}, {"byetube", false}, {"byetube", true},
	} {
		t.Run(fmt.Sprintf("%s-compensation-fails-%v", tc.name, tc.compFails), func(t *testing.T) {
			bk, before := reviewRestoreBackup(t)
			oldD, oldT, oldB, oldR := reapplyDoH, reapplyTG, reapplyByeTube, reapplyRouting
			t.Cleanup(func() { reapplyDoH, reapplyTG, reapplyByeTube, reapplyRouting = oldD, oldT, oldB, oldR })
			counts := map[string]int{}
			reapplyDoH = func() error { counts["doh"]++; return nil }
			reapplyRouting = func() error { counts["routing"]++; return nil }
			reapplyTG = func() error {
				counts["tg"]++
				if tc.name == "tg" && (counts["tg"] == 1 || tc.compFails) {
					return injected
				}
				return nil
			}
			reapplyByeTube = func() error {
				counts["byetube"]++
				if tc.name == "byetube" && (counts["byetube"] == 1 || tc.compFails) {
					return injected
				}
				return nil
			}
			j := &app.Job{Name: "appearance-y01-fixture"}
			apply := func() error { return requiredBackupReapply(j) }
			err := bk.RestoreAppearanceChecked(func() (map[string][]byte, error) { return nil, nil }, app.FileOps{}, apply, apply)
			if !errors.Is(err, injected) {
				t.Fatalf("startup error got lost: %v", err)
			}
			if counts["tg"] != 2 || counts["byetube"] != 2 {
				t.Fatalf("both new and old configurations must reapply: %+v", counts)
			}
			if tc.compFails {
				var recovery *app.RecoveryRequiredError
				if !errors.As(err, &recovery) || recovery.RecoveryPath == "" {
					t.Fatalf("failed compensation must require recovery: %v", err)
				}
			} else {
				var recovery *app.RecoveryRequiredError
				if errors.As(err, &recovery) {
					t.Fatalf("compensated startup failure marked recovery required: %v", err)
				}
			}
			assertState(t, before)
			if app.S().Theme != "light" {
				t.Fatalf("theme rollback failed: %s", app.S().Theme)
			}
		})
	}
}
