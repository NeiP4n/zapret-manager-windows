package app

import (
	"errors"
	"testing"
	"time"
)

// Follow-up действие джоба (1.2.2): джоб сам помечает себя действием, и оно
// доезжает до JobState — панель по нему рисует кнопку прямо в диалоге джоба.
func TestJobActionSurfacesInState(t *testing.T) {
	needBase(t)
	name := "test_action_job"
	if err := StartJob(name, "Тест действия", func(j *Job) error {
		j.SetAction("defender:zapret")
		return errors.New("бум")
	}); err != nil {
		t.Fatal(err)
	}
	st := waitJobDone(t, name)
	if !st.Failed || st.Action != "defender:zapret" {
		t.Fatalf("состояние джоба: %+v", st)
	}
}

func TestJobWithoutActionHasNone(t *testing.T) {
	needBase(t)
	name := "test_noaction_job"
	if err := StartJob(name, "Тест без действия", func(j *Job) error { return nil }); err != nil {
		t.Fatal(err)
	}
	st := waitJobDone(t, name)
	if st.Failed || st.Action != "" {
		t.Fatalf("состояние джоба: %+v", st)
	}
}

func waitJobDone(t *testing.T, name string) JobStatus {
	t.Helper()
	for i := 0; i < 100; i++ {
		if st := JobState(name); st.Exists && !st.Running {
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("джоб %s не завершился", name)
	return JobStatus{}
}
