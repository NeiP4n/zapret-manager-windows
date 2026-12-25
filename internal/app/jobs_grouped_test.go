package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestGroupedJobGuardAndJournal(t *testing.T) {
	needBase(t)
	group := "grouped-journal-qa"
	a, err := StartGroupedJobContext(context.Background(), group, "A", func(j *Job) error { j.Say("A log"); return errors.New("A fail") })
	if err != nil {
		t.Fatal(err)
	}
	if st := waitJobDone(t, a); !st.Failed {
		t.Fatal("A didn't fail")
	}
	entered, release := make(chan struct{}), make(chan struct{})
	b, err := StartGroupedJobContext(context.Background(), group, "B", func(j *Job) error { close(entered); <-release; return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
		waitJobDone(t, b)
	}()
	<-entered
	if a == b || b == group {
		t.Fatal("identity shared")
	}
	if _, err := StartGroupedJobContext(context.Background(), group, "C", func(*Job) error { return nil }); err != ErrBusy {
		t.Fatalf("grouped conflict: %v", err)
	}
	if err := StartJob(group, "legacy conflict", func(*Job) error { return nil }); err != ErrBusy {
		t.Fatalf("legacy conflict: %v", err)
	}
	if CancelJob(a) || CancelJob(group) {
		t.Fatal("old or group handle cancelled successor")
	}
	if !JobState(b).Running {
		t.Fatal("B no longer pending")
	}
	found := false
	for _, job := range RunningJobs() {
		if job.Name == b {
			found = true
		}
		if job.Name == group || job.Name == a {
			t.Fatal("wrong running handle")
		}
	}
	if !found {
		t.Fatal("B not present in the running job UI list")
	}
	// Force A to use its persistent journal, as after a restart. Its old
	// immutable identity remains unrelated to B.
	jobsMu.Lock()
	delete(jobs, a)
	jobsMu.Unlock()
	if st := JobState(a); !st.Exists || !st.Failed || st.Label != "A" {
		t.Fatalf("journal state %+v", st)
	}
	if !strings.Contains(strings.Join(JobLog(a, 0), " "), "A log") {
		t.Fatal("journal lost A log")
	}
	close(release)
	if st := waitJobDone(t, b); st.Failed {
		t.Fatalf("B unexpectedly failed: %+v", st)
	}
}

func TestGroupedJobWatchdogKeepsGuard(t *testing.T) {
	needBase(t)
	shrinkWatchdog(t, 60*time.Millisecond, 40*time.Millisecond)
	group := "grouped-watchdog-qa"
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	id, err := StartGroupedJobContext(context.Background(), group, "hung", func(*Job) error { <-release; return nil })
	if err != nil {
		t.Fatal(err)
	}
	if st := waitJobDone(t, id); !st.Failed {
		t.Fatal("watchdog didn't mark failure")
	}
	if _, err := StartGroupedJobContext(context.Background(), group, "too soon", func(*Job) error { return nil }); err != ErrBusy {
		t.Fatalf("watchdog released group: %v", err)
	}
	if err := StartJob(group, "legacy too soon", func(*Job) error { return nil }); err != ErrBusy {
		t.Fatalf("watchdog released legacy guard: %v", err)
	}
	close(release)
	limit := time.Now().Add(2 * time.Second)
	for time.Now().Before(limit) {
		if !GetJob(id).busy() {
			break
		}
		time.Sleep(time.Millisecond)
	}
	next, err := StartGroupedJobContext(context.Background(), group, "successor", func(*Job) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if st := waitJobDone(t, next); st.Failed {
		t.Fatal("successor failed")
	}
	if st := JobState(id); !st.Failed || !strings.Contains(st.Error, "превышено") {
		t.Fatalf("lost watchdog outcome %+v", st)
	}
}

func TestGroupedJobRetention(t *testing.T) {
	// Simulate records after the worker and journal have completed. Ensure the
	// bounded in-memory cache keeps recent terminals and never evicts a busy
	// watchdog worker or a legacy named job.
	jobsMu.Lock()
	defer jobsMu.Unlock()
	prefix := "grouped-retention-qa"
	created := []string{}
	defer func() {
		for _, name := range created {
			delete(jobs, name)
		}
	}()
	for i := 0; i < groupedJobRetain+3; i++ {
		name := fmt.Sprintf("%s-%03d", prefix, i)
		created = append(created, name)
		jobs[name] = &Job{Name: name, guard: prefix, started: time.Unix(100, int64(i)), finished: true, goroutineDone: true}
	}
	pending := prefix + "-pending"
	legacy := prefix + "-legacy"
	created = append(created, pending, legacy)
	jobs[pending] = &Job{Name: pending, guard: prefix, finished: true, timedOut: true, goroutineDone: false}
	jobs[legacy] = &Job{Name: legacy, guard: legacy, finished: true, goroutineDone: true}
	pruneGroupedJobsLocked()
	if jobs[pending] == nil || jobs[legacy] == nil {
		t.Fatal("pruned busy or legacy")
	}
	if jobs[created[0]] != nil {
		t.Fatal("old terminal retained unboundedly")
	}
	count := 0
	for _, j := range jobs {
		j.mu.Lock()
		if j.guard != j.Name && j.finished && !j.running && j.goroutineDone {
			count++
		}
		j.mu.Unlock()
	}
	if count > groupedJobRetain {
		t.Fatalf("terminal cache size %d", count)
	}
}
