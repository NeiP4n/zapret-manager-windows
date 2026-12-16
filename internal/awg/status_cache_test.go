package awg

import (
	"testing"
	"time"
)

func TestHandshakeStatusCache(t *testing.T) {
	var c handshakeCache
	now := time.Unix(100, 0)
	clock := func() time.Time { return now }
	calls := 0
	value := int64(7)
	read := func(string) int64 { calls++; return value }
	var pending []func()
	start := func(f func()) { pending = append(pending, f) }
	run := func() { f := pending[0]; pending = pending[1:]; f() }
	if c.peek("a", clock, read, start) != 0 || len(pending) != 1 {
		t.Fatal("initial request must be asynchronous")
	}
	c.peek("a", clock, read, start)
	if len(pending) != 1 {
		t.Fatal("duplicate refresh")
	}
	run()
	now = now.Add(14 * time.Second)
	if c.peek("a", clock, read, start) != 7 || calls != 1 || len(pending) != 0 {
		t.Fatal("fresh sample was not reused")
	}
	now = now.Add(time.Second)
	value = 0
	if c.peek("a", clock, read, start) != 7 {
		t.Fatal("stale value unavailable during refresh")
	}
	run()
	now = now.Add(5 * time.Second)
	value = 9
	c.peek("a", clock, read, start)
	c.forget("a")
	run()
	if c.peek("a", clock, read, start) != 0 || len(pending) != 1 {
		t.Fatal("invalidated flight repopulated cache")
	}
	run()
	if c.peek("a", clock, read, start) != 9 {
		t.Fatal("new value unavailable")
	}
}
func TestHandshakeStatusCacheLimitsConcurrentReads(t *testing.T) {
	var c handshakeCache
	var pending []func()
	start := func(f func()) { pending = append(pending, f) }
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		c.peek(name, time.Now, func(string) int64 { return 1 }, start)
	}
	if len(pending) != 4 {
		t.Fatal("refresh limit not enforced")
	}
	pending[0]()
	c.peek("e", time.Now, func(string) int64 { return 1 }, start)
	if len(pending) != 5 {
		t.Fatal("slot was not released")
	}
}
