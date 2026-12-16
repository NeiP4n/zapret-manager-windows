package zapret

import (
	"errors"
	"os"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
)

func TestRestartDirectModeRequiresConfirmedStop(t *testing.T) {
	if !app.Dev || os.Getenv("ZM_BASE") == "" {
		t.Skip("isolated dev mode required")
	}
	oldSettings := app.S()
	oldStop := stopRestartProcess
	t.Cleanup(func() {
		stopRestartProcess = oldStop
		app.Update(func(s *app.Settings) { *s = oldSettings })
	})
	app.Update(func(s *app.Settings) {
		s.DirectAll = true
		s.ZapretEnabled = true
		s.Zapret2Enabled = true
		s.Expert = true
	})
	failure := errors.New("injected unconfirmed process stop")
	for _, tc := range []struct {
		name    string
		restart func() error
	}{
		{ProcName, Restart}, {Proc2Name, Restart2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			stopRestartProcess = func(name string) error {
				calls++
				if name != tc.name {
					t.Fatalf("stopped wrong engine: %s", name)
				}
				return failure
			}
			if err := tc.restart(); !errors.Is(err, failure) || calls != 1 {
				t.Fatalf("err=%v calls=%d", err, calls)
			}
			stopRestartProcess = func(name string) error {
				calls++
				if name != tc.name {
					t.Fatalf("stopped wrong engine: %s", name)
				}
				return nil
			}
			if err := tc.restart(); err != nil || calls != 2 {
				t.Fatalf("err=%v calls=%d", err, calls)
			}
		})
	}
}
