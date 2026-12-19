//go:build windows

package main

import (
	"context"
	"time"

	"golang.org/x/sys/windows/svc"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/core"
	"github.com/zapretmanager/zmwin/internal/osx"
)

func isService() bool {
	ok, err := svc.IsWindowsService()
	return err == nil && ok
}

type handler struct{}

func (handler) Execute(_ []string, req <-chan svc.ChangeRequest, st chan<- svc.Status) (bool, uint32) {
	app.ServiceMode = true // this process IS the installed service
	st <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- core.Run(ctx) }()
	st <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	// Every service start owes the user session its tray companion
	// (1.3.7, D1): this single point covers the SCM boot start, the
	// launcher's start, and the restart-helper's start after a
	// self-update — the three paths that in 1.3.6 left the current
	// session without an icon until the next logon. The companion
	// dedupes itself by mutex, and a session that is not there yet
	// (boot before logon) is covered by the Run entry instead.
	go func() {
		if err := osx.SpawnTrayAsUser(app.ExePath()); err != nil {
			app.Logf("tray: компаньон не запущен: %v", err)
		}
	}()
	for {
		select {
		case c := <-req:
			switch c.Cmd {
			case svc.Interrogate:
				st <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				st <- svc.Status{State: svc.StopPending, WaitHint: 100000}
				cancel()
				select {
				case err := <-done:
					if err != nil {
						app.Logf("service: ошибка завершения: %v", err)
						return false, 1
					}
					return false, 0
				case <-time.After(90 * time.Second):
					app.Logf("service: штатное завершение не подтверждено за 18 секунд")
					return false, 1
				}
			}
		case err := <-done:
			if err != nil {
				app.Logf("service: %v", err)
				return false, 1
			}
			return false, 0
		}
	}
}

func runService() {
	if !isService() {
		_ = runForeground()
		return
	}
	if err := svc.Run(app.ServiceName, handler{}); err != nil {
		app.Logf("svc.Run: %v", err)
	}
}
