package core

import (
	"os"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// settleHostBooks is the 1.3.4/1.3.5 boot accounting: a real host (the
// service OR the console window) settles a pending self-update marker;
// a foreground run must leave the marker untouched — it is not the
// installation and must not pose as it.
func TestSettleHostBooks(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет маркер в app.Base")
	}
	app.EnsureDirs()
	marker := app.P("state", "selfupdate.json")
	writeMarker := func() {
		b := []byte(`{"target":"` + app.Version + `","from":"0.0.1","ts":1,"status":"pending"}`)
		if err := os.WriteFile(marker, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldSvc, oldCon := app.ServiceMode, app.ConsoleMode
	t.Cleanup(func() {
		app.ServiceMode, app.ConsoleMode = oldSvc, oldCon
		_ = os.Remove(marker)
	})

	// Foreground: neither flag — the marker stays pending.
	app.ServiceMode, app.ConsoleMode = false, false
	writeMarker()
	settleHostBooks()
	if !app.Exists(marker) {
		t.Fatal("foreground-запуск поглотил маркер обновления")
	}

	// Console host: the marker settles (running version == target).
	app.ServiceMode, app.ConsoleMode = false, true
	settleHostBooks()
	if app.Exists(marker) {
		t.Fatal("консольный хост не закрыл маркер обновления")
	}

	// Service host: same.
	app.ServiceMode, app.ConsoleMode = true, false
	writeMarker()
	settleHostBooks()
	if app.Exists(marker) {
		t.Fatal("служба не закрыла маркер обновления")
	}
}

func TestWaitBootTimeout(t *testing.T) {
	done := make(chan struct{})
	if waitBoot(done, 10*time.Millisecond) {
		t.Fatal("waitBoot reported finished boot on timeout")
	}
	close(done)
	if !waitBoot(done, time.Second) {
		t.Fatal("waitBoot missed finished boot")
	}
	if !waitBoot(nil, time.Second) {
		t.Fatal("waitBoot(nil) must not block")
	}
}
