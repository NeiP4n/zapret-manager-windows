package web

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func TestUninstallCleanupCollectsErrors(t *testing.T) {
	first := errors.New("stop failed")
	last := errors.New("firewall failed")
	var calls []string
	var messages []string
	err := runUninstallSteps(context.Background(), func(s string, _ ...any) {
		messages = append(messages, s)
	}, []uninstallStep{
		{"stop", func() error { calls = append(calls, "stop"); return first }},
		{"restore", func() error { calls = append(calls, "restore"); return nil }},
		{"firewall", func() error { calls = append(calls, "firewall"); return last }},
	})
	if !errors.Is(err, first) || !errors.Is(err, last) ||
		!reflect.DeepEqual(calls, []string{"stop", "restore", "firewall"}) ||
		!strings.Contains(err.Error(), "stop:") || !strings.Contains(err.Error(), "firewall:") {
		t.Fatalf("calls=%v messages=%v err=%v", calls, messages, err)
	}
}

func TestUninstallCleanupCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	err := runUninstallSteps(ctx, func(string, ...any) {}, []uninstallStep{
		{"first", func() error { calls++; cancel(); return nil }},
		{"second", func() error { calls++; return nil }},
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestUninstallCleanupSuccess(t *testing.T) {
	calls := 0
	err := runUninstallSteps(context.Background(), func(string, ...any) {}, []uninstallStep{
		{"first", func() error { calls++; return nil }},
		{"second", func() error { calls++; return nil }},
	})
	if err != nil || calls != 2 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}

func TestArmDeferredUninstall(t *testing.T) {
	running := uninstallJobState{exists: true, running: true}
	success := uninstallJobState{exists: true, ended: true}
	failed := uninstallJobState{exists: true, ended: true, failed: true}
	missing := uninstallJobState{}
	unended := uninstallJobState{exists: true}
	armErr := errors.New("helper pipe closed")
	cases := []struct {
		name    string
		states  []uninstallJobState
		armErr  error
		wantArm int
		wantErr bool
	}{
		{"waits for success", []uninstallJobState{running, running, success, success}, nil, 1, false},
		{"already completed", []uninstallJobState{success, success}, nil, 1, false},
		{"failed cleanup", []uninstallJobState{running, failed}, nil, 0, true},
		{"missing record", []uninstallJobState{missing}, nil, 0, true},
		{"no end time", []uninstallJobState{unended}, nil, 0, true},
		{"job replaced during grace", []uninstallJobState{success, missing}, nil, 0, true},
		{"job failed during grace", []uninstallJobState{success, failed}, nil, 0, true},
		{"retry running during grace", []uninstallJobState{success, running}, nil, 0, true},
		{"handoff failed", []uninstallJobState{success, success}, armErr, 1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			i, arms := 0, 0
			err := armDeferredUninstall(ctx, func() uninstallJobState {
				if i >= len(tc.states) {
					t.Fatal("unexpected state read")
				}
				s := tc.states[i]
				i++
				return s
			}, time.Millisecond, time.Millisecond, func() error {
				arms++
				if i != len(tc.states) {
					t.Fatal("armed before terminal state recheck")
				}
				return tc.armErr
			})
			if (err != nil) != tc.wantErr || arms != tc.wantArm || (tc.armErr != nil && !errors.Is(err, tc.armErr)) {
				t.Fatalf("reads=%d arms=%d err=%v", i, arms, err)
			}
		})
	}
}

func TestArmDeferredUninstallDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err := armDeferredUninstall(ctx, func() uninstallJobState {
		return uninstallJobState{exists: true, running: true}
	}, time.Millisecond, time.Millisecond, func() error {
		t.Fatal("armed a running job")
		return nil
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline error, got %v", err)
	}
}

func TestArmDeferredUninstallCancelledDuringGrace(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := armDeferredUninstall(ctx, func() uninstallJobState {
		cancel()
		return uninstallJobState{exists: true, ended: true}
	}, time.Millisecond, time.Hour, func() error {
		t.Fatal("armed after cancellation")
		return nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want cancellation, got %v", err)
	}
}

// Inspect script text only. Never invoke PowerShell or a system operation.
func TestDeferredUninstallScriptGuards(t *testing.T) {
	base := "C:\\Fixture\\O'Brien\\& z"
	script := deferredUninstallScript(base, "FixtureService", 123, true)
	if !strings.Contains(script, "$base='C:\\Fixture\\O''Brien\\& z'") ||
		!strings.Contains(script, "$stopHostService=$true") ||
		!strings.Contains(script, "Get-Process -Id 123") {
		t.Fatal("incorrect literal encoding or service mode")
	}
	sequence := []string{
		"[Console]::ReadLine()",
		"sc.exe stop $service",
		"Service stop request failed",
		"WaitForExit(60000)",
		"Clean host exit not confirmed",
		"Unsafe installation directory",
		"WaitForStatus(",
		"Service not stopped",
		"sc.exe delete $service",
		"Service deletion request failed",
		"Another host may have started",
		"Remove-Item -LiteralPath $base",
		"Installation directory still exists",
	}
	pos := -1
	for _, part := range sequence {
		next := strings.Index(script, part)
		if next <= pos {
			t.Fatalf("missing or out-of-order guard: %s", part)
		}
		pos = next
	}
	if !strings.Contains(script, "catch {") || !strings.Contains(script, "exit 1") {
		t.Fatal("worker errors must not be reported as success")
	}
	console := deferredUninstallScript(base, "FixtureService", 123, false)
	if !strings.Contains(console, "$stopHostService=$false") {
		t.Fatal("console mode must not request service stop as its host exit")
	}
}

func TestEncodeUninstallScript(t *testing.T) {
	source := "C:\\тест\\O'Brien 🙂"
	raw, err := base64.StdEncoding.DecodeString(encodeUninstallScript(source))
	if err != nil || len(raw)%2 != 0 {
		t.Fatalf("bad encoded command: %v", err)
	}
	u := make([]uint16, len(raw)/2)
	for i := range u {
		u[i] = binary.LittleEndian.Uint16(raw[i*2:])
	}
	if got := string(utf16.Decode(u)); got != source {
		t.Fatalf("round trip: %q, want %q", got, source)
	}
}

func TestRegisteredUninstallTunnels(t *testing.T) {
	owned := []string{"warp", "home", "missing"}
	out := "AmneziaWGTunnel$warp\r\nAMNEZIAWGTUNNEL$HOME\nAmneziaWGTunnel$foreign\nAmneziaWGTunnel$warp-other\n"
	if got := registeredUninstallTunnels(owned, out); !reflect.DeepEqual(got, []string{"warp", "home"}) {
		t.Fatalf("unexpected owned registered services: %v", got)
	}
}
