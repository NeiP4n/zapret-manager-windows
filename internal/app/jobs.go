package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// Job is a long-running background operation with a log the UI tails
// (router: job_start + /tmp/zapret-manager-luci/<job>.log).
type Job struct {
	Name      string
	Label     string
	guard     string // serialization key; distinct from an instance handle
	ctx       context.Context
	cancel    context.CancelFunc
	mu        sync.Mutex
	lines     []string
	running   bool
	failed    bool
	errText   string
	resultErr error
	action    string
	conflict  map[string]string // terminal appearance conflict, read-only snapshot
	started   time.Time
	ended     time.Time
	// finished makes finish() a once operation (wrapper, recover and the
	// watchdog race to it). timedOut marks a watchdog force-finish;
	// goroutineDone is set by the wrapper when fn actually returns — a
	// timed-out job's name stays taken until then, so a duplicate install
	// can never run in parallel with the orphaned goroutine. Go cannot
	// kill a goroutine that ignores its context; its late Say lines land
	// in the closed record and never resurrect the job. doneCh is closed
	// by the winning finish and parks the watchdog.
	finished      bool
	timedOut      bool
	goroutineDone bool
	doneCh        chan struct{}
}

// Say appends a line to the job log (also mirrored to logs\jobs.log).
func (j *Job) Say(format string, a ...any) {
	line := fmt.Sprintf(format, a...)
	j.mu.Lock()
	for _, l := range strings.Split(strings.TrimRight(line, "\n"), "\n") {
		j.lines = append(j.lines, l)
	}
	if len(j.lines) > 4000 {
		j.lines = j.lines[len(j.lines)-3000:]
	}
	j.mu.Unlock()
	Logf("[%s] %s", j.Name, line)
}

func (j *Job) Ctx() context.Context { return j.ctx }

// Stopped reports whether cancellation was requested.
func (j *Job) Stopped() bool { return j.ctx.Err() != nil }

// SetAction records a follow-up action the panel offers for this job in the
// job dialog once the job ends (e.g. "defender:zapret" — the dialog renders
// the remedy button right in the same window). Set by the job function
// itself; empty means no offer. The action is part of JobStatus, so it is
// bound to THIS job's outcome — not to any persistent state that could go
// stale and offer the action for an unrelated failure.
// SetConflict preserves the authoritative appearance snapshot of a
// stale asynchronous operation for terminal job_status and log_tail.
func (j *Job) SetConflict(snapshot map[string]string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.conflict = make(map[string]string, len(snapshot))
	for k, v := range snapshot {
		j.conflict[k] = v
	}
}

func (j *Job) SetAction(a string) {
	j.mu.Lock()
	j.action = a
	j.mu.Unlock()
}

// Write lets a Job be used as an io.Writer for child process output.
func (j *Job) Write(p []byte) (int, error) {
	s := strings.TrimRight(strings.ReplaceAll(string(p), "\r", ""), "\n")
	if s != "" {
		j.Say("%s", s)
	}
	return len(p), nil
}

type JobStatus struct {
	Name        string            `json:"job"`
	Label       string            `json:"label"`
	Running     bool              `json:"running"`
	Failed      bool              `json:"failed"`
	Error       string            `json:"error,omitempty"`
	Action      string            `json:"action,omitempty"`
	Conflict    map[string]string `json:"conflict,omitempty"`
	Exists      bool              `json:"exists"`
	Started     int64             `json:"started"`
	Ended       int64             `json:"ended"`
	LogLines    int               `json:"lines"`
	Elapsed     int64             `json:"elapsed"` // seconds: running → since start, finished → duration
	Interrupted bool              `json:"interrupted,omitempty"`
}

var (
	jobsMu sync.Mutex
	jobs   = map[string]*Job{}
)

var ErrBusy = fmt.Errorf("операция уже выполняется")

// Watchdog budgets. Variables so tests can shrink them.
var (
	jobLimitDefault = 15 * time.Minute
	jobLimitLong    = 30 * time.Minute
	jobWatchGrace   = 60 * time.Second
)

