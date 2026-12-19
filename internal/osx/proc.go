package osx

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// ProcSpec describes a helper process the manager supervises (winws, winws2, ciadpi, mihomo,
// tg-ws-proxy). On the router these are procd services; here the manager service is procd.
type ProcSpec struct {
	Name    string
	Exe     string
	Args    []string
	Dir     string
	Restart bool
	// BeforeLaunch is checked on the initial launch AND each supervised
	// relaunch. It must be read-only and must not call ProcStart/ProcStop:
	// the lifecycle lock is held for the duration of the callback.
	BeforeLaunch func() error
	// OnRelaunchBlocked reports a rejected automatic launch only.
	// Called synchronously AFTER releasing procLifeMu and procMu;
	// it may stop other processes. Initial launch errors go to the
	// ProcStart caller instead, which may already hold its own lock.
	OnRelaunchBlocked func(error)
	// OnRelaunch runs after a successful automatic restart, outside
	// lifecycle locks. The initial launch remains the caller's job.
	OnRelaunch func(ProcState)
}

type launchBlockedError struct{ err error }

func (e *launchBlockedError) Error() string { return e.err.Error() }
func (e *launchBlockedError) Unwrap() error { return e.err }

type proc struct {
	spec     ProcSpec
	cmd      *exec.Cmd
	running  bool
	stopping bool
	started  time.Time
	ended    time.Time
	done     chan struct{} // closed by Wait after publishing the exit
	restarts int
	lastErr  string
	exitCode int
	exited   bool
	pid      int
	stopCh   chan struct{}
}

var (
	procMu sync.Mutex
	procs  = map[string]*proc{}
	// procLifeMu serializes whole start/stop operations. Without it two
	// concurrent ProcStarts for one name could both pass ProcStop before
	// either registered its entry: the second registration overwrote the
	// first in procs, and the first process became an untracked orphan
	// that no later stop could kill (1.3.12, JEKA 2026-12-04: two
	// mihomo from one host, the elder holding the ports). Lock order is
	// always procLifeMu → procMu.
	procLifeMu sync.Mutex
)

func LogPath(name string) string { return app.P("logs", name+".log") }

// ProcStart (re)starts a supervised process.
func ProcStart(spec ProcSpec) (retErr error) {
	procLifeMu.Lock()
	defer procLifeMu.Unlock()
	if err := procStopLocked(spec.Name); err != nil {
		return err
	}
	if !app.Exists(spec.Exe) && !app.Dev {
		return fmt.Errorf("не найден %s — переустановите компонент", filepath.Base(spec.Exe))
	}
	p := &proc{spec: spec, stopCh: make(chan struct{})}
	procMu.Lock()
	procs[spec.Name] = p
	procMu.Unlock()
	rotateLog(LogPath(spec.Name))
	if err := p.launch(); err != nil {
		procMu.Lock()
		delete(procs, spec.Name)
		procMu.Unlock()
		return err
	}
	go p.watch()
	return nil
}

// redactArgs masks secret-bearing flag values before logging: TG
// passes --secret/--password in argv, and manager.log is readable
// through the panel's proc_log.
func redactArgs(args []string) []string {
	out := make([]string, len(args))
	copy(out, args)
	for i, a := range out {
		low := strings.ToLower(a)
		for _, flag := range []string{"--secret", "-secret", "--password", "-password", "--token", "-token", "--pass", "-pass"} {
			if low == flag && i+1 < len(out) {
				out[i+1] = "***"
			}
			if strings.HasPrefix(low, flag+"=") {
				out[i] = a[:len(flag)+1] + "***"
			}
		}
	}
	return out
}

