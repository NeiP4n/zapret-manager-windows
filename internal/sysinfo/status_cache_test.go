package sysinfo

import (
	"testing"
	"time"
)

func TestBoolStatusCacheRefreshesAfterTTLAndOnInvalidate(t *testing.T) {
	var cache boolStatusCache
	now := time.Unix(100, 0)
	calls := 0
	load := func() bool { calls++; return calls%2 == 1 }

	if !cache.get(now, time.Minute, load) || cache.get(now.Add(30*time.Second), time.Minute, load) != true {
		t.Fatal("fresh cached value was not reused")
	}
	if calls != 1 {
		t.Fatalf("loader called %d times before TTL", calls)
	}
	if cache.get(now.Add(time.Minute), time.Minute, load) != false || calls != 2 {
		t.Fatal("expired value was not refreshed")
	}
	cache.invalidate()
	if !cache.get(now.Add(time.Minute+time.Second), time.Minute, load) || calls != 3 {
		t.Fatal("invalidated value was not refreshed")
	}
}
