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

// Preserve the synthetic routing state across cold-start and Direct-mode
// fixtures. p7State resets the sandbox's state directory, and these two
// tests deliberately write a persisted mode which otherwise leaks into
// later argument-builder tests. Never alter the production policy gate.
func preserveRoutingFixture(t *testing.T) {
	t.Helper()
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("set isolated ZM_BASE")
	}
	path := app.P("state", "routing.json")
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err == nil {
			if e := app.WriteFileAtomic(path, old); e != nil {
				t.Error(e)
			}
		} else if e := os.Remove(path); e != nil && !os.IsNotExist(e) {
			t.Error(e)
		}
	})
}

func TestColdStartAndRecoveryRequireFreshPolicy(t *testing.T) {
	if !app.Dev { t.Skip("simulation only") }
	preserveRoutingFixture(t)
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
	if !app.Dev {
		t.Skip("uses a harmless native test subprocess, not Windows winws")
	}
	for _, two := range []bool{false, true} {
		name := ProcName
		if two {
			name = Proc2Name
		}
		t.Run(name, func(t *testing.T) {
			p7State(t)
			policy := RoutingPolicyFiles{
				HostExclude: "direct.example.com\n",
				IPExclude:   "198.18.0.1/16\n",
			}
			publishTestPolicy(t, policy)
			oldSettings, oldStart := app.S(), startRoutingProcess
			t.Cleanup(func() {
				stopBoth()
				startRoutingProcess = oldStart
				app.Update(func(s *app.Settings) { *s = oldSettings })
			})
			app.Update(func(s *app.Settings) {
				s.Expert, s.DirectAll = true, false
				s.ZapretEnabled, s.Zapret2Enabled = true, true
				s.PortsTCP, s.PortsUDP = "443", "443"
			})
			if err := SaveBody([]string{"--filter-tcp=443", "--dpi-desync=fake"}); err != nil {
				t.Fatal(err)
			}
			if err := app.WriteText(body2Path(), "--filter-tcp=443 --lua-desync=fake\n"); err != nil {
				t.Fatal(err)
			}
			exe, err := filepath.Abs(os.Args[0])
			if err != nil {
				t.Fatal(err)
			}
			exitFile := filepath.Join(t.TempDir(), "exit")
			t.Setenv("ZM_TEST_RELAUNCH_EXIT", exitFile)
			type blockedResult struct {
				err   error
				state osx.ProcState
			}
			blocked := make(chan blockedResult, 1)
			startRoutingProcess = func(spec osx.ProcSpec) error {
				if spec.BeforeLaunch == nil || spec.OnRelaunchBlocked == nil {
					t.Fatal("engine omitted supervisor guard or rejection handler")
				}
				if spec.Name != name {
					// The peer is a simulated winws process. It must
					// be managed and running before the shared failure.
					return oldStart(spec)
				}
				// Observe the failed process before the shared handler
				// removes it, but report only after the handler returns.
				handler := spec.OnRelaunchBlocked
				spec.OnRelaunchBlocked = func(err error) {
					state := osx.ProcStatus(name)
					handler(err)
					blocked <- blockedResult{err, state}
				}
				spec.Exe = exe
				spec.Args = []string{"-test.run=^TestPolicyRelaunchChild$"}
				spec.Dir = filepath.Dir(exe)
				return oldStart(spec)
			}
			if err := Restart(); err != nil {
				t.Fatal(err)
			}
			if err := Restart2(); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(5 * time.Second)
			for !app.Exists(exitFile+".starts") && time.Now().Before(deadline) {
				time.Sleep(10 * time.Millisecond)
			}
			if !osx.ProcRunning(ProcName) || !osx.ProcRunning(Proc2Name) || app.ReadText(exitFile+".starts") != "start\n" {
				t.Fatal("fixture did not start both expert-mode engines")
			}
			if two {
				if err := app.WriteText(ForeignExcludePath(), ""); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := os.Remove(VPNHostlistExcludePath()); err != nil {
					t.Fatal(err)
				}
			}
			if err := app.WriteText(exitFile, "exit"); err != nil {
				t.Fatal(err)
			}
			select {
			case result := <-blocked:
				st := result.state
				if !errors.Is(result.err, errScopeInvalid) || !strings.Contains(result.err.Error(), "отсутствует или изменён") {
					t.Fatalf("unexpected supervisor rejection: %v", result.err)
				}
				if st.Running || st.Restarts != 1 || st.ExitCode == nil || *st.ExitCode != 17 {
					t.Fatalf("fixture did not observe a real child crash and blocked relaunch: %+v", st)
				}
			case <-time.After(12 * time.Second):
				t.Fatalf("supervisor did not finish shared failure handling: %+v", osx.ProcStatus(name))
			}
			if got := app.ReadText(exitFile+".starts"); got != "start\n" {
				t.Fatalf("guard allowed a second child launch: %q", got)
			}
			if osx.ProcStatus(ProcName).Managed || osx.ProcStatus(Proc2Name).Managed {
				t.Fatal("shared failure did not stop both managed engines")
			}
			if failure := routingPolicyFailure.Load(); failure == nil || !errors.Is(failure.err, errScopeInvalid) {
				t.Fatalf("shared failure not latched: %v", failure)
			}
			if RoutingPolicyHealthy() {
				t.Fatal("failed policy reported healthy")
			}
			if state := app.S(); !state.ZapretEnabled || !state.Zapret2Enabled {
				t.Fatal("fail-closed unexpectedly changed saved enable flags")
			}

			// Restoring the file alone must not release the failure latch.
			if err := app.WriteText(VPNHostlistExcludePath(), policy.HostExclude); err != nil {
				t.Fatal(err)
			}
			if err := app.WriteText(ForeignExcludePath(), policy.IPExclude); err != nil {
				t.Fatal(err)
			}
			startRoutingProcess = oldStart
			for _, run := range []func() error{Restart, Restart2} {
				if err := run(); !errors.Is(err, errScopeInvalid) {
					t.Fatalf("manual restart bypassed shared failure: %v", err)
				}
			}
			if osx.ProcRunning(ProcName) || osx.ProcRunning(Proc2Name) {
				t.Fatal("file repair without publication allowed start")
			}

			// Model the normal apply sequence: seal fresh lists and only
			// then release the gate. Use simulated engines for recovery.
			if err := SealRoutingPolicy(policy); err != nil {
				t.Fatal(err)
			}
			SetRoutingPolicyError(nil)
			if err := Restart(); err != nil {
				t.Fatal(err)
			}
			if err := Restart2(); err != nil {
				t.Fatal(err)
			}
			if !RoutingPolicyHealthy() || !osx.ProcRunning(ProcName) || !osx.ProcRunning(Proc2Name) {
				t.Fatal("engines did not recover after fresh policy publication")
			}
		})
	}
}

