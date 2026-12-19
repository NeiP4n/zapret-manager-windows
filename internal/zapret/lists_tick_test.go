package zapret

import (
	"context"
	"testing"
	"time"
)

// A second scheduled refresh must not run concurrently with the first:
// both would fetch, write the same list and restart winws twice.
func TestExclTickSkipsWhileBusy(t *testing.T) {
	exclTickBusy.Store(true)
	defer exclTickBusy.Store(false)
	done := make(chan struct{})
	go func() { ExclTick(context.Background()); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("ExclTick blocked instead of skipping while busy")
	}
	if !exclTickBusy.Load() {
		t.Fatal("skipped tick cleared the busy flag")
	}
}
