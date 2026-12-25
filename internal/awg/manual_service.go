package awg

import (
	"context"
	"fmt"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

// MutationJob serializes panel mutations and automatic repair. The registry
// retains the name even if a watchdog cancels a job whose worker has not returned.
const MutationJob = "awg_tunnel"

type manualService struct {
	state     func() (string, error)
	install   func(context.Context) error
	uninstall func(context.Context) error
	verifyFor time.Duration
	pollEvery time.Duration
}

// waitForState checks reality rather than trusting a successful process exit.
func (s manualService) waitForState(ctx context.Context, want func(string) bool) error {
	verify, cancel := context.WithTimeout(ctx, s.verifyFor)
	defer cancel()
	for {
		if err := verify.Err(); err != nil {
			return fmt.Errorf("не подтверждено состояние службы: %w", err)
		}
		state, err := s.state()
		if err != nil {
			return fmt.Errorf("не удалось прочитать состояние службы: %w", err)
		}
		if err := verify.Err(); err != nil {
			return fmt.Errorf("не подтверждено состояние службы: %w", err)
		}
		if want(state) {
			return nil
		}
		ticker := time.NewTimer(s.pollEvery)
		select {
		case <-verify.Done():
			ticker.Stop()
			return fmt.Errorf("не подтверждено состояние службы (%s): %w", state, verify.Err())
		case <-ticker.C:
		}
	}
}

func (s manualService) setRunning(ctx context.Context, running bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	state, err := s.state()
	if err != nil {
		return fmt.Errorf("не удалось прочитать состояние службы: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if state != "running" && state != "stopped" && state != "absent" {
		return fmt.Errorf("служба в переходном или неопределённом состоянии (%s) — повторите после проверки", state)
	}
	if running && state == "running" || !running && (state == "stopped" || state == "absent") {
		return nil
	}
	if running {
		if state == "stopped" {
			if err = s.uninstall(ctx); err != nil {
				return fmt.Errorf("не удалось удалить старую службу: %w", err)
			}
			if err = s.waitForState(ctx, func(v string) bool { return v == "absent" }); err != nil {
				return err
			}
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = s.install(ctx); err != nil {
			return fmt.Errorf("не удалось запустить службу: %w", err)
		}
		return s.waitForState(ctx, func(v string) bool { return v == "running" })
	}
	if err = s.uninstall(ctx); err != nil {
		return fmt.Errorf("не удалось остановить службу: %w", err)
	}
	return s.waitForState(ctx, func(v string) bool { return v == "stopped" || v == "absent" })
}

// SetRunning is the manual start/stop entry point. It changes no configuration,
// never restarts an already-running service, and verifies the SCM outcome.
// A cancellation may race a Windows service transition; it returns an error,
// not a claim that the observed state has been restored.
func SetRunning(ctx context.Context, name string, running bool) error {
	defer lockTunnel(name)()
	if !nameRx.MatchString(name) || !app.Exists(confPath(name)) {
		return fmt.Errorf("туннель не найден")
	}
	if running && app.S().DirectAll {
		return app.ErrDirectAll
	}
	statusHandshakes.forget(name)
	defer statusHandshakes.forget(name)
	svc := manualService{verifyFor: 10 * time.Second, pollEvery: 250 * time.Millisecond}
	if app.Dev {
		svc.state = func() (string, error) {
			if devTunnelRunning(name) {
				return "running", nil
			}
			return "absent", nil
		}
		svc.install = func(ctx context.Context) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			devUp.Store(name, true)
			return nil
		}
		svc.uninstall = func(ctx context.Context) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			devUp.Delete(name)
			return nil
		}
	} else {
		exe := clientExe()
		if exe == "" {
			return fmt.Errorf("AmneziaWG не установлен — сначала установите клиент")
		}
		svc.state = func() (string, error) { return osx.ServiceStateChecked(serviceName(name)) }
		svc.install = func(ctx context.Context) error {
			_, err := osx.Run(ctx, 60*time.Second, exe, "/installtunnelservice", confPath(name))
			return err
		}
		svc.uninstall = func(ctx context.Context) error {
			_, err := osx.Run(ctx, 60*time.Second, exe, "/uninstalltunnelservice", name)
			return err
		}
	}
	return svc.setRunning(ctx, running)
}