func (p *proc) launch() (retErr error) {
	if p.spec.BeforeLaunch != nil {
		if err := p.spec.BeforeLaunch(); err != nil {
			return &launchBlockedError{err: err}
		}
	}
	app.Logf("start %s: %s %s", p.spec.Name, p.spec.Exe, strings.Join(redactArgs(p.spec.Args), " "))
	if app.Dev && (!app.Exists(p.spec.Exe) || strings.HasSuffix(strings.ToLower(p.spec.Exe), ".exe")) {
		procMu.Lock()
		p.running, p.started, p.pid = true, time.Now(), 4242
		p.ended, p.done = time.Time{}, make(chan struct{})
		p.exited, p.exitCode = false, 0
		procMu.Unlock()
		appendLog(p.spec.Name, "[dev] simulated: "+p.spec.Exe+" "+strings.Join(redactArgs(p.spec.Args), " "))
		return nil
	}
	cmd := exec.Command(p.spec.Exe, p.spec.Args...)
	cmd.Dir = p.spec.Dir
	hideWindow(cmd)
	lf, err := os.OpenFile(LogPath(p.spec.Name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		cmd.Stdout, cmd.Stderr = lf, lf
	} else {
		// The process output is lost for good — leave a trace in manager.log,
		// otherwise every failure of this process looks like "empty output".
		app.Logf("%s: не удалось открыть лог %s (%v) — вывод процесса потерян", p.spec.Name, LogPath(p.spec.Name), err)
		cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	}
	if err := cmd.Start(); err != nil {
		if lf != nil {
			lf.Close()
		}
		return err
	}
	started := time.Now()
	attachKillOnClose(cmd)
	procMu.Lock()
	p.cmd, p.running, p.started, p.pid = cmd, true, started, cmd.Process.Pid
	p.exited, p.exitCode = false, 0
	done := make(chan struct{})
	p.ended, p.done = time.Time{}, done
	procMu.Unlock()
	go func() {
		err := cmd.Wait()
		ended := time.Now()
		if lf != nil {
			lf.Close()
		}
		procMu.Lock()
		p.running = false
		p.pid = 0
		p.exited = true
		p.ended = ended
		p.exitCode = 0
		if err != nil {
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				p.exitCode = ee.ExitCode()
			} else {
				p.exitCode = -1
			}
			if !p.stopping {
				p.lastErr = err.Error()
			}
		}
		close(done)
		procMu.Unlock()
	}()
	return nil
}

// watch waits for a real exit notification instead of polling healthy
// children once a second. Only the exact registered instance may relaunch.
func (p *proc) watch() {
	runProcWatch(
		func() (time.Duration, bool) {
			procMu.Lock()
			done := p.done
			procMu.Unlock()
			if !waitProcExit(p.stopCh, done) {
				return 0, false
			}
			procMu.Lock()
			stopping := p.stopping
			uptime := p.ended.Sub(p.started)
			lastErr, exitCode := p.lastErr, p.exitCode
			procMu.Unlock()
			if stopping {
				return 0, false
			}
			tail := TailLog(p.spec.Name, 3)
			app.Logf("%s exited (code %d, uptime %s): %s | %s", p.spec.Name, exitCode, uptime.Round(time.Millisecond), lastErr, strings.Join(tail, " / "))
			return uptime, p.spec.Restart
		},
		func(delay time.Duration) bool {
			app.Logf("%s: повторный запуск через %s", p.spec.Name, delay)
			return waitProcBackoff(p.stopCh, delay)
		},
		p.relaunch,
		func(err error) bool {
			procMu.Lock()
			p.lastErr = err.Error()
			procMu.Unlock()
			var blocked *launchBlockedError
			if errors.As(err, &blocked) {
				// The callback runs outside both lifecycle locks.
				app.Logf("%s: автоперезапуск запрещён: %v", p.spec.Name, err)
				if p.spec.OnRelaunchBlocked != nil {
					p.spec.OnRelaunchBlocked(err)
				}
				return false
			}
			app.Logf("%s: повторный запуск не удался: %v", p.spec.Name, err)
			return true
		},
	)
}

func (p *proc) relaunch() (bool, error) {
	procLifeMu.Lock()
	procMu.Lock()
	own := procs[p.spec.Name] == p && !p.stopping && !p.running
	if own {
		p.restarts++
	}
	procMu.Unlock()
	if !own {
		procLifeMu.Unlock()
		return false, nil
	}
	err := p.launch()
	state := ProcStatus(p.spec.Name)
	procLifeMu.Unlock()
	if err == nil && state.Running && p.spec.OnRelaunch != nil {
		p.spec.OnRelaunch(state)
	}
	return true, err
}

func ProcStop(name string) {
	if err := ProcStopChecked(name); err != nil {
		app.Logf("%v", err)
	}
}

