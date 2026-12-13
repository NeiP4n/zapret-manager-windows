package zapret

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

// Model a successful routing publication without importing routing
// (which depends on zapret). Restore the fixture files and in-memory
// gate after each test; no policy files are written by a validator.
func publishTestPolicy(t *testing.T, policy RoutingPolicyFiles) {
	t.Helper()
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("set isolated ZM_BASE")
	}
	oldPolicy, oldFailure := appliedPolicy.Load(), routingPolicyFailure.Load()
	t.Cleanup(func() {
		appliedPolicy.Store(oldPolicy)
		routingPolicyFailure.Store(oldFailure)
	})
	for _, f := range []struct {
		path, content string
		present bool
	}{
		{ScopeHostlistPath(), policy.ScopeHost, policy.Scoped},
		{ScopeIpsetPath(), policy.ScopeIP, policy.Scoped},
		{VPNHostlistExcludePath(), policy.HostExclude, policy.HostExclude != ""},
		{ForeignExcludePath(), policy.IPExclude, true},
	} {
		path := f.path
		old, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err == nil {
				if e := app.WriteFileAtomic(path, old); e != nil { t.Error(e) }
			} else if e := os.Remove(path); e != nil && !os.IsNotExist(e) {
				t.Error(e)
			}
		})
		if f.present {
			if err := app.WriteText(path, f.content); err != nil { t.Fatal(err) }
		} else if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	if err := SealRoutingPolicy(policy); err != nil {
		t.Fatal(err)
	}
	routingPolicyFailure.Store(nil)
}

func TestColdStartAndRecoveryRequireFreshPolicy(t *testing.T) {
	if !app.Dev { t.Skip("simulation only") }
	p7State(t)
	oldSettings := app.S()
	oldPolicy, oldFailure, oldStart := appliedPolicy.Load(), routingPolicyFailure.Load(), startRoutingProcess
	t.Cleanup(func() {
		stopBoth()
		appliedPolicy.Store(oldPolicy)
		routingPolicyFailure.Store(oldFailure)
		startRoutingProcess = oldStart
		app.Update(func(s *app.Settings) { *s = oldSettings })
	})
	stopBoth()
	appliedPolicy.Store(nil)
	routingPolicyFailure.Store(nil)
	starts := 0
	startRoutingProcess = func(spec osx.ProcSpec) error {
		starts++
		return oldStart(spec)
	}
	app.Update(func(s *app.Settings) {
		s.Expert, s.DirectAll = true, false
		s.ZapretEnabled, s.Zapret2Enabled = true, true
		s.PortsTCP, s.PortsUDP = "443", "443"
	})
	const body = "--filter-tcp=443\n--hostlist=old.txt\n--dpi-desync=fake\n"
	if err := app.WriteText(bodyPath(), "--filter-tcp=80\n"); err != nil { t.Fatal(err) }
	if err := app.WriteText(body2Path(), "--filter-tcp=443 --hostlist=old.txt --lua-desync=fake\n"); err != nil { t.Fatal(err) }
	if err := app.WriteText(app.P("state", "strategy_test.backup"), body); err != nil { t.Fatal(err) }
	// Old on-disk files are not proof that this process applied a policy.
	if err := app.WriteText(app.P("state", "routing.json"), `{"traffic_mode":"vpn"}`); err != nil { t.Fatal(err) }
	if err := app.WriteText(ScopeHostlistPath(), "zap.example.com\n"); err != nil { t.Fatal(err) }
	if err := app.WriteText(ScopeIpsetPath(), ""); err != nil { t.Fatal(err) }
	if err := app.WriteText(ForeignExcludePath(), "198.18.0.1/16\n"); err != nil { t.Fatal(err) }
	// The protected domain file is deliberately missing.
	_ = os.Remove(VPNHostlistExcludePath())

	RecoverTest()
	if got := app.ReadText(bodyPath()); got != body {
		t.Fatalf("recovery did not restore strategy: %q", got)
	}
	if app.Exists(app.P("state", "strategy_test.backup")) {
		t.Fatal("successful recovery did not remove backup")
	}
	for _, restart := range []func() error{Restart, Restart2} {
		if err := restart(); !errors.Is(err, errPolicyNotApplied) {
			t.Fatalf("cold restart: %v", err)
		}
	}
	for _, enable := range []func(bool) error{SetEnabled, SetEnabled2} {
		if err := enable(true); !errors.Is(err, errPolicyNotApplied) {
			t.Fatalf("cold enable: %v", err)
		}
	}
	if starts != 0 || osx.ProcRunning(ProcName) || osx.ProcRunning(Proc2Name) {
		t.Fatal("cold recovery or API-style start launched an engine")
	}
	if app.Exists(VPNHostlistExcludePath()) {
		t.Fatal("cold checks created a missing exclusion")
	}
	// A corrupt, rather than absent, file does not authorize either.
	if err := app.WriteText(VPNHostlistExcludePath(), "wrong.example.com\n"); err != nil { t.Fatal(err) }
	if err := checkPublishedPolicy(); !errors.Is(err, errPolicyNotApplied) {
		t.Fatalf("corrupt stale file authorized cold policy: %v", err)
	}

	publishTestPolicy(t, RoutingPolicyFiles{
		Scoped: true, ScopeHost: "zap.example.com\n",
		HostExclude: "direct.example.com\n", IPExclude: "198.18.0.1/16\n",
	})
	t.Cleanup(stopBoth)
	if err := Restart(); err != nil { t.Fatal(err) }
	if err := Restart2(); err != nil { t.Fatal(err) }
	if starts != 2 || !osx.ProcRunning(ProcName) || !osx.ProcRunning(Proc2Name) {
		t.Fatal("engines did not recover after fresh policy publication")
	}
}

