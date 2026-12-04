package app

import (
	"encoding/json"
	"os"
	"sync/atomic"
	"time"
)

// ConsoleMode is set by the entry point when this process is the
// tray-mode host (1.3.5; the flag and the settings value keep the
// "console" name from when this host was a visible console window —
// since 1.3.8 it has no window: it runs core.Run in-process, hosts the
// tray icon, opens the panel, and «Выключить всё» stops everything).
// Like ServiceMode it marks the process as a real host (the
// installation), as opposed to a foreground/debug run: the tray host
// runs from the installed copy, so it records the installed version
// and settles the self-update marker at boot.
var ConsoleMode bool

// ---- exit request ----
//
// A host-internal "please exit now" flag: the self-update's second half
// (tray mode) sets it after the restart helper is armed, and the host's
// exit watcher polls it and starts the Shutdown, so the process ends
// through the normal path instead of being killed. In service mode the
// flag is never set (the SCM owns the lifecycle).

var exitRequested atomic.Bool

// RequestExit asks the tray-mode host to exit: its exit watcher polls
// the flag and starts the orderly Shutdown (1.3.8; in 1.3.5–1.3.7 the
// console's menu loop was the consumer).
func RequestExit() { exitRequested.Store(true) }

// ExitRequested reports whether an exit was requested.
func ExitRequested() bool { return exitRequested.Load() }

// ToServiceHook is registered by the entry point while the tray-mode
// host runs: it performs the tray → service transition (settings flip,
// helper spawn, exit request). The panel's «Режим работы» card calls it
// (API host_to_service; until 1.3.7 the console menu's item did); it is
// nil outside the tray-mode host.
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