func TestObsoleteRelaunchRejectionDoesNotPoisonNewPolicy(t *testing.T) {
	p7State(t)
	policy := RoutingPolicyFiles{IPExclude: "198.18.0.1/16\n"}
	publishTestPolicy(t, policy)
	old := guardedRoutingSpec(osx.ProcSpec{}, false)
	if err := SealRoutingPolicy(policy); err != nil {
		t.Fatal(err)
	}
	SetRoutingPolicyError(nil)
	if err := old.BeforeLaunch(); !errors.Is(err, errStaleLaunchPolicy) {
		t.Fatalf("old arguments were not rejected: %v", err)
	}
	// Delayed notification of a real old-generation file failure
	// must not poison the valid replacement publication.
	old.OnRelaunchBlocked(errScopeInvalid)
	if !RoutingPolicyHealthy() || routingPolicyFailure.Load() != nil {
		t.Fatal("obsolete notification invalidated new publication")
	}
}

func TestLocalGuardRejectionDoesNotPoisonPolicy(t *testing.T) {
	p7State(t)
	publishTestPolicy(t, RoutingPolicyFiles{IPExclude: "198.18.0.1/16\n"})
	spec := guardedRoutingSpec(osx.ProcSpec{}, false)
	// Neither a local start failure nor an obsolete/disabled launch
	// constitutes damage to the shared exclusion files.
	for _, err := range []error{errors.New("local start failure"), errStaleLaunchPolicy, errScopeEmpty} {
		spec.OnRelaunchBlocked(err)
		if !RoutingPolicyHealthy() || routingPolicyFailure.Load() != nil {
			t.Fatalf("local rejection poisoned shared policy: %v", err)
		}
	}
}

