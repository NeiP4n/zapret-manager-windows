package ctl

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// IPC-15: a panicking executor answers an error, never crashes host.
func TestHandlePanicRecovered(t *testing.T) {
	stubExecutor(t, func(string) (Status, error) { panic("boom") })
	resp := Handle(Request{Cmd: CmdZapretOn})
	if resp.OK || resp.Error == "" {
		t.Fatalf("panic must become error response: %+v", resp)
	}
}

// IPC-05/06: mutating commands never run concurrently, even when
// issued in parallel (concurrent pipe connections).
func TestHandleMutationsSerialized(t *testing.T) {
	var cur, maxCur atomic.Int32
	stubExecutor(t, func(string) (Status, error) {
		n := cur.Add(1)
		for {
			m := maxCur.Load()
			if n <= m || maxCur.CompareAndSwap(m, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		cur.Add(-1)
		return Status{}, nil
	})
	actionDeadline = 5 * time.Second
	var wg sync.WaitGroup
	for _, cmd := range []string{CmdZapretOn, CmdZapretOff, CmdVPNOn, CmdShutdown} {
		wg.Add(1)
		go func(c string) { defer wg.Done(); Handle(Request{Cmd: c}) }(cmd)
	}
	wg.Wait()
	if maxCur.Load() != 1 {
		t.Fatalf("mutating commands overlapped: max concurrent %d", maxCur.Load())
	}
}

// IPC-13: newer protocol version and unknown commands are rejected
// without executing anything.
func TestHandleVersionAndUnknown(t *testing.T) {
	ran := false
	stubExecutor(t, func(string) (Status, error) { ran = true; return Status{}, nil })
	if resp := Handle(Request{Cmd: CmdStatus, Version: ProtocolVersion + 1}); resp.OK {
		t.Fatalf("future version accepted: %+v", resp)
	}
	if resp := Handle(Request{Cmd: "rm_rf"}); resp.OK {
		t.Fatalf("unknown command accepted: %+v", resp)
	}
	if ran {
		t.Fatal("executor ran for a rejected request")
	}
	if resp := Handle(Request{Cmd: CmdStatus}); !resp.OK || resp.Version != ProtocolVersion {
		t.Fatalf("legacy v0 request must work and stamp version: %+v", resp)
	}
}
