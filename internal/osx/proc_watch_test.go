package osx

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestProcWatchBackoff(t *testing.T) {
	failed := errors.New("launch failed")
	blocked := errors.New("policy blocked")
	type attempt struct {
		owned bool
		err   error
	}
	ok := attempt{true, nil}
	fail := attempt{true, failed}
	deny := attempt{true, blocked}
	for _, tc := range []struct {
		name                                 string
		exits                                []time.Duration
		attempts                             []attempt
		want                                 []time.Duration
		wantExits, wantAttempts, wantRetries int
		cancelWait                           int
	}{
		{"rapid crashes cap at sixty", []time.Duration{time.Second, time.Second, time.Second, time.Second, time.Second, time.Second, time.Second, time.Second}, []attempt{ok, ok, ok, ok, ok, ok, ok, ok}, []time.Duration{2, 4, 8, 16, 32, 60, 60, 60}, 8, 8, 0, 0},
		{"stable exit resets even without a poll", []time.Duration{time.Second, time.Second, 5 * time.Second, time.Second}, []attempt{ok, ok, ok, ok}, []time.Duration{2, 4, 2, 4}, 4, 4, 0, 0},
		{"just below threshold does not reset", []time.Duration{time.Second, 5*time.Second - time.Nanosecond}, []attempt{ok, ok}, []time.Duration{2, 4}, 2, 2, 0, 0},
		{"failed launches do not reset from old uptime", []time.Duration{time.Minute, time.Second}, []attempt{fail, fail, ok, ok}, []time.Duration{2, 4, 8, 16}, 2, 4, 2, 0},
		{"policy rejection stops retries", []time.Duration{time.Second}, []attempt{deny}, []time.Duration{2}, 1, 1, 1, 0},
		{"replaced owner cannot relaunch", []time.Duration{time.Second}, []attempt{{false, nil}}, []time.Duration{2}, 1, 1, 0, 0},
		{"stop during backoff", []time.Duration{time.Second}, nil, []time.Duration{2}, 1, 0, 0, 1},
		{"no restart requested", nil, nil, nil, 0, 0, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exits, attempts, retries := 0, 0, 0
			var delays []time.Duration
			runProcWatch(func() (time.Duration, bool) {
				if exits >= len(tc.exits) {
					return 0, false
				}
				d := tc.exits[exits]
				exits++
				return d, true
			}, func(d time.Duration) bool {
				delays = append(delays, d/time.Second)
				return len(delays) != tc.cancelWait
			}, func() (bool, error) {
				if attempts >= len(tc.attempts) {
					t.Fatal("unexpected relaunch")
				}
				a := tc.attempts[attempts]
				attempts++
				return a.owned, a.err
			}, func(err error) bool { retries++; return !errors.Is(err, blocked) })
			if !slices.Equal(delays, tc.want) || exits != tc.wantExits || attempts != tc.wantAttempts || retries != tc.wantRetries {
				t.Fatalf("delays=%v exits=%d attempts=%d retries=%d; want %v/%d/%d/%d", delays, exits, attempts, retries, tc.want, tc.wantExits, tc.wantAttempts, tc.wantRetries)
			}
		})
	}
}

func TestProcWatchExitSignalAndCancellation(t *testing.T) {
	stop, done := make(chan struct{}), make(chan struct{})
	close(done)
	if !waitProcExit(stop, done) {
		t.Fatal("exit notification lost")
	}
	close(stop)
	for i := 0; i < 100; i++ {
		if waitProcExit(stop, done) {
			t.Fatal("exit beat cancellation")
		}
		if waitProcBackoff(stop, 0) {
			t.Fatal("timer beat cancellation")
		}
	}
	if waitProcExit(stop, nil) {
		t.Fatal("cancelled simulated child")
	}
}

func TestProcWatchBackoffWait(t *testing.T) {
	if !waitProcBackoff(make(chan struct{}), 0) {
		t.Fatal("expired timer did not allow retry")
	}
}
