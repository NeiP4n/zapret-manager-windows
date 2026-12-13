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

// Production hooks call checked component boot APIs. Individual fault hooks
// permit isolated tests without starting real proxies or changing networking.
var reapplyDoH = doh.Apply
var reapplyTG = tg.BootChecked
var reapplyByeTube = byetube.BootChecked
var reapplyRouting = routing.Restart

// Reapply uses the same component sequence as maint.go, but unlike the
// normal best-effort maintenance path, backup restore requires success.
// Tests inject failures without invoking the real network services.
var requiredBackupReapply = func(j *app.Job) error {
	var failures []error
	if err := reapplyDoH(); err != nil {
		j.Say("!! DoH: %v", err)
		failures = append(failures, fmt.Errorf("DoH: %w", err))
	}
	if err := reapplyTG(); err != nil {
		j.Say("!! TG WS Proxy: %v", err)
		failures = append(failures, fmt.Errorf("TG WS Proxy: %w", err))
	}
	if err := reapplyByeTube(); err != nil {
		j.Say("!! ByeTube: %v", err)
		failures = append(failures, fmt.Errorf("ByeTube: %w", err))
	}
	if err := reapplyRouting(); err != nil {
		j.Say("!! Маршрутизация/Zapret: %v", err)
		failures = append(failures, fmt.Errorf("маршрутизация: %w", err))
	}
	return errors.Join(failures...)
}
