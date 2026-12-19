package zapret

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
)

func TestStrategyProbeLocalEndpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			fmt.Fprint(w, "success")
		case "/forbidden":
			w.WriteHeader(http.StatusForbidden)
		case "/unavailable":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/truncated":
			w.Header().Set("Content-Length", "100")
			fmt.Fprint(w, "short")
		case "/hang":
			<-r.Context().Done()
		}
	}))
	defer srv.Close()
	dead := httptest.NewServer(http.NewServeMux())
	deadURL := dead.URL
	dead.Close()
	old := strategyProbeTimeout
	strategyProbeTimeout = 120 * time.Millisecond
	t.Cleanup(func() { strategyProbeTimeout = old })
	ts := []Target{{"ok", srv.URL + "/ok"}, {"forbidden", srv.URL + "/forbidden"}, {"unavailable", srv.URL + "/unavailable"}, {"truncated", srv.URL + "/truncated"}, {"hang", srv.URL + "/hang"}, {"dead", deadURL}}
	r := measureTargets(context.Background(), ts)
	if r.Error != "" || r.Total != 6 || r.Checked != 6 || r.OK != 1 || len(r.Fails) != 5 || r.Whys["dead"] != "ip" || r.Whys["forbidden"] != "http_403" || r.Whys["unavailable"] != "http_503" || r.Whys["hang"] != "timeout" {
		t.Fatalf("unexpected measurement: %+v", r)
	}
	if r.DurationMS < 80 || r.DurationMS > 2000 {
		t.Fatalf("timeout outside expected range: %dms", r.DurationMS)
	}
	t.Logf("HTTP reachability: checked=%d ok=%d failed=%v elapsed=%dms", r.Checked, r.OK, r.Fails, r.DurationMS)
}

func TestStrategyProbeCancellationDoesNotCountUntested(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	var targets []Target
	for i := 0; i < 32; i++ {
		targets = append(targets, Target{fmt.Sprint(i), srv.URL})
	}
	start := time.Now()
	r := measureTargets(ctx, targets)
	if r.Error == "" || r.Checked != 0 || r.OK != 0 || len(r.Fails) != 0 || r.Total != 32 {
		t.Fatalf("cancelled run misclassified: %+v", r)
	}
	if n := calls.Load(); n < 1 || n > testParallel {
		t.Fatalf("cancelled scheduler started %d requests", n)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("cancellation did not bound scheduler")
	}
	ctx2, stop := context.WithCancel(context.Background())
	stop()
	if err := waitTest(ctx2, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatalf("warmup cancellation: %v", err)
	}
}

func TestStrategyCandidateFailedWriteAndRestartCannotWin(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); fmt.Fprint(w, "ok") }))
	defer srv.Close()
	target := []Target{{"node", srv.URL}}
	failed := probeCandidate(context.Background(), "write-error", target, func() error { return errors.New("injected write failure") }, func() osx.ProcState { return osx.ProcState{Running: true, PID: 1} }, true)
	if failed.Error == "" || failed.Checked != 0 || failed.OK != 0 || calls.Load() != 0 {
		t.Fatalf("measured previous strategy: %+v", failed)
	}
	states := 0
	restarted := probeCandidate(context.Background(), "restarted", target, func() error { return nil }, func() osx.ProcState {
		states++
		return osx.ProcState{Running: true, PID: states, Restarts: states - 1}
	}, true)
	if restarted.Error == "" || restarted.Checked != 1 || restarted.OK != 0 {
		t.Fatalf("restart reported successful: %+v", restarted)
	}
	valid := probeCandidate(context.Background(), "valid", target, func() error { return nil }, func() osx.ProcState { return osx.ProcState{Running: true, PID: 1} }, true)
	res := &TestResults{Items: []RunResult{failed, restarted, valid}}
	if got := BestOf(res); got == nil || got.Name != "valid" {
		t.Fatalf("wrong leader: %+v", got)
	}
	res.Stopped = true
	if BestOf(res) != nil {
		t.Fatal("cancelled results returned a leader")
	}
}

