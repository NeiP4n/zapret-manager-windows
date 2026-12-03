package main

import (
	"fmt"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/web"
)

// restartHelper is the detached second half of a self-update. The old
// service process starts it (as the new binary) right after swapping the
// exe; the helper stops the service, waits until it is fully stopped,
// starts it again with retries and records the outcome in the update
// marker, which the new service process settles at boot. It replaces the
// old cmd script with ping pauses, which verified and reported nothing.
func restartHelper() int {
	fail := func(format string, a ...any) int {
		msg := fmt.Sprintf(format, a...)
		app.Logf("restart-helper: %s", msg)
		web.NoteUpdateHelper(msg)
		return 1
	}
	if err := osx.ServiceStop(); err != nil {
		// Not fatal by itself — the real state is polled below.
		app.Logf("restart-helper: stop: %v", err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for osx.ServiceState(app.ServiceName) != "stopped" {
		if time.Now().After(deadline) {
			return fail("служба не остановилась за 60 секунд")
		}
		time.Sleep(time.Second)
	}
	var err error
	for attempt := 1; attempt <= 5; attempt++ {
		if err = osx.ServiceStart(); err == nil {
			web.NoteUpdateHelper("ok")
			app.Logf("restart-helper: служба запущена (попытка %d)", attempt)
			return 0
		}
		time.Sleep(5 * time.Second)
	}
	return fail("не удалось запустить службу: %v", err)
}