func TestUnpublishedPreviewDoesNotCreateExclusions(t *testing.T) {
	p1aState(t)
	oldPolicy, oldFailure := appliedPolicy.Load(), routingPolicyFailure.Load()
	defer func(){ appliedPolicy.Store(oldPolicy); routingPolicyFailure.Store(oldFailure) }()
	appliedPolicy.Store(nil)
	routingPolicyFailure.Store(nil)
	if _, err := buildArgs([]string{"--filter-tcp=443", "--dpi-desync=fake"}); err != nil {
		t.Fatal(err)
	}
	if _, err := foreignIpsetArg(); err != nil { t.Fatal(err) }
	if app.Exists(ForeignExcludePath()) || app.Exists(VPNHostlistExcludePath()) {
		t.Fatal("offline validator created routing exclusions")
	}
	if err := checkLaunchPolicy(); !errors.Is(err, errPolicyNotApplied) {
		t.Fatalf("preview authorized launch: %v", err)
	}
}

// A real harmless test subprocess (not winws) lets the supervisor
// observe a genuine exit and exercise watch -> launch. Its sole
// activity is writing a marker under the test's isolated ZM_BASE.
func TestPolicyRelaunchChild(t *testing.T) {
	exitFile := os.Getenv("ZM_TEST_RELAUNCH_EXIT")
	if exitFile == "" { t.Skip("child process only") }
	f, err := os.OpenFile(exitFile+".starts", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil { t.Fatal(err) }
	if _, err := f.WriteString("start\n"); err != nil { f.Close(); t.Fatal(err) }
	if err := f.Close(); err != nil { t.Fatal(err) }
	deadline := time.Now().Add(20*time.Second)
	for time.Now().Before(deadline) {
		if app.Exists(exitFile) { os.Exit(17) }
		time.Sleep(10*time.Millisecond)
	}
	t.Fatal("parent did not signal child exit")
}

func TestSupervisorRelaunchRejectsDamagedPolicy(t *testing.T) {
	if !app.Dev { t.Skip("uses a harmless native test subprocess, not Windows winws") }
	for _, two := range []bool{false,true} {
		name, restart := ProcName, Restart
		if two { name, restart = Proc2Name, Restart2 }
		t.Run(name, func(t *testing.T) {
			p7State(t)
			publishTestPolicy(t, RoutingPolicyFiles{
				HostExclude: "direct.example.com\n", IPExclude: "198.18.0.1/16\n",
			})
			oldSettings, oldStart := app.S(), startRoutingProcess
			t.Cleanup(func(){
				stopBoth()
				startRoutingProcess = oldStart
				app.Update(func(s *app.Settings){ *s = oldSettings })
			})
			app.Update(func(s *app.Settings){
				s.Expert, s.DirectAll = false, false
				s.ZapretEnabled, s.Zapret2Enabled = !two, two
				s.PortsTCP, s.PortsUDP = "443", "443"
			})
			if err := SaveBody([]string{"--filter-tcp=443", "--dpi-desync=fake"}); err != nil { t.Fatal(err) }
			if err := app.WriteText(body2Path(), "--filter-tcp=443 --lua-desync=fake\n"); err != nil { t.Fatal(err) }
			exe, err := filepath.Abs(os.Args[0])
			if err != nil { t.Fatal(err) }
			exitFile := filepath.Join(t.TempDir(), "exit")
			t.Setenv("ZM_TEST_RELAUNCH_EXIT", exitFile)
			startRoutingProcess = func(spec osx.ProcSpec) error {
				if spec.BeforeLaunch == nil { t.Fatal("engine omitted supervisor guard") }
				spec.Exe = exe
				spec.Args = []string{"-test.run=^TestPolicyRelaunchChild$"}
				spec.Dir = filepath.Dir(exe)
				return oldStart(spec)
			}
			if err := restart(); err != nil { t.Fatal(err) }
			deadline := time.Now().Add(5*time.Second)
			for !app.Exists(exitFile+".starts") && time.Now().Before(deadline) {
				time.Sleep(10*time.Millisecond)
			}
			if !osx.ProcRunning(name) || app.ReadText(exitFile+".starts") != "start\n" {
				t.Fatal("fixture did not start supervised child")
			}
			if two {
				if err := app.WriteText(ForeignExcludePath(), ""); err != nil { t.Fatal(err) }
			} else {
				if err := os.Remove(VPNHostlistExcludePath()); err != nil { t.Fatal(err) }
			}
			if err := app.WriteText(exitFile, "exit"); err != nil { t.Fatal(err) }
			deadline = time.Now().Add(10*time.Second)
			for time.Now().Before(deadline) {
				st := osx.ProcStatus(name)
				if !st.Running && st.Restarts >= 1 && strings.Contains(st.LastErr, "отсутствует или изменён") {
					if st.ExitCode == nil || *st.ExitCode != 17 {
						t.Fatalf("fixture did not observe a real child crash: %+v", st)
					}
					if got := app.ReadText(exitFile+".starts"); got != "start\n" {
						t.Fatalf("guard allowed a second child launch: %q", got)
					}
					return
				}
				time.Sleep(20*time.Millisecond)
			}
			t.Fatalf("supervisor did not report blocked relaunch: %+v", osx.ProcStatus(name))
		})
	}
}
