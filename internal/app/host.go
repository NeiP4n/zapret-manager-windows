package app

import (
	"encoding/json"
	"os"
	"sync/atomic"
	"time"
)

// ConsoleMode is set by the entry point when this process is the console
// host (1.3.5): the visible console window IS the program — it runs
// core.Run in-process, shows the menu and opens the panel, and closing
// the window stops everything. Like ServiceMode it marks the process as
// a real host (the installation), as opposed to a foreground/debug run:
// the console host runs from the installed copy, so it records the
// installed version and settles the self-update marker at boot.
var ConsoleMode bool

// ---- exit request ----
//
// A host-internal "please exit now" flag: the self-update's second half
// (console mode) sets it after the restart helper is armed, and the
// console's menu loop checks it on every iteration and leaves, so the
// process ends through the normal Shutdown instead of being killed.
// In service mode the flag is never set (the SCM owns the lifecycle).

var exitRequested atomic.Bool

// RequestExit asks the hosting console to exit at the next menu iteration.
func RequestExit() { exitRequested.Store(true) }

// ExitRequested reports whether an exit was requested.
func ExitRequested() bool { return exitRequested.Load() }

// ToServiceHook is registered by the entry point while the console host
// runs: it performs the console → service transition (settings flip,
// helper spawn, exit request). The console menu calls it for its
// «Работа без окна (служба)» item; it is nil outside the console host.
var ToServiceHook func() error

// ---- running.lock ----
//
// The host (service or console) writes state/running.lock at startup and
// removes it at the end of a clean Shutdown. A lock found at startup
// whose owner process is dead means the previous exit was hard (task
// kill, power loss, a close the handler could not finish): the next
// boot heals the system state the dirty exit left behind before it
// applies anything itself.

type RunLock struct {
	PID     int   `json:"pid"`
	Started int64 `json:"started"`
}

func RunLockPath() string { return P("state", "running.lock") }

// WriteRunLock records this process as the running host.
func WriteRunLock() {
	b, _ := json.Marshal(RunLock{PID: os.Getpid(), Started: time.Now().Unix()})
	_ = WriteFileAtomic(RunLockPath(), b)
}

// ReadRunLock returns the recorded lock; ok is false when there is no
// lock or it is corrupt (a corrupt lock heals itself by being ignored —
// the writer rewrites it on every start).
func ReadRunLock() (RunLock, bool) {
	b, err := os.ReadFile(RunLockPath())
	if err != nil {
		return RunLock{}, false
	}
	var rec RunLock
	if err := json.Unmarshal(b, &rec); err != nil || rec.PID <= 0 {
		return RunLock{}, false
	}
	return rec, true
}

// ClearRunLock removes the lock at the end of a clean Shutdown.
func ClearRunLock() { _ = os.Remove(RunLockPath()) }
