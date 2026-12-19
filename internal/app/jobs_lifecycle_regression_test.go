package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestRunJobSyncTerminalOutcome(t *testing.T) {
	needBase(t)
	failure := errors.New("injected failure")
	for _, tc := range []struct {
		name string
		fn   func(*Job) error
		want error
		text string
	}{
		{"success", func(j *Job) error { j.Say("work completed"); return nil }, nil, "work completed"},
		{"error", func(j *Job) error { return failure }, failure, "injected failure"},
		{"panic", func(j *Job) error { panic("injected panic") }, nil, "injected panic"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := "sync-terminal-" + tc.name
			done := make(chan error, 1)
			var lines []string
			go func() { done <- RunJobSync(name, tc.name, tc.fn, func(l string) { lines = append(lines, l) }) }()
			select {
			case err := <-done:
				if tc.name == "success" && err != nil {
					t.Fatal(err)
				}
				if tc.want != nil && !errors.Is(err, tc.want) {
					t.Fatalf("lost original error: %v", err)
				}
				if tc.name == "panic" && (err == nil || !strings.Contains(err.Error(), tc.text)) {
					t.Fatalf("panic result: %v", err)
				}
				if !strings.Contains(strings.Join(lines, " "), tc.text) {
					t.Fatalf("missing terminal log: %v", lines)
				}
				if st := JobState(name); st.Running || st.Failed != (tc.name != "success") {
					t.Fatalf("inconsistent status: %+v", st)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("synchronous waiter never received terminal result")
			}
		})
	}
}

func TestRunJobSyncWatchdogAndNameReservation(t *testing.T) {
	needBase(t)
	shrinkWatchdog(t, 60*time.Millisecond, 40*time.Millisecond)
	name := "sync-watchdog-regression"
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	done := make(chan error, 1)
	go func() { done <- RunJobSync(name, "hung", func(j *Job) error { <-release; return nil }, nil) }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "превышено время выполнения") {
			t.Fatalf("watchdog result: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("sync waiter blocked after watchdog")
	}
	old := GetJob(name)
	if old == nil || !old.busy() {
		t.Fatal("hung worker no longer reserves its name")
	}
	if err := StartJob(name, "duplicate", func(*Job) error { return nil }); err != ErrBusy {
		t.Fatalf("duplicate: %v", err)
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for old.busy() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if old.busy() {
		t.Fatal("name did not become available")
	}
	if err := RunJobSync(name, "successor", func(j *Job) error { j.Say("new"); return nil }, nil); err != nil {
		t.Fatal(err)
	}
	if st := JobState(name); st.Failed || st.Running || st.Label != "successor" {
		t.Fatalf("late worker changed successor: %+v", st)
	}
}

func TestJobFinishReservesNameUntilJournalPublished(t *testing.T) {
	needBase(t)
	name := "journal-order-regression"
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	if err := StartJob(name, "old", func(*Job) error { <-release; return errors.New("old failure") }); err != nil {
		t.Fatal(err)
	}
	old := GetJob(name)
	// Stall the durable finish after its terminal outcome is claimed.
	journalMu.Lock()
	locked := true
	defer func() {
		if locked {
			journalMu.Unlock()
		}
	}()
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for {
		old.mu.Lock()
		claimed := old.finished
		old.mu.Unlock()
		if claimed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("job never reached terminal claim")
		}
		time.Sleep(time.Millisecond)
	}
	if !old.busy() || !JobState(name).Running {
		t.Fatal("name released before durable journal finish")
	}
	select {
	case <-old.doneCh:
		t.Fatal("completion signaled before journal finish")
	default:
	}
	if err := StartJob(name, "too early", func(*Job) error { return nil }); err != ErrBusy {
		t.Fatalf("same-name start: %v", err)
	}
	journalMu.Unlock()
	locked = false
	select {
	case <-old.doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("old finish stalled")
	}
	if err := RunJobSync(name, "new", func(j *Job) error { j.Say("new only"); return nil }, nil); err != nil {
		t.Fatal(err)
	}
	// Reload the actual persisted journal, not just its memory cache.
	journalMu.Lock()
	journalLoaded = false
	journalCache = nil
	journalMu.Unlock()
	rec, ok := journalGet(name)
	if !ok || rec.Label != "new" || rec.Failed || rec.Finish == 0 || len(rec.Lines) != 1 || rec.Lines[0] != "new only" {
		t.Fatalf("journal overwritten by previous completion: %+v", rec)
	}
}

func TestJobLogNegativeOffset(t *testing.T) {
	needBase(t)
	name := "negative-log-offset"
	if err := RunJobSync(name, "log", func(j *Job) error { j.Say("first"); j.Say("second"); return nil }, nil); err != nil {
		t.Fatal(err)
	}
	check := func(stage string) {
		t.Helper()
		for _, from := range []int{-1, -100, 0, 1, 2, 100} {
			got := JobLog(name, from)
			want := []string{"first", "second"}
			if from > 0 && from < len(want) {
				want = want[from:]
			} else if from >= len(want) {
				want = nil
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("%s from=%d got=%v want=%v", stage, from, got, want)
			}
		}
	}
	check("live")
	jobsMu.Lock()
	delete(jobs, name)
	jobsMu.Unlock()
	check("journal")
}
