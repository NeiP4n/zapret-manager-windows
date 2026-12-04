package web

import (
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

// Part C (1.3.6): one «Выключить Zapret Manager» button in the panel.
// The handler answers FIRST (the UI switches to «Выключено» at once);
// the actual stop happens in the background a moment later, so the
// response always reaches the browser.

// ShutdownAction maps the host kind to the self-stop mechanism. Pure —
// unit-tested. Service mode stops the service itself (a non-waiting
// self-stop: the waiting ServiceStop would deadlock from inside the
// service); console mode asks the console host to exit, which runs the
// normal Shutdown (engines live in its job object).
func ShutdownAction(service, console bool) string {
	switch {
	case service:
		return "service"
	case console:
		return "console"
	default:
		return "none"
	}
}

// ShutdownAll stops engines AND the host itself, in the background.
// It returns the action taken ("service" | "console" | "none") so a
// caller can stay honest when this host kind cannot stop itself —
// a foreground `run` host has no mechanism, and reporting success
// for it is a lie (bughunt 1.3.9/5).
func ShutdownAll() string {
	action := ShutdownAction(app.ServiceMode, app.ConsoleMode)
	go func() {
		time.Sleep(300 * time.Millisecond)
		switch action {
		case "service":
			osx.ServiceStopSelf()
		case "console":
			app.RequestExit()
		}
	}()
	return action
}