// jobLimitFor picks the watchdog budget by job name: installs, removals and
// self-update get the long budget (mihomo installation runs under the plain
// name "routing", like every other routing job — API names are per command,
// not per operation, so all routing jobs share the long budget; the
// watchdog is a last-resort net, not a scheduler).
func jobLimitFor(name string) time.Duration {
	for _, p := range []string{"install_", "remove_", "uninstall_", "self_update"} {
		if strings.HasPrefix(name, p) {
			return jobLimitLong
		}
	}
	if name == "routing" {
		return jobLimitLong
	}
	return jobLimitDefault
}

// StartJob runs fn in the background unless a job with the same name is running.
func StartJob(name, label string, fn func(j *Job) error) error {
	_, err := startJob(name, label, fn)
	return err
}

// StartJobContext schedules a job independently of the initiating HTTP request.
func StartJobContext(ctx context.Context, name, label string, fn func(j *Job) error) error {
	_, err := startJob(name, label, fn)
	return err
}

// StartGroupedJobContext starts a job with an immutable instance handle and a
// shared exclusion group. A late status/log/cancel request for an older handle
// can never target a successor. Like StartJobContext, the worker is independent
// of the initiating request's lifetime.
func StartGroupedJobContext(ctx context.Context, group, label string, fn func(j *Job) error) (string, error) {
	if group == "" {
		return "", fmt.Errorf("пустая группа операции")
	}
	name := group + "-" + rand.Text()
	j, err := startJobWithGuard(name, group, label, fn)
	if err != nil {
		return "", err
	}
	return j.Name, nil
}

// Return the exact instance so synchronous waiters cannot attach to a
// successor with the same name. Legacy callers retain their named handles.
func startJob(name, label string, fn func(j *Job) error) (*Job, error) {
	return startJobWithGuard(name, name, label, fn)
}

// Keep recent completed immutable handles in memory; older records can be
// served by the bounded disk journal, or explicitly reported as unavailable.
// A timed-out worker which has not returned is never pruned or released.
const groupedJobRetain = 64

// Caller holds jobsMu. Only completed instance jobs are evicted.
func pruneGroupedJobsLocked() {
	type record struct {
		name    string
		started time.Time
	}
	var done []record
	for name, j := range jobs {
		if j.guard == name || j.guard == "" {
			continue
		}
		j.mu.Lock()
		completed := j.finished && !j.running && j.goroutineDone
		j.mu.Unlock()
		if completed {
			done = append(done, record{name, j.started})
		}
	}
	if len(done) <= groupedJobRetain {
		return
	}
	sort.Slice(done, func(i, j int) bool {
		if done[i].started.Equal(done[j].started) {
			return done[i].name < done[j].name
		}
		return done[i].started.Before(done[j].started)
	})
	for _, r := range done[:len(done)-groupedJobRetain] {
		delete(jobs, r.name)
	}
}

func startJobWithGuard(name, guard, label string, fn func(j *Job) error) (*Job, error) {
	jobsMu.Lock()
	// Legacy named jobs participate in the same guard, but an immutable handle
	// is never overwritten, even in the improbable event of an ID collision.
	if old, ok := jobs[name]; ok && (name != guard || old.guard != name || old.busy()) {
		jobsMu.Unlock()
		return nil, ErrBusy
	}
	for _, old := range jobs {
		if old.guard == guard && old.busy() {
			jobsMu.Unlock()
			return nil, ErrBusy
		}
	}
	pruneGroupedJobsLocked()
	ctx, cancel := context.WithCancel(context.Background())
	j := &Job{Name: name, Label: label, guard: guard, ctx: ctx, cancel: cancel, running: true, started: time.Now(), doneCh: make(chan struct{})}
	jobs[name] = j
	jobsMu.Unlock()
	Event("job", label)
	j.journalStart()
	// Capture both budgets before starting the goroutine.
	go watchJob(j, jobLimitFor(guard), jobWatchGrace)
	go func() {
		var err error
		returned := false
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("внутренний сбой: %v", r)
			} else if !returned {
				err = errors.New("операция завершилась без результата")
			}
			j.finish(err)
			j.mu.Lock()
			j.goroutineDone = true
			j.mu.Unlock()
			// Retain recent immutable outcomes. In particular the guard
			// remains reserved until a timed-out worker actually returns.
			if j.guard != j.Name {
				jobsMu.Lock()
				pruneGroupedJobsLocked()
				jobsMu.Unlock()
			}
		}()
		err = fn(j)
		returned = true
	}()
	return j, nil
}

