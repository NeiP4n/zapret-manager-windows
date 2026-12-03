package app

import (
	"os"
	"testing"
	"time"
)

// The 1.3.5 host plumbing: running.lock roundtrip and the bulk job
// cancellation core.Shutdown performs as its first step.

func TestRunLockRoundtrip(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет lock в app.Base")
	}
	EnsureDirs()
	ClearRunLock()
	if _, ok := ReadRunLock(); ok {
		t.Fatal("lock существует до записи")
	}
	WriteRunLock()
	rec, ok := ReadRunLock()
	if !ok {
		t.Fatal("lock не прочитался после записи")
	}
	if rec.PID != os.Getpid() {
		t.Fatalf("pid в lock = %d, ожидался %d", rec.PID, os.Getpid())
	}
	if rec.Started <= 0 {
		t.Fatal("время старта в lock не записано")
	}
	ClearRunLock()
	if _, ok := ReadRunLock(); ok {
		t.Fatal("lock остался после ClearRunLock")
	}
}

func TestCancelAllJobs(t *testing.T) {
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("нужен ZM_BASE: тест пишет журнал джобов в app.Base")
	}
	EnsureDirs()
	started := make(chan struct{})
	err := StartJob("test_cancel_all", "Тест массовой отмены", func(j *Job) error {
		close(started)
		<-j.Ctx().Done() // a cooperative job: ends on cancellation
		return nil
	})
	if err != nil {
		t.Fatalf("StartJob: %v", err)
	}
	<-started
	if n := CancelAllJobs(); n < 1 {
		t.Fatalf("CancelAllJobs отменил %d джобов, ожидался минимум 1", n)
	}
	deadline := time.Now().Add(5 * time.Second)
	for JobState("test_cancel_all").Running {
		if time.Now().After(deadline) {
			t.Fatal("джоб не завершился после CancelAllJobs")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// A finished job is not counted again.
	if n := CancelAllJobs(); n != 0 {
		t.Fatalf("повторный CancelAllJobs отменил %d завершённых джобов", n)
	}
}