// ProcStopChecked confirms exit of the tracked instance. Keep the
// stopping entry on error so a replacement cannot overwrite it and
// later stop/recovery can still address the same instance.
func ProcStopChecked(name string) (retErr error) {
	procLifeMu.Lock()
	defer procLifeMu.Unlock()
	return procStopLocked(name)
}

// procStopLocked is ProcStopChecked with procLifeMu already held.
func procStopLocked(name string) error {
	procMu.Lock()
	p := procs[name]
	if p == nil {
		procMu.Unlock()
		return nil
	}
	if !p.stopping {
		p.stopping = true
		close(p.stopCh)
	}
	cmd, done := p.cmd, p.done
	// A simulated instance has no exec.Cmd or Wait goroutine.
	if !p.running || (app.Dev && cmd == nil && p.pid == 4242) {
		p.running = false
		delete(procs, name)
		procMu.Unlock()
		app.Logf("stop %s", name)
		return nil
	}
	if cmd == nil || cmd.Process == nil {
		err := fmt.Errorf("%s: завершение процесса не подтверждено", name)
		p.lastErr = err.Error()
		procMu.Unlock()
		return err
	}
	procMu.Unlock()

	killTree(cmd.Process.Pid)
	killErr := cmd.Process.Kill()
	// Wait publishes running=false before closing done. On timeout
	// recheck the state under the lock so a concurrent exit still wins.
	timer := time.NewTimer(3 * time.Second)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
	procMu.Lock()
	if !p.running {
		delete(procs, name)
		procMu.Unlock()
		app.Logf("stop %s", name)
		return nil
	}
	err := errors.Join(fmt.Errorf("%s: завершение процесса не подтверждено за 3 секунды", name), killErr)
	p.lastErr = err.Error()
	procMu.Unlock()
	return err
}

type ProcState struct {
	Running  bool   `json:"running"`
	PID      int    `json:"pid"`
	Uptime   int64  `json:"uptime"`
	Restarts int    `json:"restarts"`
	LastErr  string `json:"last_error,omitempty"`
	ExitCode *int   `json:"exit_code,omitempty"`
	Managed  bool   `json:"managed"`
}

func ProcStatus(name string) ProcState {
	procMu.Lock()
	defer procMu.Unlock()
	p := procs[name]
	if p == nil {
		return ProcState{}
	}
	st := ProcState{Running: p.running, PID: p.pid, Restarts: p.restarts, LastErr: p.lastErr, Managed: true}
	if p.running {
		st.Uptime = int64(time.Since(p.started).Seconds())
	}
	if p.exited {
		ec := p.exitCode
		st.ExitCode = &ec
	}
	return st
}

func ProcRunning(name string) bool { return ProcStatus(name).Running }

// StopAll stops every supervised process in parallel (1.3.5): the
// sequential version spent up to 3 s per process inside Shutdown, which
// matters for the console host whose window-close budget is ~5 s. The
// order of stops never mattered — each ProcStop is independent. The
// elapsed time is logged so the shutdown budget is measurable on a live
// machine instead of guessed.
func StopAll() {
	procLifeMu.Lock()
	defer procLifeMu.Unlock()
	procMu.Lock()
	var names []string
	for n := range procs {
		names = append(names, n)
	}
	procMu.Unlock()
	start := time.Now()
	var wg sync.WaitGroup
	for _, n := range names {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			if err := procStopLocked(name); err != nil {
				app.Logf("%v", err)
			}
		}(n)
	}
	wg.Wait()
	if len(names) > 0 {
		app.Logf("stop all: %d процессов остановлено за %s", len(names), time.Since(start).Round(time.Millisecond))
	}
}

// TailLog reads logs/<name>.log. The name arrives from the panel API,
// so it must be a plain component name: anything with a separator or
// dot would escape the logs directory (proc_log traversal).
func TailLog(name string, n int) []string {
	if name == "" || len(name) > 64 {
		return nil
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return nil
		}
	}
	return app.TailFile(LogPath(name), n)
}

func rotateLog(p string) {
	if fi, err := os.Stat(p); err == nil && fi.Size() > 1<<20 {
		_ = os.Rename(p, p+".1")
	}
}

func appendLog(name, line string) {
	f, err := os.OpenFile(LogPath(name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(time.Now().Format("15:04:05 ") + line + "\n")
}