// watchJob is the registry watchdog: at the limit it cancels the job's
// context; if fn still has not returned after the grace period, it
// force-finishes the record through the same once path as a normal
// finish. The panel unblocks (BusyJob looks at running), while the name
// stays taken until the goroutine actually returns. A job that finishes
// on its own closes doneCh (in finish), which parks the watchdog.
func watchJob(j *Job, limit, grace time.Duration) {
	t := time.NewTimer(limit)
	defer t.Stop()
	select {
	case <-t.C:
	case <-j.doneCh:
		return
	}
	j.cancel()
	g := time.NewTimer(grace)
	defer g.Stop()
	select {
	case <-g.C:
	case <-j.doneCh:
		return
	}
	j.forceTimeout(limit)
}

func (j *Job) forceTimeout(limit time.Duration) {
	msg := fmt.Sprintf("превышено время выполнения (%d мин) — операция прервана", int(limit/time.Minute))
	j.finishWithTimeout(errors.New(msg), true)
}

// busy reports whether the name is taken: the job is running, or it timed
// out and its goroutine has not returned yet.
func (j *Job) busy() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.running || (j.timedOut && !j.goroutineDone)
}

// RunJobSync waits for the registry's terminal outcome, including a panic
// or a watchdog timeout. It must not depend on fn reaching its return.
func RunJobSync(name, label string, fn func(j *Job) error, echo func(string)) error {
	j, err := startJob(name, label, fn)
	if err != nil {
		return err
	}
	shown := 0
	flush := func() {
		if echo != nil {
			ls := j.linesFrom(shown)
			for _, l := range ls {
				echo(l)
			}
			shown += len(ls)
		}
	}
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-j.doneCh:
			flush()
			j.mu.Lock()
			err := j.resultErr
			j.mu.Unlock()
			return err
		case <-ticker.C:
			flush()
		}
	}
}

// finish claims the terminal outcome once. Keep the name busy and the
// record running until its completion has been journaled. Otherwise a
// newer job can save its start before the old finish overwrites it.
func (j *Job) finish(err error) bool {
	return j.finishWithTimeout(err, false)
}

func (j *Job) finishWithTimeout(err error, timedOut bool) bool {
	j.mu.Lock()
	if j.finished {
		j.mu.Unlock()
		return false
	}
	j.finished = true
	j.timedOut = timedOut
	j.ended = time.Now()
	j.resultErr = err
	if err != nil {
		j.failed = true
		j.errText = err.Error()
	}
	j.mu.Unlock()
	if err != nil {
		j.Say("ОШИБКА: %v", err)
		Event("job", j.Label+" — ошибка: "+err.Error())
	} else {
		Event("job", j.Label+" — готово")
	}
	j.journalFinish()
	j.cancel()
	j.mu.Lock()
	j.running = false
	close(j.doneCh)
	j.mu.Unlock()
	return true
}

func (j *Job) isRunning() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.running
}

