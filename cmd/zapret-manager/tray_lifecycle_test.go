package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/ctl"
)

func TestTrayExecutableReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manager.exe")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	original, err := trayExecutableIdentity(path)
	if err != nil {
		t.Fatal(err)
	}
	if trayExecutableChanged(original, path) {
		t.Fatal("unchanged executable detected")
	}
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if trayExecutableChanged(original, path) {
		t.Fatal("missing path is a transient replacement")
	}
	if err := os.WriteFile(path, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, original.ModTime(), original.ModTime()); err != nil {
		t.Fatal(err)
	}
	if !trayExecutableChanged(original, path) {
		t.Fatal("same-size same-timestamp replacement missed")
	}
}

func TestTrayHostProbe(t *testing.T) {
	for _, tc := range []struct {
		state string
		calls int
		up    bool
	}{
		{"running", 0, false}, {"2", 0, false}, {"3", 1, true}, {"stopped", 1, true}, {"unknown", 1, true},
	} {
		t.Run(tc.state, func(t *testing.T) {
			calls := 0
			state, up := trayHostProbe(func() string { return tc.state }, ctl.SvcAliveClass, func() bool { calls++; return true })
			if state != tc.state || up != tc.up || calls != tc.calls {
				t.Fatalf("state=%q up=%v calls=%d", state, up, calls)
			}
		})
	}
}

func TestWaitHostExit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	calls := 0
	if err := waitHostExit(ctx, 123, func(pid int) bool {
		if pid != 123 {
			t.Fatal(pid)
		}
		calls++
		return calls < 3
	}, time.Millisecond); err != nil || calls != 3 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
	if err := waitHostExit(ctx, 0, func(int) bool { t.Fatal("invalid pid queried"); return false }, 0); err == nil {
		t.Fatal("invalid pid accepted")
	}
	deadline, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	if err := waitHostExit(deadline, 123, func(int) bool { return true }, time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline, got %v", err)
	}
}

func TestExplicitHostModeSkipsSCM(t *testing.T) {
	for _, mode := range []string{"console", "service"} {
		if got := resolveHostModeLazy(mode, func() svcFacts { t.Fatal("SCM queried for explicit mode"); return svcFacts{} }); got != mode {
			t.Fatal(got)
		}
	}
	calls := 0
	if got := resolveHostModeLazy("", func() svcFacts { calls++; return svcFacts{} }); got != "console" || calls != 1 {
		t.Fatalf("mode=%s calls=%d", got, calls)
	}
}

// Synthetic 2ms panel latency; no networking. Compare old unconditional
// polling with the new SCM short-circuit using the same stub.
func BenchmarkTrayHealthyProbe(b *testing.B) {
	state := func() string { return "running" }
	panel := func() bool { time.Sleep(2 * time.Millisecond); return true }
	b.Run("previous", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_ = state()
			_ = panel()
		}
	})
	b.Run("current", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_, _ = trayHostProbe(state, ctl.SvcAliveClass, panel)
		}
	})
}

func BenchmarkExplicitHostMode(b *testing.B) {
	facts := func() svcFacts { time.Sleep(2 * time.Millisecond); return svcFacts{} }
	b.Run("previous", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_ = resolveHostMode("service", facts())
		}
	})
	b.Run("current", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_ = resolveHostModeLazy("service", facts)
		}
	})
}

func TestTrayCacheIdentityTracksArt(t *testing.T) {
	a := trayCacheIdentity("1.3.20", []byte("classic"), []byte("blue"), []byte("gray"))
	if a != trayCacheIdentity("1.3.20", []byte("classic"), []byte("blue"), []byte("gray")) {
		t.Fatal("unstable cache key")
	}
	for _, b := range []string{
		trayCacheIdentity("1.3.20", []byte("new classic"), []byte("blue"), []byte("gray")),
		trayCacheIdentity("1.3.20", []byte("classic"), []byte("new blue"), []byte("gray")),
		trayCacheIdentity("1.3.20", []byte("classic"), []byte("blue"), []byte("new gray")),
		trayCacheIdentity("1.3.21", []byte("classic"), []byte("blue"), []byte("gray")),
	} {
		if a == b {
			t.Fatal("cache key ignored change")
		}
	}
}

func TestTrayAssetsMatch(t *testing.T) {
	image := []byte("PE fixture old-classic old-blue old-gray")
	if !trayAssetsMatch(image, []byte("old-classic"), []byte("old-blue"), []byte("old-gray")) {
		t.Fatal("matching assets not recognized")
	}
	if trayAssetsMatch(image, []byte("old-classic"), []byte("new-blue"), []byte("old-gray")) {
		t.Fatal("stale color variant accepted")
	}
	if trayAssetsMatch(image, nil) || trayAssetsMatch(image) {
		t.Fatal("empty assets accepted")
	}
}

func TestObserveTrayExecutableInvalidRetainsBaseline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manager.exe")
	if err := os.WriteFile(path, []byte("not a manager build"), 0600); err != nil {
		t.Fatal(err)
	}
	identity, err := trayExecutableIdentity(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	obs, err := observeTrayExecutable(identity, path, false, []byte("art"))
	if err == nil || obs.identity != identity || obs.replaced {
		t.Fatalf("invalid replacement accepted: %+v, %v", obs, err)
	}
	obs, err = observeTrayExecutable(nil, path, false, []byte("art"))
	if err == nil || obs.identity != nil || obs.replaced {
		t.Fatalf("invalid startup baseline accepted: %+v, %v", obs, err)
	}
}

func TestRequestTrayHandoff(t *testing.T) {
	failure := errors.New("spawn failed")
	for _, tc := range []struct {
		name            string
		replaced, alive bool
		err             error
		want            bool
		calls           int
	}{
		{"same executable", false, true, nil, false, 0},
		{"host down", true, false, nil, false, 0},
		{"failed launch retains icon", true, true, failure, false, 1},
		{"started successor", true, true, nil, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			got, err := requestTrayHandoff(tc.replaced, tc.alive, func() error { calls++; return tc.err })
			if got != tc.want || calls != tc.calls || !errors.Is(err, tc.err) {
				t.Fatalf("handoff=%v calls=%d err=%v", got, calls, err)
			}
		})
	}
}
