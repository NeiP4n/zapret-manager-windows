package web

import (
	"errors"
	"testing"
)

func TestConsoleInstallScopeFallback(t *testing.T) {
	winErr := errors.New("protected machine directory unavailable")
	calls := 0
	user := func() consolePathOps { calls++; return consolePathOps{scope: "user"} }
	h := consolePathOps{preflight: func() (string, bool, error) { return "", false, winErr }}
	if got := chooseConsoleInstallScope(h, user); got.scope != "user" || calls != 1 {
		t.Fatalf("scope %q calls %d", got.scope, calls)
	}
	h.preflight = func() (string, bool, error) { return "machine", true, nil }
	if got := chooseConsoleInstallScope(h, user); got.scope == "user" || calls != 1 {
		t.Fatal("existing verified machine installation was not preserved")
	}
}
