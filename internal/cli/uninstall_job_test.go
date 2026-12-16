package cli

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestWaitUninstallJob(t *testing.T) {
	boom := errors.New("connection lost")
	completed := map[string]any{"job": "uninstall_all", "exists": true, "running": false, "failed": false}
	running := map[string]any{"job": "uninstall_all", "exists": true, "running": true, "failed": false}
	failed := map[string]any{"job": "uninstall_all", "exists": true, "running": false, "failed": true, "error": "cleanup failed"}
	interrupted := map[string]any{"job": "uninstall_all", "exists": true, "running": false, "failed": false, "interrupted": true}
	cases := []struct {
		name              string
		reply             map[string]any
		states            []map[string]any
		startErr, pollErr error
		wantPolls         int
		wantErr           bool
	}{
		{"wait for completion", map[string]any{"job": "uninstall_all"}, []map[string]any{running, running, completed}, nil, nil, 3, false},
		{"job failed", map[string]any{"job": "uninstall_all"}, []map[string]any{failed}, nil, nil, 1, true},
		{"job interrupted", map[string]any{"job": "uninstall_all"}, []map[string]any{interrupted}, nil, nil, 1, true},
		{"missing job", map[string]any{"job": "uninstall_all"}, []map[string]any{{"job": "uninstall_all", "exists": false}}, nil, nil, 1, true},
		{"malformed status", map[string]any{"job": "uninstall_all"}, []map[string]any{{"job": "uninstall_all", "exists": true, "running": false}}, nil, nil, 1, true},
		{"unconfirmed acceptance", map[string]any{}, nil, nil, nil, 0, true},
		{"start fails", nil, nil, boom, nil, 0, true},
		{"lost connection", map[string]any{"job": "uninstall_all"}, nil, nil, boom, 1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			starts, polls := 0, 0
			invoke := func(_ context.Context, cmd string, args map[string]any) (map[string]any, error) {
				if cmd == "uninstall_all" {
					starts++
					return tc.reply, tc.startErr
				}
				if cmd != "job_status" || args["job"] != "uninstall_all" {
					t.Fatalf("unexpected call %s %v", cmd, args)
				}
				polls++
				if tc.pollErr != nil {
					return nil, tc.pollErr
				}
				if polls > len(tc.states) {
					t.Fatal("unexpected poll")
				}
				return tc.states[polls-1], nil
			}
			err := waitUninstallJob(ctx, invoke, 0)
			if (err != nil) != tc.wantErr || starts != 1 || polls != tc.wantPolls {
				t.Fatalf("err=%v starts=%d polls=%d", err, starts, polls)
			}
		})
	}
}

func TestWaitUninstallJobDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	invoke := func(_ context.Context, cmd string, args map[string]any) (map[string]any, error) {
		if cmd == "uninstall_all" {
			return map[string]any{"job": "uninstall_all"}, nil
		}
		return map[string]any{"job": "uninstall_all", "exists": true, "running": true, "failed": false}, nil
	}
	if err := waitUninstallJob(ctx, invoke, time.Millisecond); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want deadline error, got %v", err)
	}
}
