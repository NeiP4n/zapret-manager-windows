package zapret

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

func TestScopeAllPositiveSelectors(t *testing.T) {
	in := []string{"--filter-tcp=443", "--hostlist=old1", "--hostlist=old2", "--hostlist-domains=old3",
		"--hostlist-auto=old4", "--hostlist-auto-fail-threshold=3", "--ipset=old5", "--ipset=old6",
		"--ipset-ip=192.0.2.1", "--hostlist-exclude=user", "--ipset-exclude=userips", "--dpi-desync=fake"}
	got := scopeSections(in, "HL", "IP")
	out := strings.Join(got, " ")
	if strings.Contains(out, "old") || strings.Contains(out, "--hostlist-auto") || strings.Contains(out, "192.0.2.1") {
		t.Fatalf("foreign positive selector survived: %v", got)
	}
	if strings.Count(out, "--hostlist=HL") != 1 || strings.Count(out, "--ipset=IP") != 1 || strings.Count(out, "--new") != 1 {
		t.Fatalf("scope must be a union of profiles: %v", got)
	}
	if strings.Count(out, "--hostlist-exclude=user") != 2 || strings.Count(out, "--ipset-exclude=userips") != 2 {
		t.Fatalf("custom exclusions lost: %v", got)
	}
}

func TestPersistedScopedModeMissingFiles(t *testing.T) {
	scopeTestBase(t)
	path := app.P("state", "routing.json")
	old, readErr := os.ReadFile(path)
	if readErr != nil && !os.IsNotExist(readErr) {
		t.Fatal(readErr)
	}
	defer func() {
		if readErr == nil {
			_ = app.WriteFileAtomic(path, old)
		} else {
			_ = os.Remove(path)
		}
	}()
	for _, mode := range []string{"vpn", "direct"} {
		if err := app.WriteText(path, `{"traffic_mode":"`+mode+`"}`); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(checkScope(), errScopeInvalid) {
			t.Fatalf("%s missing scope must refuse", mode)
		}
		if err := app.WriteText(ScopeHostlistPath(), "example.com\n"); err != nil {
			t.Fatal(err)
		}
		if !errors.Is(checkScope(), errScopeInvalid) {
			t.Fatalf("%s partial scope must refuse", mode)
		}
		if err := app.WriteText(ScopeIpsetPath(), ""); err != nil {
			t.Fatal(err)
		}
		if err := checkScope(); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(ScopeHostlistPath())
		_ = os.Remove(ScopeIpsetPath())
	}
}

func TestPolicyFailureBlocksBothBuilders(t *testing.T) {
	scopeTestBase(t)
	want := errors.New("injected policy write failure")
	routingPolicyFailure.Store(&policyFailure{err: want})
	defer routingPolicyFailure.Store(nil)
	if !errors.Is(checkScope(), want) {
		t.Fatal("manual enable gate did not refuse")
	}
	if _, err := buildArgs([]string{"--filter-tcp=443 --hostlist=x --dpi-desync=fake"}); !errors.Is(err, want) {
		t.Fatalf("winws: %v", err)
	}
	if _, err := build2Args(); !errors.Is(err, want) {
		t.Fatalf("winws2: %v", err)
	}
}

func TestSavedEnabledConflictAndDisable(t *testing.T) {
	scopeTestBase(t)
	if !app.Dev {
		t.Skip("simulation only: no Windows processes")
	}
	old := app.S()
	defer app.Update(func(s *app.Settings) { *s = old })
	defer SetRoutingPolicyError(nil)
	defer stopBoth()
	stopBoth()
	for _, two := range []bool{false, true} {
		app.Update(func(s *app.Settings) {
			s.DirectAll, s.Expert = false, false
			s.ZapretEnabled, s.Zapret2Enabled = !two, two
		})
		other := SetEnabled2
		disable := SetEnabled
		if two {
			other, disable = SetEnabled, SetEnabled2
		}
		if err := other(true); !errors.Is(err, errSavedConflict) {
			t.Fatalf("other engine must refuse even with no running process: %v", err)
		}
		if s := app.S(); s.ZapretEnabled != !two || s.Zapret2Enabled != two {
			t.Fatalf("conflicting preference persisted: %+v", s)
		}
		if err := disable(false); err != nil {
			t.Fatal(err)
		}
		if s := app.S(); s.ZapretEnabled || s.Zapret2Enabled {
			t.Fatal("disable must clear saved state even when stopped")
		}
	}
	app.Update(func(s *app.Settings) {
		s.Expert, s.ZapretEnabled, s.Zapret2Enabled = false, true, true
	})
	for _, restart := range []func() error{Restart, Restart2} {
		if err := restart(); !errors.Is(err, errSavedConflict) {
			t.Fatalf("persisted conflict must refuse restart: %v", err)
		}
	}
	if osx.ProcRunning(ProcName) || osx.ProcRunning(Proc2Name) {
		t.Fatal("conflicting processes running")
	}
}

func TestEngineStartErrorIsLocalAndRecoverable(t *testing.T) {
	if !app.Dev { t.Skip("simulation only") }
	p7State(t)
	scopeTestBase(t)
	oldSettings := app.S()
	oldStart := startRoutingProcess
	oldPolicy := appliedPolicy.Load()
	defer func(){
		stopBoth()
		startRoutingProcess = oldStart
		appliedPolicy.Store(oldPolicy)
		SetRoutingPolicyError(nil)
		app.Update(func(s *app.Settings){ *s = oldSettings })
	}()
	appliedPolicy.Store(nil)
	SetRoutingPolicyError(nil)
	publishTestPolicy(t, RoutingPolicyFiles{IPExclude: "198.18.0.1/16\n"})
	app.Update(func(s *app.Settings) {
		s.Expert, s.DirectAll = true, false
		s.ZapretEnabled, s.Zapret2Enabled = true, true
		s.PortsTCP, s.PortsUDP = "443", "443"
	})
	if err := app.WriteText(body2Path(), "--filter-tcp=443 --lua-desync=fake\n"); err != nil { t.Fatal(err) }
	if err := SaveBody([]string{"--filter-tcp=443", "--dpi-desync=fake"}); err != nil { t.Fatal(err) }

	// The second contour is already running. A startup failure of
	// the first must not stop it or poison the shared policy.
	if err := Restart2(); err != nil { t.Fatal(err) }
	if !osx.ProcRunning(Proc2Name) { t.Fatal("second contour did not start") }
	want := errors.New("injected process start failure")
	startRoutingProcess = func(spec osx.ProcSpec) error {
		if spec.Name == ProcName { return want }
		return oldStart(spec)
	}
	if err := Restart(); !errors.Is(err, want) { t.Fatalf("start error: %v", err) }
	if osx.ProcRunning(ProcName) || !osx.ProcRunning(Proc2Name) { t.Fatal("engine-local failure affected the other contour") }
	startRoutingProcess = oldStart
	if err := Restart(); err != nil || !osx.ProcRunning(ProcName) { t.Fatalf("restart after repair: %v", err) }
	startRoutingProcess = func(spec osx.ProcSpec) error {
		if spec.Name == Proc2Name { return want }
		return oldStart(spec)
	}
	if err := Restart2(); !errors.Is(err, want) { t.Fatalf("second start error: %v", err) }
	if !osx.ProcRunning(ProcName) || osx.ProcRunning(Proc2Name) { t.Fatal("second contour failure affected the first") }
	startRoutingProcess = oldStart
	if err := Restart2(); err != nil || !osx.ProcRunning(Proc2Name) { t.Fatalf("second restart after repair: %v", err) }
}
