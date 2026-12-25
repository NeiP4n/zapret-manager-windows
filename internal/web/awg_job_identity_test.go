package web

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/awg"
)

func awgTestJob(t *testing.T, label string, fn func(*app.Job) error) string {
	t.Helper()
	r, err := awgMutation(context.Background(), label, fn)
	if err != nil {
		t.Fatal(err)
	}
	return r.(M)["job"].(string)
}
func awgTestTerminal(t *testing.T, id string) app.JobStatus {
	t.Helper()
	limit := time.Now().Add(2 * time.Second)
	for time.Now().Before(limit) {
		s := app.JobState(id)
		if s.Exists && !s.Running {
			return s
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("job %s didn't finish", id)
	return app.JobStatus{}
}
func TestAWGIdentityLatePoll(t *testing.T) {
	old := app.Base
	app.Base = t.TempDir()
	app.ReloadSettings()
	t.Cleanup(func() { app.Base = old; app.ReloadSettings() })
	registerAll()
	a := awgTestJob(t, "A failed", func(j *app.Job) error { j.Say("A log"); return errors.New("A error") })
	if s := awgTestTerminal(t, a); !s.Failed {
		t.Fatal("A should fail")
	}
	b := awgTestJob(t, "B success", func(j *app.Job) error { j.Say("B log"); return nil })
	if s := awgTestTerminal(t, b); s.Failed {
		t.Fatal("B should succeed")
	}
	r, err := routes["log_tail"](context.Background(), Args{"job": a, "from": 0})
	if err != nil {
		t.Fatal(err)
	}
	s := r.(M)["state"].(app.JobStatus)
	lines := strings.Join(r.(M)["lines"].([]string), " ")
	st, err := routes["job_status"](context.Background(), Args{"job": a})
	if err != nil {
		t.Fatal(err)
	}
	if a == b || !s.Failed || s.Label != "A failed" || !strings.Contains(lines, "A log") || strings.Contains(lines, "B log") || !st.(app.JobStatus).Failed {
		t.Fatalf("stale A resolved incorrectly: A=%q B=%q state=%+v logs=%q", a, b, s, lines)
	}
}
func TestAWGIdentityLateCancel(t *testing.T) {
	old := app.Base
	app.Base = t.TempDir()
	app.ReloadSettings()
	t.Cleanup(func() { app.Base = old; app.ReloadSettings() })
	registerAll()
	a := awgTestJob(t, "A failed", func(*app.Job) error { return errors.New("A error") })
	awgTestTerminal(t, a)
	entered, release := make(chan struct{}), make(chan struct{})
	b := awgTestJob(t, "B pending", func(j *app.Job) error {
		close(entered)
		select {
		case <-j.Ctx().Done():
			return j.Ctx().Err()
		case <-release:
			return nil
		}
	})
	<-entered
	r, err := routes["jobs_cancel"](context.Background(), Args{"job": a})
	if err != nil {
		close(release)
		awgTestTerminal(t, b)
		t.Fatal(err)
	}
	staleCancelled := r.(M)["ok"].(bool)
	groupResult, groupErr := routes["jobs_cancel"](context.Background(), Args{"job": awg.MutationJob})
	groupCancelled := groupErr == nil && groupResult.(M)["ok"].(bool)
	close(release)
	s := awgTestTerminal(t, b)
	if a == b || staleCancelled || groupCancelled || groupErr != nil || s.Failed || s.Label != "B pending" {
		t.Fatalf("stale A cancellation affected B: A=%q B=%q cancelled=%v group_cancel=%v state=%+v", a, b, staleCancelled, groupCancelled, s)
	}
}
