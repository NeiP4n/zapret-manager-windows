package web

import (
	"context"
	"errors"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

func registerConsoleAccess() {
	reg("console_access_get", func(_ context.Context, _ Args) (any, error) {
		return M{"enabled": app.S().ConsoleAccess}, nil
	})
	reg("console_access_set", func(_ context.Context, a Args) (any, error) {
		enabled, ok := a["enabled"].(bool)
		if !ok || len(a) != 1 {
			return nil, errors.New("укажите enabled: true или false")
		}
		s, err := app.UpdateChecked(func(s *app.Settings) { s.ConsoleAccess = enabled })
		if err != nil {
			return nil, err
		}
		return M{"enabled": s.ConsoleAccess}, nil
	})
	reg("console_access_query", func(_ context.Context, a Args) (any, error) {
		s := app.S()
		if !s.ConsoleAccess {
			return nil, errors.New("доступ из консоли выключен: Система → Консоль")
		}
		command, ok := a["command"].(string)
		if !ok || len(a) != 1 {
			return nil, errors.New("неизвестная команда консоли")
		}
		// Always return small, explicit fields; never return a config object,
		// subscription, command output, raw log, or credential.
		switch command {
		case "status":
			return M{"schema_version": 1, "version": app.Version, "host": HostKind(), "direct_all": s.DirectAll, "running_jobs": len(app.RunningJobs())}, nil
		case "components":
			return M{"schema_version": 1, "components": []M{
				{"id": "zapret", "configured_enabled": s.ZapretEnabled, "running": osx.ProcRunning(zapret.ProcName)},
				{"id": "zapret2", "configured_enabled": s.Zapret2Enabled, "running": osx.ProcRunning(zapret.Proc2Name)},
				{"id": "routing_engine", "running": osx.ProcRunning("mihomo")},
			}}, nil
		case "jobs":
			return M{"schema_version": 1, "running_jobs": len(app.RunningJobs())}, nil
		default:
			return nil, errors.New("неизвестная команда консоли")
		}
	})
}
