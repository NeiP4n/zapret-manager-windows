package main

import (
	"errors"
	"strings"
	"testing"
)

func TestTrayAdminTerminalEligibility(t *testing.T) {
	for _, tt := range []struct {
		name      string
		companion bool
		session   uint32
		elevated  bool
		err       error
		want      bool
	}{
		{"interactive companion", true, 1, false, nil, true},
		{"elevated direct host", false, 1, true, nil, false},
		{"non-elevated direct host", false, 1, false, nil, false},
		{"service session", true, 0, false, nil, false},
		{"session unavailable", true, 0xffffffff, false, nil, false},
		{"elevated companion", true, 1, true, nil, false},
		{"token query failure", true, 1, false, errors.New("fixture"), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := trayAdminTerminalAllowed(tt.companion, tt.session, tt.elevated, tt.err); got != tt.want {
				t.Fatalf("eligibility=%v want %v", got, tt.want)
			}
		})
	}
}

func TestTrayAdminTerminalFixedApplicationAndNoAutoRun(t *testing.T) {
	for _, dir := range []string{`C:\Windows\System32`, `D:\Windows\System32`} {
		called := 0
		err := trayAdminTerminalLaunch(func() (string, error) { return dir, nil }, func(file, args, workingDir string) error {
			called++
			if file != dir+`\cmd.exe` || args != "/d" || workingDir != dir {
				t.Fatalf("file=%q args=%q cwd=%q", file, args, workingDir)
			}
			return nil
		})
		if err != nil || called != 1 {
			t.Fatalf("mock launch call=%d err=%v", called, err)
		}
	}
	for _, dir := range []string{"", `Windows\System32`, `\\example\share`} {
		err := trayAdminTerminalLaunch(func() (string, error) { return dir, nil }, func(file, args, workingDir string) error {
			t.Fatal("invalid Windows path reached the launcher")
			return nil
		})
		if err == nil || !strings.Contains(err.Error(), "системную папку") {
			t.Fatalf("invalid path %q error=%v", dir, err)
		}
	}
}
