package zapret

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
)

// A user stop during the control test is a normal "stopped" outcome: no job
// failure, no raw "context canceled" in results or job log, and the original
// strategy, settings and backup marker are restored so a new test can start.
func TestStrategyTestUserCancelDuringControlIsStopped(t *testing.T) {
	oldBase, oldDev := app.Base, app.Dev
	oldPolicy, oldFailure := appliedPolicy.Load(), routingPolicyFailure.Load()
	app.Base = t.TempDir()
	app.Dev = true
	t.Cleanup(func() {
		app.Base, app.Dev = oldBase, oldDev
		appliedPolicy.Store(oldPolicy)
		routingPolicyFailure.Store(oldFailure)
		strategyTestActive.Store(false)
		app.ReloadSettings()
	})
	app.ReloadSettings()
	strategyTestActive.Store(false)
	if _, err := app.UpdateChecked(func(s *app.Settings) { s.ZapretEnabled = false; s.PortsTCP = "80"; s.PortsUDP = "443" }); err != nil {
		t.Fatal(err)
	}
	if err := app.WriteText(bodyPath(), "#original\n--filter-tcp=443\n--dpi-desync=fake\n"); err != nil {
		t.Fatal(err)
	}
	if err := app.WriteText(ForeignExcludePath(), "198.18.0.1/16\n"); err != nil {
		t.Fatal(err)
	}
	if err := SealRoutingPolicy(RoutingPolicyFiles{IPExclude: "198.18.0.1/16\n"}); err != nil {
		t.Fatal(err)
	}
	routingPolicyFailure.Store(nil)
	if err := app.WriteText(ListPath(ExcludeList), "#nochange\n"); err != nil {
		t.Fatal(err)
	}
	if err := app.WriteText(flowsealFile(), "#test1\n--filter-tcp=443\n--dpi-desync=fake\n"); err != nil {
		t.Fatal(err)
	}

	// A listener that never answers keeps the TLS probe in the control test
	// pending until the user cancellation arrives.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	done := make(chan error, 1)
	go func() {
		done <- app.RunJobSync("strategy_test", "Тест стратегий", func(j *app.Job) error {
			_, err := RunTest(j, "domain", []string{ln.Addr().String()}, "-")
			return err
		}, nil)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if strings.Contains(strings.Join(app.JobLog("strategy_test", 0), "\n"), "Контрольный тест") {
			break
		}
		if time.Now().After(deadline) {
			app.CancelJob("strategy_test")
			t.Fatal("control test did not reach the probe")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// The warm-up wait before the control probe is 500 ms; cancel after it
	// so the stop lands inside the probe itself.
	time.Sleep(650 * time.Millisecond)
	if !app.CancelJob("strategy_test") {
		t.Fatal("job was not running at cancel time")
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("cancelled test reported a job error: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancelled test did not finish")
	}

	res := LoadResults("domain")
	if res == nil || !res.Stopped {
		t.Fatalf("results not marked stopped: %+v", res)
	}
	if res.Error != "" {
		t.Fatalf("stopped test stored an error: %q", res.Error)
	}
	for _, it := range res.Items {
		if strings.Contains(strings.ToLower(it.Error), "context canceled") {
			t.Fatalf("raw cancel error in result item: %+v", it)
		}
	}
	lines := strings.Join(app.JobLog("strategy_test", 0), "\n")
	if strings.Contains(lines, "context canceled") || strings.Contains(lines, "ОШИБКА") {
		t.Fatalf("job log looks like a failure:\n%s", lines)
	}
	if !strings.Contains(lines, testStoppedMsg) {
		t.Fatalf("job log does not explain the stop:\n%s", lines)
	}
	st := app.JobState("strategy_test")
	if st.Failed || st.Running || st.Error != "" {
		t.Fatalf("job state after stop: %+v", st)
	}
	if strategyTestActive.Load() || strategyRecoveryPending() || app.Exists(strategyTestBackupPath()) {
		t.Fatal("test marker or backup was not cleared after stop")
	}
	if !strings.Contains(app.ReadText(bodyPath()), "#original") {
		t.Fatalf("original strategy not restored: %q", app.ReadText(bodyPath()))
	}
	s := app.S()
	if s.ZapretEnabled || s.PortsTCP != "80" || s.PortsUDP != "443" {
		t.Fatalf("settings not restored: %+v", s)
	}
	if err := beginStrategyTest(); err != nil {
		t.Fatalf("new test cannot start after stop: %v", err)
	}
	if err := restoreStrategyTest(nil); err != nil {
		t.Fatal(err)
	}
	strategyTestActive.Store(false)
}

func TestCancelErrorTextHidesRawGoContext(t *testing.T) {
	if got := cancelErrorText(context.Canceled); got != testStoppedMsg {
		t.Fatalf("cancel text = %q", got)
	}
	if got := cancelErrorText(nil); got != "" {
		t.Fatalf("nil text = %q", got)
	}
	if got := cancelErrorText(errors.New("другая ошибка")); got != "другая ошибка" {
		t.Fatalf("other error hidden: %q", got)
	}
}
