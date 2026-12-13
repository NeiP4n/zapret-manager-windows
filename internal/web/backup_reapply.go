package web

import (
	"errors"
	"fmt"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/byetube"
	"github.com/zapretmanager/zmwin/internal/doh"
	"github.com/zapretmanager/zmwin/internal/routing"
	"github.com/zapretmanager/zmwin/internal/tg"
)

// Reapply uses the same component sequence as maint.go, but unlike the
// normal best-effort maintenance path, backup restore requires success.
// Tests inject failures without invoking the real network services.
var requiredBackupReapply = func(j *app.Job) error {
	var failures []error
	if err := doh.Apply(); err != nil {
		j.Say("!! DoH: %v", err)
		failures = append(failures, fmt.Errorf("DoH: %w", err))
	}
	tg.Boot()
	byetube.Boot()
	if err := routing.Restart(); err != nil {
		j.Say("!! Маршрутизация/Zapret: %v", err)
		failures = append(failures, fmt.Errorf("маршрутизация: %w", err))
	}
	return errors.Join(failures...)
}
