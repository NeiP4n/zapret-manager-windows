package app

import (
	"strings"
	"testing"
	"time"
)

// Package 1.3.3 regression tests: the job watchdog (a context-ignoring fn
// is force-finished, the panel unblocks, the name stays taken until the
// goroutine returns) and the disk journal (status survives the in-memory
// registry; interrupted records answer Interrupted with Elapsed 0).

func shrinkWatchdog(t *testing.T, limit, grace time.Duration) {
	t.Helper()
	oldL, oldLong, oldG := jobLimitDefault, jobLimitLong, jobWatchGrace
	jobLimitDefault, jobLimitLong, jobWatchGrace = limit, limit, grace
	t.Cleanup(func() { jobLimitDefault, jobLimitLong, jobWatchGrace = oldL, oldLong, oldG })
}

func resetJournal(t *testing.T) {
	t.Helper()
	journalMu.Lock()
	journalLoaded = false
	journalCache = nil
	journalMu.Unlock()
	t.Cleanup(func() {
		journalMu.Lock()
		journalLoaded = false
		journalCache = nil
		journalMu.Unlock()
	})
}

func TestWatchdogForceFinishesHungJob(t *testing.T) {
	needBase(t)
	resetJournal(t)
	shrinkWatchdog(t, 150*time.Millisecond, 100*time.Millisecond)
	name := "test_hung_job"
	release := make(chan struct{})
	if err := StartJob(name, "Висячий", func(j *Job) error {
		<-release // ignores j.Ctx() entirely — the watchdog case
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// After limit+grace the record must be force-finished as failed…
	deadline := time.Now().Add(5 * time.Second)
	var st JobStatus
	for time.Now().Before(deadline) {
		st = JobState(name)
		if st.Exists && !st.Running {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if st.Running || !st.Failed {
		t.Fatalf("hung job not force-finished: %+v", st)
	}
	if !strings.Contains(st.Error, "превышено время выполнения") {
		t.Fatalf("timeout error text: %q", st.Error)
	}
	// …the panel is not blocked…
	if _, busy := BusyJob(); busy {
		t.Fatal("BusyJob still true after force-finish")
	}
	// …but the name stays taken while the goroutine is still out.
	if err := StartJob(name, "Дубликат", func(j *Job) error { return nil }); err != ErrBusy {
		t.Fatalf("duplicate StartJob err = %v, want ErrBusy", err)
	}
	close(release)
	// Once the goroutine returns, the name frees up.
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := StartJob(name, "После", func(j *Job) error { return nil }); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("job name never freed after goroutine return")
}

func TestJobLimitForNames(t *testing.T) {
	if jobLimitFor("uninstall_all") != jobLimitLong {
		t.Error("uninstall_all must get the long budget")
	}
	if jobLimitFor("routing") != jobLimitLong {
		t.Error("routing (mihomo install) must get the long budget")
	}
	if jobLimitFor("install_zapret") != jobLimitLong || jobLimitFor("self_update") != jobLimitLong {
		t.Error("install_/self_update must get the long budget")
	}
	if jobLimitFor("strategy_set") != jobLimitDefault {
		t.Error("ordinary jobs keep the default budget")
	}
}

// The journal answers for a job the registry no longer holds (service
// restart): finished records keep their outcome and duration; a record
// with no finish is interrupted, failed, Elapsed 0.
func TestJournalStatusAfterRegistryLoss(t *testing.T) {
	needBase(t)
	resetJournal(t)
	name := "test_journal_job"
	if err := StartJob(name, "Журнальный", func(j *Job) error {
		j.Say("строка раз")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	st := waitJobDone(t, name)
	if st.Failed {
		t.Fatalf("job failed: %+v", st)
	}
	// Simulate the restart: drop the in-memory registry entry.
	jobsMu.Lock()
	delete(jobs, name)
	jobsMu.Unlock()
	js, ok := journalStatus(name)
	if !ok {
		t.Fatal("journal has no record for the finished job")
	}
	if js.Failed || js.Running || js.Interrupted {
		t.Fatalf("journal status wrong: %+v", js)
	}
	if js.Started == 0 || js.Ended < js.Started || js.Elapsed != js.Ended-js.Started {
		t.Fatalf("journal times wrong: %+v", js)
	}
	if lines, ok := journalLines(name, 0); !ok || len(lines) != 1 || lines[0] != "строка раз" {
		t.Fatalf("journal lines: %v ok=%v", lines, ok)
	}
	// JobState falls back to the journal too.
	if st2 := JobState(name); !st2.Exists || st2.Failed {
		t.Fatalf("JobState fallback: %+v", st2)
	}

	// Interrupted: a start record with no finish.
	journalUpsert(jobRecord{Name: "test_cut_job", Label: "Оборванный", Start: time.Now().Unix() - 30})
	is, ok := journalStatus("test_cut_job")
	if !ok {
		t.Fatal("no interrupted record")
	}
	if !is.Interrupted || !is.Failed || is.Elapsed != 0 {
		t.Fatalf("interrupted status wrong: %+v", is)
	}
	if !strings.Contains(is.Error, "прервано перезапуском") {
		t.Fatalf("interrupted error text: %q", is.Error)
	}
}
