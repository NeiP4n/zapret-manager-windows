package routing

import (
	"github.com/zapretmanager/zmwin/internal/osx"
	"sync"
	"time"
)

// Status polling must not wait for a controller that is starting or unresponsive.
var statusReadyCache struct {
	sync.Mutex
	pid, restarts int
	checked       time.Time
	ready, busy   bool
}

func statusControllerReady(p osx.ProcState) bool {
	if !p.Running {
		return false
	}
	c := &statusReadyCache
	c.Lock()
	defer c.Unlock()
	if c.pid != p.PID || c.restarts != p.Restarts {
		c.pid, c.restarts = p.PID, p.Restarts
		c.ready = false
		c.checked = time.Time{}
	}
	result := c.ready
	if time.Since(c.checked) > 15*time.Second {
		result = false
	}
	if !c.busy && time.Since(c.checked) > 5*time.Second {
		c.busy = true
		c.checked = time.Now()
		go func(pid, restarts int) {
			ready := ctrlReady()
			c.Lock()
			defer c.Unlock()
			c.busy = false
			if c.pid == pid && c.restarts == restarts {
				c.ready = ready
			}
		}(p.PID, p.Restarts)
	}
	return result
}
