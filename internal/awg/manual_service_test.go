package awg

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestManualServiceTransitions(t *testing.T) {
	boom := errors.New("fake SCM failure")
	for _, tc := range []struct {
		name                                  string
		running                               bool
		initial, afterInstall, afterUninstall string
		queryErr, installErr, uninstallErr    error
		wantErr                               string
		calls                                 []string
	}{
		{name: "already_running", running: true, initial: "running"},
		{name: "already_stopped", initial: "stopped"},
		{name: "already_absent", initial: "absent"},
		{name: "start_confirmed", running: true, initial: "absent", afterInstall: "running", calls: []string{"install"}},
		{name: "stop_confirmed", initial: "running", afterUninstall: "absent", calls: []string{"uninstall"}},
		{name: "stop_confirmed_stopped", initial: "running", afterUninstall: "stopped", calls: []string{"uninstall"}},
		{name: "restart_stopped", running: true, initial: "stopped", afterInstall: "running", afterUninstall: "absent", calls: []string{"uninstall", "install"}},
		{name: "success_exit_not_running", running: true, initial: "absent", afterInstall: "stopped", wantErr: "не подтверждено", calls: []string{"install"}},
		{name: "success_exit_still_running", initial: "running", afterUninstall: "running", wantErr: "не подтверждено", calls: []string{"uninstall"}},
		{name: "uninstall_did_not_remove_old", running: true, initial: "stopped", afterUninstall: "stopped", wantErr: "не подтверждено", calls: []string{"uninstall"}},
		{name: "scm_read_error", initial: "absent", queryErr: boom, wantErr: "не удалось прочитать"},
		{name: "initial_transition", running: true, initial: "2", wantErr: "переходном"},
		{name: "uninstall_error", running: true, initial: "stopped", uninstallErr: boom, wantErr: "удалить старую", calls: []string{"uninstall"}},
		{name: "install_error", running: true, initial: "absent", installErr: boom, wantErr: "запустить службу", calls: []string{"install"}},
		{name: "stop_error", initial: "running", uninstallErr: boom, wantErr: "остановить службу", calls: []string{"uninstall"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := tc.initial
			var calls []string
			s := manualService{verifyFor: 15 * time.Millisecond, pollEvery: time.Millisecond, state: func() (string, error) { return state, tc.queryErr }, install: func(context.Context) error {
				calls = append(calls, "install")
				state = tc.afterInstall
				return tc.installErr
			}, uninstall: func(context.Context) error {
				calls = append(calls, "uninstall")
				state = tc.afterUninstall
				return tc.uninstallErr
			}}
			err := s.setRunning(context.Background(), tc.running)
			if tc.wantErr == "" && err != nil || tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("err=%v, want %q", err, tc.wantErr)
			}
			if !reflect.DeepEqual(calls, tc.calls) {
				t.Fatalf("calls %v, want %v", calls, tc.calls)
			}
		})
	}
}

func TestManualServiceCancellation(t *testing.T) {
	for _, where := range []string{"before", "uninstall", "install", "verify"} {
		t.Run(where, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			state := "stopped"
			installs, uninstalls := 0, 0
			s := manualService{verifyFor: time.Second, pollEvery: time.Millisecond, state: func() (string, error) {
				if where == "verify" && installs > 0 {
					cancel()
				}
				return state, nil
			}, uninstall: func(context.Context) error {
				uninstalls++
				state = "absent"
				if where == "uninstall" {
					cancel()
				}
				return nil
			}, install: func(context.Context) error {
				installs++
				state = "running"
				if where == "install" {
					cancel()
				}
				return nil
			}}
			if where == "before" {
				cancel()
			}
			if err := s.setRunning(ctx, true); !errors.Is(err, context.Canceled) {
				t.Fatalf("cancel error = %v", err)
			}
			if where == "before" && (installs != 0 || uninstalls != 0) || where == "uninstall" && installs != 0 {
				t.Fatalf("operations after cancellation: install=%d uninstall=%d", installs, uninstalls)
			}
		})
	}
}
