package web

import (
	"os"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// Package 1.3.4: the self-update result marker. The old flow verified
// nothing — SelfUpdate returned success once the restart helper started,
// and a service that never actually restarted kept offering the update.

func TestNewerVersionDelegates(t *testing.T) {
	if !newerVersion("1.10.0", "1.9.3") || newerVersion("v1.3.4", "1.3.4") {
		t.Fatal("newerVersion больше не совпадает с app.NewerVersion")
	}
}

func TestUpdateMarkerLifecycle(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет маркер в app.Base")
	}
	app.EnsureDirs()
	oldVersion := app.Version
	oldCache := selfCache
	t.Cleanup(func() {
		app.Version = oldVersion
		selfCache = oldCache
		clearUpdateMarker()
	})
	clearUpdateMarker()

	// Applied: the new process comes up on the target version — the marker
	// is cleared and the panel shows nothing.
	app.Version = "9.9.9"
	markUpdatePending("9.9.9")
	CheckUpdateMarker()
	if _, ok := loadUpdateMarker(); ok {
		t.Fatal("маркер применившегося обновления не очищен")
	}
	if got := updateFailedTarget(); got != "" {
		t.Fatalf("updateFailedTarget = %q, want \"\"", got)
	}

	// Failed: the process comes back on the old version — the marker stays
	// failed, and re-checking must not flip it into applied.
	app.Version = "1.0.0"
	markUpdatePending("9.9.9")
	CheckUpdateMarker()
	if got := updateFailedTarget(); got != "9.9.9" {
		t.Fatalf("updateFailedTarget = %q, want \"9.9.9\"", got)
	}
	CheckUpdateMarker()
	if got := updateFailedTarget(); got != "9.9.9" {
		t.Fatalf("после повторной проверки updateFailedTarget = %q, want \"9.9.9\"", got)
	}

	// SelfCheck surfaces the failure (cache pre-warmed: no network here).
	selfCache = SelfInfo{Checked: time.Now().Unix()}
	if got := SelfCheck(false).Failed; got != "9.9.9" {
		t.Fatalf("SelfCheck().Failed = %q, want \"9.9.9\"", got)
	}

	// Reset path: the running version catches up with the target (e.g. a
	// manual file upgrade finished the job) — the marker clears on read.
	app.Version = "9.9.9"
	if got := updateFailedTarget(); got != "" {
		t.Fatalf("updateFailedTarget после догонки = %q, want \"\"", got)
	}
	if _, ok := loadUpdateMarker(); ok {
		t.Fatal("маркер не очищен после догонки версии")
	}
}
