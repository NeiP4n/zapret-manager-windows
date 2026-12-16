package cli

import (
	"context"
	"fmt"
	"time"
)

// waitUninstallJob confirms the background job result, not the later
// detached removal of the executable or service by the host.
func waitUninstallJob(ctx context.Context, invoke func(context.Context, string, map[string]any) (map[string]any, error), interval time.Duration) error {
	const name = "uninstall_all"
	reply, err := invoke(ctx, name, nil)
	if err != nil {
		return err
	}
	if reply["job"] != name {
		return fmt.Errorf("приложение не подтвердило запуск задачи удаления")
	}
	for ctx.Err() == nil {
		status, err := invoke(ctx, "job_status", map[string]any{"job": name})
		if err != nil {
			return fmt.Errorf("не удалось подтвердить результат удаления: %w", err)
		}
		exists, _ := status["exists"].(bool)
		running, runningOK := status["running"].(bool)
		failed, failedOK := status["failed"].(bool)
		if !exists || status["job"] != name || !runningOK || !failedOK {
			return fmt.Errorf("результат задачи удаления отсутствует или некорректен")
		}
		if status["interrupted"] == true {
			return fmt.Errorf("задача удаления прервана")
		}
		if !running {
			if failed {
				return fmt.Errorf("задача удаления завершилась с ошибкой: %v", status["error"])
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return nil
		}
		select {
		case <-ctx.Done():
		case <-time.After(interval):
		}
	}
	return fmt.Errorf("не удалось дождаться результата удаления: %w", ctx.Err())
}