func TestInitialLaunchPolicyFailureStopsPeer(t *testing.T) {
	if !app.Dev {
		t.Skip("simulation only")
	}
	for _, two := range []bool{false, true} {
		name, restart, peer := ProcName, Restart, Restart2
		if two {
			name, restart, peer = Proc2Name, Restart2, Restart
		}
		t.Run(name, func(t *testing.T) {
			p7State(t)
			publishTestPolicy(t, RoutingPolicyFiles{
				HostExclude: "direct.example.com\n",
				IPExclude: "198.18.0.1/16\n",
			})
			oldSettings, oldStart := app.S(), startRoutingProcess
			t.Cleanup(func() {
				stopBoth()
				startRoutingProcess = oldStart
				app.Update(func(s *app.Settings) { *s = oldSettings })
			})
			app.Update(func(s *app.Settings) {
				s.Expert, s.DirectAll = true, false
				s.ZapretEnabled, s.Zapret2Enabled = true, true
				s.PortsTCP, s.PortsUDP = "443", "443"
			})
			if err := SaveBody([]string{"--filter-tcp=443", "--dpi-desync=fake"}); err != nil {
				t.Fatal(err)
			}
			if err := app.WriteText(body2Path(), "--filter-tcp=443 --lua-desync=fake\n"); err != nil {
				t.Fatal(err)
			}
			if err := peer(); err != nil {
				t.Fatal(err)
			}
			peerName := Proc2Name
			if two {
				peerName = ProcName
			}
			if !osx.ProcRunning(peerName) {
				t.Fatal("peer did not start")
			}
			// Inject corruption after argument construction, immediately
			// before ProcStart runs the actual initial launch guard.
			startRoutingProcess = func(spec osx.ProcSpec) error {
				if spec.Name == name {
					if err := os.Remove(VPNHostlistExcludePath()); err != nil {
						return err
					}
				}
				return oldStart(spec)
			}
			if err := restart(); !errors.Is(err, errScopeInvalid) {
				t.Fatalf("initial guard error: %v", err)
			}
			if osx.ProcStatus(ProcName).Managed || osx.ProcStatus(Proc2Name).Managed {
				t.Fatal("initial launch policy failure did not stop peer")
			}
			if failure := routingPolicyFailure.Load(); failure == nil || !errors.Is(failure.err, errScopeInvalid) {
				t.Fatalf("initial launch failure not latched: %v", failure)
			}
		})
	}
}

func TestDirectTrafficModeRefusesEvenPublishedNonemptyScope(t *testing.T) {
	if !app.Dev {
		t.Skip("simulation only")
	}
	preserveRoutingFixture(t)
	p7State(t)
	oldSettings := app.S()
	t.Cleanup(func() {
		stopBoth()
		app.Update(func(s *app.Settings) { *s = oldSettings })
	})
	app.Update(func(s *app.Settings) {
		s.Expert, s.DirectAll = true, false
		s.ZapretEnabled, s.Zapret2Enabled = true, true
	})
	// Adversarial fixture: a matching but nonempty old publication
	// must not authorize Direct mode, even at the supervisor boundary.
	if err := app.WriteText(app.P("state", "routing.json"), `{"traffic_mode":"direct"}`); err != nil {
		t.Fatal(err)
	}
	publishTestPolicy(t, RoutingPolicyFiles{
		Scoped: true, ScopeHost: "zap.example.com\n",
		IPExclude: "198.18.0.1/16\n",
	})
	t.Cleanup(stopBoth)
	for _, two := range []bool{false, true} {
		enable, restart := SetEnabled, Restart
		if two { enable, restart = SetEnabled2, Restart2 }
		spec := guardedRoutingSpec(osx.ProcSpec{}, two)
		if err := spec.BeforeLaunch(); !errors.Is(err, errDirectTrafficMode) {
			t.Fatalf("supervisor accepted Direct mode (two=%v): %v", two, err)
		}
		if err := enable(true); !errors.Is(err, errDirectTrafficMode) {
			t.Fatalf("manual start accepted Direct mode (two=%v): %v", two, err)
		}
		if err := restart(); err != nil {
			t.Fatalf("restart must pause Direct mode (two=%v): %v", two, err)
		}
	}
	if osx.ProcRunning(ProcName) || osx.ProcRunning(Proc2Name) {
		t.Fatal("Direct mode left a contour running")
	}
	if st := app.S(); !st.ZapretEnabled || !st.Zapret2Enabled {
		t.Fatal("Direct mode changed saved preferences")
	}
}
