package osx

import "time"

const (
	procBackoffInitial = 2 * time.Second
	procBackoffMax     = 60 * time.Second
	procStableUptime   = 5 * time.Second
)

// runProcWatch separates exit observation from retrying a failed launch.
// The callbacks also allow deterministic tests without real processes or clocks.
func runProcWatch(
	awaitExit func() (time.Duration, bool),
	wait func(time.Duration) bool,
	relaunch func() (bool, error),
	retry func(error) bool,
) {
	delay := procBackoffInitial
	for {
		uptime, restart := awaitExit()
		if !restart {
			return
		}
		// Reset from actual completed runtime, not the age of a dead
		// process or whether a polling tick happened before it exited.
		if uptime >= procStableUptime {
			delay = procBackoffInitial
		}
		for {
			if !wait(delay) {
				return
			}
			delay = min(delay*2, procBackoffMax)
			owned, err := relaunch()
			if !owned {
				return
			}
			if err == nil {
				break // a new successful launch has its own exit notification
			}
			if !retry(err) {
				return
			}
			// A failed launch has no uptime; retain the grown backoff.
		}
	}
}

// A simulated child never closes done; stop still cancels its watcher.
// Give cancellation precedence if the exit and stop arrived together.
func waitProcExit(stop, done <-chan struct{}) bool {
	select {
	case <-stop:
		return false
	case <-done:
		select {
		case <-stop:
			return false
		default:
			return true
		}
	}
}

func waitProcBackoff(stop <-chan struct{}, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-stop:
		return false
	case <-timer.C:
		select {
		case <-stop:
			return false
		default:
			return true
		}
	}
}
