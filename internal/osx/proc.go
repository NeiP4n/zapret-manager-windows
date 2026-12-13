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
}

type launchBlockedError struct { err error }

func (e *launchBlockedError) Error() string { return e.err.Error() }
func (e *launchBlockedError) Unwrap() error { return e.err }

type proc struct {
	spec     ProcSpec
	cmd      *exec.Cmd
	running  bool
	stopping bool
	started  time.Time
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
func ProcStart(spec ProcSpec) error {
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

func (p *proc) launch() error {
	if p.spec.BeforeLaunch != nil {
		if err := p.spec.BeforeLaunch(); err != nil {
			return &launchBlockedError{err: err}
		}
	}
	app.Logf("start %s: %s %s", p.spec.Name, p.spec.Exe, strings.Join(p.spec.Args, " "))
	if app.Dev && (!app.Exists(p.spec.Exe) || strings.HasSuffix(strings.ToLower(p.spec.Exe), ".exe")) {
		procMu.Lock()
		p.running, p.started, p.pid = true, time.Now(), 4242
		procMu.Unlock()
		appendLog(p.spec.Name, "[dev] simulated: "+p.spec.Exe+" "+strings.Join(p.spec.Args, " "))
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
	attachKillOnClose(cmd)
	procMu.Lock()
	p.cmd, p.running, p.started, p.pid = cmd, true, time.Now(), cmd.Process.Pid
	p.exited, p.exitCode = false, 0
	procMu.Unlock()
	go func() {
		err := cmd.Wait()
		if lf != nil {
			lf.Close()
		}
		procMu.Lock()
		p.running = false
		p.exited = true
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
		procMu.Unlock()
	}()
	return nil
}

// watch restarts a crashed process with growing back-off.
func (p *proc) watch() {
	backoff := 2 * time.Second
	for {
		select {
		case <-p.stopCh:
			return
		case <-time.After(time.Second):
		}
		procMu.Lock()
		dead := !p.running && !p.stopping
		quick := time.Since(p.started) < 5*time.Second
		procMu.Unlock()
		if !dead {
			if !quick {
				backoff = 2 * time.Second
			}
			continue
		}
		tail := TailLog(p.spec.Name, 3)
		app.Logf("%s exited: %s | %s", p.spec.Name, p.lastErr, strings.Join(tail, " / "))
		if !p.spec.Restart {
			return
		}
		select {
		case <-p.stopCh:
			return
		case <-time.After(backoff):
		}
		if backoff < 60*time.Second {
			backoff *= 2
		}
		// Relaunch only while this entry is still the registered one
		// and not being stopped: a replaced entry's process belongs to
		// its successor, and resurrecting ours would recreate the
		// two-instance split the lifecycle lock exists to prevent.
		procLifeMu.Lock()
		procMu.Lock()
		own := procs[p.spec.Name] == p && !p.stopping && !p.running
		if own {
			p.restarts++
		}
		procMu.Unlock()
		if !own {
			procLifeMu.Unlock()
			return
		}
		err := p.launch()
		procLifeMu.Unlock()
		if err != nil {
			procMu.Lock()
			p.lastErr = err.Error()
			procMu.Unlock()
			var blocked *launchBlockedError
			if errors.As(err, &blocked) {
				// Do not resurrect old arguments after a policy failure.
				// Only an explicit start with newly validated args may recover.
				app.Logf("%s: автоперезапуск запрещён: %v", p.spec.Name, err)
				if p.spec.OnRelaunchBlocked != nil {
					p.spec.OnRelaunchBlocked(err)
				}
				return
			}
		}
	}
}

func ProcStop(name string) {
	if err := ProcStopChecked(name); err != nil {
		app.Logf("%v", err)
	}
}

// ProcStopChecked confirms exit of the tracked instance. Keep the
// stopping entry on error so a replacement cannot overwrite it and
// later stop/recovery can still address the same instance.
func ProcStopChecked(name string) error {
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
	cmd := p.cmd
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
	deadline := time.Now().Add(3 * time.Second)
	for {
		procMu.Lock()
		if !p.running {
			delete(procs, name)
			procMu.Unlock()
			app.Logf("stop %s", name)
			return nil
		}
		if !time.Now().Before(deadline) {
			err := errors.Join(fmt.Errorf("%s: завершение процесса не подтверждено за 3 секунды", name), killErr)
			p.lastErr = err.Error()
			procMu.Unlock()
			return err
		}
		procMu.Unlock()
		// cmd.Wait publishes exit under procMu, not procLifeMu.
		time.Sleep(100 * time.Millisecond)
	}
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

func TailLog(name string, n int) []string { return app.TailFile(LogPath(name), n) }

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
