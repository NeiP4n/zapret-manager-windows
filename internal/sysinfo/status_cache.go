package sysinfo

import (
	"sync"
	"time"
)

// boolStatusCache keeps expensive read-only operating-system checks off the
// dashboard's five-second refresh path while preserving periodic correction
// when another program changes the state outside Zapret Manager.
type boolStatusCache struct {
	mu    sync.Mutex
	value bool
	at    time.Time
	valid bool
}

func (c *boolStatusCache) get(now time.Time, ttl time.Duration, load func() bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.valid && now.Sub(c.at) >= 0 && now.Sub(c.at) < ttl {
		return c.value
	}
	c.value = load()
	c.at = now
	c.valid = true
	return c.value
}

func (c *boolStatusCache) set(now time.Time, value bool) {
	c.mu.Lock()
	c.value, c.at, c.valid = value, now, true
	c.mu.Unlock()
}

func (c *boolStatusCache) invalidate() {
	c.mu.Lock()
	c.valid = false
	c.mu.Unlock()
}
