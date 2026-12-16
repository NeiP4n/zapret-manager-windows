package awg

import (
	"sync"
	"time"
)

// Dashboard polling must not spawn or wait for a client process per tunnel.
// Operations that need fresh handshakes still call handshake directly.
type handshakeSample struct {
	value int64
	at    time.Time
}
type handshakeFlight struct{ active bool }
type handshakeCache struct {
	mu      sync.Mutex
	samples map[string]handshakeSample
	flights map[string]*handshakeFlight
	slots   chan struct{}
}

var statusHandshakes handshakeCache

func (c *handshakeCache) get(name string) int64 {
	return c.peek(name, time.Now, handshake, func(f func()) { go f() })
}

// Return the last observed value immediately. At most four client commands
// run concurrently. A later dashboard poll observes the refreshed result.
func (c *handshakeCache) peek(name string, now func() time.Time, read func(string) int64, start func(func())) int64 {
	c.mu.Lock()
	v, ok := c.samples[name]
	ttl := 15 * time.Second
	if v.value == 0 {
		ttl = 5 * time.Second
	}
	age := now().Sub(v.at)
	if ok && age >= 0 && age < ttl || c.flights[name] != nil {
		c.mu.Unlock()
		return v.value
	}
	if c.slots == nil {
		c.slots = make(chan struct{}, 4)
	}
	select {
	case c.slots <- struct{}{}:
	default:
		c.mu.Unlock()
		return v.value
	}
	if c.flights == nil {
		c.flights = make(map[string]*handshakeFlight)
	}
	f := &handshakeFlight{active: true}
	c.flights[name] = f
	c.mu.Unlock()
	start(func() {
		value := read(name)
		c.mu.Lock()
		// A start/stop may have invalidated this sample during read.
		if c.flights[name] == f {
			if c.samples == nil {
				c.samples = make(map[string]handshakeSample)
			}
			c.samples[name] = handshakeSample{value: value, at: now()}
			delete(c.flights, name)
		}
		<-c.slots
		c.mu.Unlock()
	})
	return v.value
}
func (c *handshakeCache) forget(name string) {
	c.mu.Lock()
	delete(c.samples, name)
	delete(c.flights, name)
	c.mu.Unlock()
}