func (j *Job) linesFrom(n int) []string {
	if j == nil {
		return nil
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if n < 0 {
		n = 0
	}
	if n >= len(j.lines) {
		return nil
	}
	return append([]string(nil), j.lines[n:]...)
}

func GetJob(name string) *Job {
	jobsMu.Lock()
	defer jobsMu.Unlock()
	return jobs[name]
}

func JobState(name string) JobStatus {
	j := GetJob(name)
	if j == nil {
		// Not in memory — the service may have restarted since the job ran;
		// the disk journal still knows it.
		if st, ok := journalStatus(name); ok {
			return st
		}
		return JobStatus{Name: name}
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	st := JobStatus{Name: name, Label: j.Label, Running: j.running, Failed: j.failed, Error: j.errText,
		Action: j.action, Exists: true, Started: j.started.Unix(), LogLines: len(j.lines)}
	if len(j.conflict) > 0 {
		st.Conflict = make(map[string]string, len(j.conflict))
		for k, v := range j.conflict {
			st.Conflict[k] = v
		}
	}
	if j.running {
		st.Elapsed = int64(time.Since(j.started) / time.Second)
	} else if !j.ended.IsZero() {
		st.Ended = j.ended.Unix()
		st.Elapsed = int64(j.ended.Sub(j.started) / time.Second)
	}
	return st
}

func JobLog(name string, from int) []string {
	j := GetJob(name)
	if j == nil {
		if lines, ok := journalLines(name, from); ok {
			return lines
		}
		return nil
	}
	return j.linesFrom(from)
}

func CancelJob(name string) bool {
	j := GetJob(name)
	if j == nil || !j.isRunning() {
		return false
	}
	j.Say("==> Отмена по запросу")
	j.cancel()
	return true
}

// CancelAllJobs cancels the context of every running job and returns how
// many were cancelled. Job contexts derive from context.Background, NOT
// from the core context — nothing else ever cancels them, so this is a
// deliberate step of core.Shutdown (its first one, 1.3.5): a job that
// outlives the host would keep mutating the system while the teardown
// restores it. Cancellation is cooperative — a job that ignores its
// context is still bounded by the watchdog.
func CancelAllJobs() int {
	jobsMu.Lock()
	list := make([]*Job, 0, len(jobs))
	for _, j := range jobs {
		list = append(list, j)
	}
	jobsMu.Unlock()
	n := 0
	for _, j := range list {
		if j.isRunning() {
			j.Say("==> Отмена: завершение работы менеджера")
			j.cancel()
			n++
		}
	}
	return n
}

// WaitJobs blocks until registered job goroutines actually return or
// the limit expires. Cancellation alone does not stop a job in a
// non-context-aware section from mutating during restore.
func WaitJobs(limit time.Duration) bool {
	jobsMu.Lock()
	list := make([]*Job, 0, len(jobs))
	for _, j := range jobs {
		list = append(list, j)
	}
	jobsMu.Unlock()
	deadline := time.Now().Add(limit)
	for {
		pending := false
		for _, j := range list {
			j.mu.Lock()
			if j.running || (j.timedOut && !j.goroutineDone) {
				pending = true
			}
			j.mu.Unlock()
		}
		if !pending {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// BusyJob returns the label of any running job (router: _zm_busy_job).
// A force-finished job is not busy: the panel unblocks even while its
// orphaned goroutine still holds the name (see watchJob). Shutdown
// uses WaitJobs when it must wait for the goroutine itself.
func BusyJob(except ...string) (string, bool) {
	jobsMu.Lock()
	defer jobsMu.Unlock()
outer:
	for n, j := range jobs {
		for _, e := range except {
			if n == e {
				continue outer
			}
		}
		if j.isRunning() {
			return j.Label, true
		}
	}
	return "", false
}

func RunningJobs() []JobStatus {
	jobsMu.Lock()
	names := make([]string, 0, len(jobs))
	for n := range jobs {
		names = append(names, n)
	}
	jobsMu.Unlock()
	var out []JobStatus
	for _, n := range names {
		if st := JobState(n); st.Running {
			out = append(out, st)
		}
	}
	return out
}

// ---- logging ----

var logMu sync.Mutex

func Logf(format string, a ...any) {
	line := time.Now().Format("2006-01-02 15:04:05 ") + fmt.Sprintf(format, a...) + "\n"
	logMu.Lock()
	defer logMu.Unlock()
	p := P("logs", "manager.log")
	if fi, err := os.Stat(p); err == nil && fi.Size() > 2<<20 {
		_ = os.Rename(p, p+".1")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = f.WriteString(line)
	_ = f.Close()
}

// TailFile returns the last n lines of a text file.
func TailFile(p string, n int) []string {
	b, err := os.ReadFile(p)
	if err != nil {
		return nil
	}
	if len(b) > 256<<10 {
		b = b[len(b)-256<<10:]
	}
	ls := strings.Split(strings.ReplaceAll(strings.TrimRight(string(b), "\n"), "\r", ""), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return ls
}
