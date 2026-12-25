package web

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/zapretmanager/zmwin/internal/app"
	"github.com/zapretmanager/zmwin/internal/osx"
	"github.com/zapretmanager/zmwin/internal/routing"
	"github.com/zapretmanager/zmwin/internal/zapret"
)

// Exercise the registered API and its asynchronous job, with the real
// SetTrafficMode/Restart/argument builders and the simulated supervisor.
// Never launch a Windows executable or change a live network in this test.
func TestTrafficModeApplyAndRestartFailures(t *testing.T) {
	if !app.Dev {
		t.Skip("simulation only; Windows packet-path smoke is separate")
	}
	if os.Getenv("ZM_BASE") == "" {
		t.Skip("set isolated ZM_BASE")
	}
	oldSettings := app.S()
	srv, tok := setupPanel(t)
	t.Cleanup(func() {
		osx.ProcStop(zapret.ProcName)
		osx.ProcStop(zapret.Proc2Name)
		osx.ProcStop("mihomo")
		zapret.SetRoutingPolicyError(nil)
		app.Update(func(s *app.Settings) { *s = oldSettings })
	})
	routingPath := app.P("state", "routing.json")
	body1, body2 := app.P("state", "strategy.txt"), app.P("state", "strategy2.txt")
	cachePath := app.P("state", "vpn", "policy-api-test.json")
	mihomoConfig := app.P("tools", "mihomo", "config.json")
	for _, path := range []string{routingPath, body1, body2, cachePath, mihomoConfig,
		zapret.ScopeHostlistPath(), zapret.ScopeIpsetPath(), zapret.ForeignExcludePath(),
		zapret.VPNHostlistExcludePath(), app.P("state", "foreignvpn.json"),
		app.P("state", "zapret2_ports.json")} {
		path := path
		b, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err == nil {
				if e := app.WriteFileAtomic(path, b); e != nil { t.Error(e) }
			} else if e := os.Remove(path); e != nil && !os.IsNotExist(e) {
				t.Error(e)
			}
		})
	}
	write := func(path, body string) {
		t.Helper()
		if err := app.WriteText(path, body); err != nil {
			t.Fatal(err)
		}
	}
	modeJob := func(mode string) app.JobStatus {
		t.Helper()
		resp, out := post(t, srv, tok, "vpn_traffic_mode", `{"mode":"`+mode+`"}`, true)
		if resp.StatusCode != http.StatusOK || out["job"] != "routing" {
			t.Fatalf("mode %s: HTTP %d: %v", mode, resp.StatusCode, out)
		}
		deadline := time.Now().Add(20 * time.Second)
		for time.Now().Before(deadline) {
			st := app.JobState("routing")
			if st.Exists && !st.Running {
				return st
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("routing job did not finish")
		return app.JobStatus{}
	}
	assertStopped := func() {
		t.Helper()
		if osx.ProcRunning(zapret.ProcName) || osx.ProcRunning(zapret.Proc2Name) {
			t.Fatal("old wide strategy survived failed policy apply")
		}
	}

	for _, two := range []bool{false, true} {
		zapret.SetRoutingPolicyError(nil)
		app.Update(func(s *app.Settings) {
			s.DirectAll, s.Expert = false, false
			s.ZapretEnabled, s.Zapret2Enabled = !two, two
			s.PortsTCP, s.PortsUDP = "443", "443"
		})
		c := routing.Config{TrafficMode: routing.TrafficModeZapret, DNSMode: "fake-ip", Version: "test-simulation"}
		c.VPN.Enabled = true
		c.VPN.Subs = []routing.VPNSub{{ID: "policy-api-test", Name: "fixture", Enabled: true}}
		c.VPN.Buckets = routing.VPNBuckets{Zapret: "zap.example.com", Direct: "direct.example.com", VPN: "vpn.example.com\nzap.example.com"}
		write(cachePath, `{"nodes":[{"name":"fixture","proxy":{"type":"vless","server":"192.0.2.99","port":443,"uuid":"11111111-2222-3333-4444-555555555555"}}]}`)
		if err := app.NewKV("routing").Save(&c); err != nil { t.Fatal(err) }
		write(body1, "--filter-tcp=443 --hostlist=old.txt --dpi-desync=fake\n")
		write(body2, "--filter-tcp=443 --hostlist=old.txt --lua-desync=fake\n")
		proc, body := zapret.ProcName, body1
		if two { proc, body = zapret.Proc2Name, body2 }

		// A complete mode switch must preserve the saved enable flag and
		// start the corresponding engine on the freshly written scope.
		if st := modeJob(routing.TrafficModeVPN); st.Failed {
			t.Fatalf("valid VPN mode (two=%v): %s", two, st.Error)
		}
		if !osx.ProcRunning(proc) {
			t.Fatalf("enabled engine not restarted (two=%v)", two)
		}
		if !osx.ProcRunning("mihomo") {
			t.Fatal("test did not reach simulated mihomo startup")
		}
		cfgText := app.ReadText(mihomoConfig)
		if !strings.Contains(cfgText, "MATCH,VPN") {
			t.Fatal("test did not reach VPN default config generation")
		}
		early := strings.Index(cfgText, "DOMAIN-SUFFIX,zap.example.com,DIRECT")
		vpn := strings.Index(cfgText, "DOMAIN-SUFFIX,zap.example.com,VPN")
		if early < 0 || vpn < 0 || early >= vpn {
			t.Fatalf("explicit Zapret destination did not precede VPN: %s", cfgText)
		}
		if got := app.ReadText(zapret.VPNHostlistExcludePath()); got != "direct.example.com\nvpn.example.com\n" {
			t.Fatalf("overlapping VPN exclusion vetoes Zapret or unrelated protection was lost: %q", got)
		}
		if got := app.ReadText(zapret.ScopeHostlistPath()); got != "zap.example.com\n" {
			t.Fatalf("unexpected scope: %q", got)
		}

		// Losing a required exclusion after a successful apply is a
		// shared policy failure, not a lawful empty list.
		restart := zapret.Restart
		if two { restart = zapret.Restart2 }
		if err := os.Remove(zapret.VPNHostlistExcludePath()); err != nil { t.Fatal(err) }
		if err := restart(); err == nil {
			t.Fatal("restart accepted a missing required exclusion")
		}
		assertStopped()
		if st := modeJob(routing.TrafficModeVPN); st.Failed || !osx.ProcRunning(proc) {
			t.Fatalf("reapply must rebuild exclusions: %+v", st)
		}
		write(zapret.VPNHostlistExcludePath(), "wrong.example.com\n")
		if err := restart(); err == nil {
			t.Fatal("restart accepted corrupted exclusions")
		}
		assertStopped()
		if st := modeJob(routing.TrafficModeVPN); st.Failed || !osx.ProcRunning(proc) {
			t.Fatalf("reapply must recover corrupted exclusions: %+v", st)
		}

		// Empty scope pauses, preserves enablement, and is successful.
		c = routing.Load()
		c.VPN.Buckets.Zapret = ""
		if err := app.NewKV("routing").Save(&c); err != nil { t.Fatal(err) }
		if st := modeJob(routing.TrafficModeDirect); st.Failed {
			t.Fatalf("empty scope is a normal pause: %+v", st)
		}
		assertStopped()
		if st := app.S(); st.ZapretEnabled != !two || st.Zapret2Enabled != two {
			t.Fatal("pause changed saved enablement")
		}
		c = routing.Load()
		c.VPN.Buckets.Zapret = "zap.example.com"
		if err := app.NewKV("routing").Save(&c); err != nil { t.Fatal(err) }
		if st := modeJob(routing.TrafficModeVPN); st.Failed || !osx.ProcRunning(proc) {
			t.Fatalf("refill scope must resume: %+v", st)
		}

		// Direct overrides a nonempty Zapret bucket, preserving the
		// saved preference without admitting either a manual or auto start.
		if st := modeJob(routing.TrafficModeDirect); st.Failed {
			t.Fatalf("Direct with nonempty bucket must pause: %+v", st)
		}
		assertStopped()
		if got := app.ReadText(zapret.ScopeHostlistPath()); got != "" {
			t.Fatalf("Direct retained positive scope: %q", got)
		}
		if st := app.S(); st.ZapretEnabled != !two || st.Zapret2Enabled != two {
			t.Fatal("Direct reset preference")
		}
		enable := zapret.SetEnabled
		if two { enable = zapret.SetEnabled2 }
		if err := enable(true); err == nil {
			t.Fatal("manual start bypassed Direct")
		}
		if err := restart(); err != nil {
			t.Fatalf("automatic Direct pause must be successful: %v", err)
		}
		assertStopped()
		if st := modeJob(routing.TrafficModeVPN); st.Failed || !osx.ProcRunning(proc) {
			t.Fatalf("VPN must restore a valid scoped preference: %+v", st)
		}

		// In the simulated (non-Windows) API path, a read-only regular
		// file does not prevent an atomic rename. Replacing the scope
		// with a directory reliably fails the policy read, not earlier
		// config persistence. Restore the exact stale scope before
		// asserting the failed-policy launch gate. The true write
		// failure with retained bytes is covered by routing's unit test.
		c = routing.Load()
		c.VPN.Buckets.Zapret = "new.example.com"
		if err := app.NewKV("routing").Save(&c); err != nil { t.Fatal(err) }
		block := zapret.ScopeHostlistPath()
		stale, err := os.ReadFile(block)
		if err != nil { t.Fatal(err) }
		if err := os.Remove(block); err != nil { t.Fatal(err) }
		restored := false
		restoreScope := func() {
			if restored { return }
			if err := os.Remove(block); err != nil && !os.IsNotExist(err) { t.Error(err); return }
			if err := app.WriteFileAtomic(block, stale); err != nil { t.Error(err); return }
			restored = true
		}
		t.Cleanup(restoreScope)
		if err := os.Mkdir(block, 0700); err != nil { t.Fatal(err) }
		st := modeJob(routing.TrafficModeDirect)
		restoreScope()
		if !st.Failed || !strings.Contains(st.Error, "прочитать файл политики") {
			t.Fatalf("scope read failure not surfaced: %+v", st)
		}
		if got, err := os.ReadFile(block); err != nil || string(got) != string(stale) {
			t.Fatalf("stale scope not restored: %v", err)
		}
		assertStopped()
		if err := zapret.Restart(); !two && err == nil {
			t.Fatal("manual restart accepted stale scope")
		}
		if err := zapret.Restart2(); two && err == nil {
			t.Fatal("manual restart2 accepted stale scope")
		}
		if st := modeJob(routing.TrafficModeVPN); st.Failed || !osx.ProcRunning(proc) {
			t.Fatalf("successful policy reapply must recover: %+v", st)
		}

		// Failure in the already-enabled engine's argument builder, not
		// the initial-enable callback: a catch-all-only strategy cannot
		// safely run under a scoped mode.
		write(body, "--filter-tcp=443 --dpi-desync=fake\n")
		if st := modeJob(routing.TrafficModeVPN); !st.Failed || !strings.Contains(st.Error, "нет секций") {
			t.Fatalf("restart failure not surfaced: %+v", st)
		}
		assertStopped()

		// An engine-local failure does not poison the valid routing
		// policy; a corrected strategy can restart without routing apply.
		if two {
			write(body, "--filter-tcp=443 --hostlist=old.txt --lua-desync=fake\n")
		} else {
			write(body, "--filter-tcp=443 --hostlist=old.txt --dpi-desync=fake\n")
		}
		if err := restart(); err != nil || !osx.ProcRunning(proc) {
			t.Fatalf("engine-local recovery failed: %v", err)
		}
		osx.ProcStop(proc)

		// The panel's stop action clears the saved preference even after
		// an error has already stopped the actual process.
		action := "zapret_action"
		if two { action = "z2_action" }
		if resp, out := post(t, srv, tok, action, `{"action":"stop"}`, true); resp.StatusCode != http.StatusOK {
			t.Fatalf("disable %s: %v", action, out)
		}
		if s := app.S(); s.ZapretEnabled || s.Zapret2Enabled {
			t.Fatal("saved preference not cleared")
		}
		if st := modeJob(routing.TrafficModeDirect); st.Failed {
			t.Fatalf("disabled engine must not restart: %+v", st)
		}
		assertStopped()
		if st := modeJob(routing.TrafficModeVPN); st.Failed {
			t.Fatalf("VPN after manual stop: %+v", st)
		}
		assertStopped()
		if st := app.S(); st.ZapretEnabled || st.Zapret2Enabled {
			t.Fatal("mode switch resurrected manually stopped engine")
		}
	}
}
