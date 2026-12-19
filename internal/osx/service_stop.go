package osx

import "fmt"

// stopServiceChecked is independent of SCM so transition/error handling
// can be tested without touching a real service.
func stopServiceChecked(query, stop func() (uint32, error), stopped, pending uint32, attempts int, pause func()) error {
	state, err := query()
	if err != nil {
		return fmt.Errorf("не удалось запросить состояние службы: %w", err)
	}
	if state == stopped {
		return nil
	}
	if state != pending {
		state, err = stop()
		if err != nil {
			// A concurrent stop may have completed between Query and Control.
			if current, queryErr := query(); queryErr == nil && current == stopped {
				return nil
			}
			return fmt.Errorf("не удалось отправить команду остановки службы: %w", err)
		}
	}
	for i := 0; i < attempts && state != stopped; i++ {
		pause()
		state, err = query()
		if err != nil {
			return fmt.Errorf("не удалось подтвердить остановку службы: %w", err)
		}
	}
	if state != stopped {
		return fmt.Errorf("служба не остановилась за отведённое время (состояние %d)", state)
	}
	return nil
}