func TestStrategyLeaderRequiresBothRechecks(t *testing.T) {
	best := RunResult{OK: 9, Total: 10, Checked: 10}
	fail := errors.New("second run unavailable")
	if score, err := verifiedLeaderScore(context.Background(), best, func() ([2]int, error) { return [2]int{8, 0}, fail }); score != 0 || !errors.Is(err, fail) {
		t.Fatalf("failed recheck accepted: %d %v", score, err)
	}
	if score, err := verifiedLeaderScore(context.Background(), best, func() ([2]int, error) { return [2]int{8, 6}, nil }); score != 6 || err != nil {
		t.Fatalf("worst-of-three: %d %v", score, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if score, err := verifiedLeaderScore(ctx, best, func() ([2]int, error) { cancel(); return [2]int{9, 9}, nil }); score != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled leader accepted: %d %v", score, err)
	}
}

func strategyTestFixture(t *testing.T) {
	t.Helper()
	old := app.Base
	app.Base = t.TempDir()
	app.ReloadSettings()
	strategyTestActive.Store(false)
	t.Cleanup(func() { strategyTestActive.Store(false); app.Base = old; app.ReloadSettings() })
	if _, err := app.UpdateChecked(func(s *app.Settings) { s.ZapretEnabled = false; s.PortsTCP = "80"; s.PortsUDP = "443" }); err != nil {
		t.Fatal(err)
	}
	if err := app.WriteText(bodyPath(), "#original\n--filter-tcp=80\n"); err != nil {
		t.Fatal(err)
	}
}

func TestStrategyRecoveryRetainsBackupOnFailureAndRestoresPreferences(t *testing.T) {
	strategyTestFixture(t)
	if err := beginStrategyTest(); err != nil {
		t.Fatal(err)
	}
	if strategyRecoveryPending() {
		t.Fatal("active owned test incorrectly blocked")
	}
	if err := app.WriteText(bodyPath(), "#temporary\n--filter-tcp=443\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.UpdateChecked(func(s *app.Settings) { s.ZapretEnabled = true; s.PortsTCP = "443"; s.PortsUDP = "5000" }); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(bodyPath()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(bodyPath(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := restoreStrategyTest(func() error { t.Fatal("restart after failed restore"); return nil }); err == nil {
		t.Fatal("failed write hidden")
	}
	if err := os.Remove(bodyPath()); err != nil {
		t.Fatal(err)
	}
	injected := errors.New("restart failure")
	if err := restoreStrategyTest(func() error { return injected }); !errors.Is(err, injected) {
		t.Fatalf("restart error hidden: %v", err)
	}
	strategyTestActive.Store(false)
	if !strategyRecoveryPending() || !app.Exists(strategyTestBackupPath()) {
		t.Fatal("failed restore removed recovery marker")
	}
	if err := beginStrategyTest(); err == nil || strategyTestActive.Load() {
		t.Fatal("new test opened orphan recovery gate")
	}
	// Cold recovery restores only data, not a process.
	if err := restoreStrategyTest(nil); err != nil {
		t.Fatal(err)
	}
	app.ReloadSettings()
	s := app.S()
	if s.ZapretEnabled || s.PortsTCP != "80" || s.PortsUDP != "443" || !strings.Contains(app.ReadText(bodyPath()), "#original") {
		t.Fatalf("preferences not restored: %+v", s)
	}
	if strategyRecoveryPending() {
		t.Fatal("successful recovery retained marker")
	}
}

func TestStrategyBackupAndCandidateWriteFailures(t *testing.T) {
	strategyTestFixture(t)
	if err := os.MkdirAll(strategyTestBackupPath(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := beginStrategyTest(); err == nil || strategyTestActive.Load() {
		t.Fatal("test began without backup")
	}
	if err := os.Remove(bodyPath()); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(bodyPath(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := applyTestCandidate(context.Background(), Block{Name: "broken", Lines: []string{"--filter-tcp=443"}}); err == nil || !strings.Contains(err.Error(), "не удалось записать стратегию") {
		t.Fatalf("candidate write error hidden: %v", err)
	}
	if app.ReadText(bodyPath()) != "" {
		t.Fatal("candidate overwrote blocked body path")
	}
}

func TestStrategyProbeHTTPStatusRedirectAndCancel(t *testing.T) {
	var external atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { external.Add(1); fmt.Fprint(w, "portal") }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			fmt.Fprint(w, "ok")
		case "/partial":
			w.WriteHeader(http.StatusPartialContent)
			fmt.Fprint(w, "data")
		case "/403":
			w.WriteHeader(http.StatusForbidden)
		case "/451":
			w.WriteHeader(http.StatusUnavailableForLegalReasons)
		case "/404":
			w.WriteHeader(http.StatusNotFound)
		case "/302":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/blocked":
			http.Redirect(w, r, "/451", http.StatusFound)
		case "/portal":
			http.Redirect(w, r, other.URL, http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/missing":
			w.WriteHeader(http.StatusFound)
		case "/hang":
			w.WriteHeader(http.StatusOK)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}
	}))
	defer srv.Close()
	for _, tc := range []struct {
		path string
		ok   bool
		why  string
	}{
		{"/ok", true, ""}, {"/partial", true, ""}, {"/403", false, "http_403"}, {"/451", false, "http_451"}, {"/404", false, "http_404"},
		{"/302", true, ""}, {"/blocked", false, "http_451"}, {"/portal", false, "redirect"}, {"/loop", false, "redirect"}, {"/missing", false, "redirect"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			ok, why := checkURL(context.Background(), srv.URL+tc.path)
			if ok != tc.ok || why != tc.why {
				t.Fatalf("got %v %q want %v %q", ok, why, tc.ok, tc.why)
			}
		})
	}
	if external.Load() != 0 {
		t.Fatal("cross-origin portal followed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if ok, why := checkURL(ctx, srv.URL+"/ok"); ok || why != "cancelled" {
		t.Fatalf("pre-cancelled probe: %v %q", ok, why)
	}
	ctx2, stop := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer stop()
	if ok, why := checkURL(ctx2, srv.URL+"/hang"); ok || why != "timeout" {
		t.Fatalf("body deadline: %v %q", ok, why)
	}
	res := measureTargets(context.Background(), []Target{{"blocked403", srv.URL + "/403"}, {"blocked451", srv.URL + "/451"}, {"portal", srv.URL + "/portal"}})
	if res.OK != 0 || res.Checked != 3 || ipdnsVerdict(res.Whys, len(res.Fails)) {
		t.Fatalf("HTTP/redirect false win or false IP verdict: %+v", res)
	}
	if BestOf(&TestResults{Items: []RunResult{res}}) != nil {
		t.Fatal("all-blocked strategy selected")
	}
}
