package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Call the real executable entry point in a child test process, with isolated
// arguments and only a synthetic temporary fixture. Never elevate the child.
func TestConsoleEntryHelper(t *testing.T) {
	if os.Getenv("ZM_CONSOLE_ENTRY_TEST") != "1" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" {
			os.Args = append([]string{os.Args[0]}, os.Args[i+1:]...)
			main()
			return
		}
	}
	os.Exit(3)
}

func entryOutput(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], append([]string{"-test.run=^TestConsoleEntryHelper$", "--"}, args...)...)
	cmd.Env = append(os.Environ(), "ZM_CONSOLE_ENTRY_TEST=1")
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	err := cmd.Run()
	if err == nil {
		return 0, out.String(), stderr.String()
	}
	if e, ok := err.(*exec.ExitError); ok {
		return e.ExitCode(), out.String(), stderr.String()
	}
	t.Fatal(err)
	return 3, "", ""
}

func TestConsoleEntryRejectsInternalPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sentinel.txt")
	sentinel := []byte("synthetic QA fixture: preserve exactly")
	if err := os.WriteFile(path, sentinel, 0600); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := entryOutput(t, "--elevated", path, "--help")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if code != 2 || !bytes.Equal(got, sentinel) || !strings.Contains(stderr, "Неизвестная команда") {
		t.Fatalf("internal argument rejection: exit=%d, sentinel unchanged=%v, stderr=%q", code, bytes.Equal(got, sentinel), stderr)
	}
}

func TestConsoleEntryLocalCommands(t *testing.T) {
	for _, args := range [][]string{nil, {"--help"}, {"version"}} {
		code, stdout, stderr := entryOutput(t, args...)
		if code != 0 || stdout == "" || stderr != "" {
			t.Fatalf("%v: exit=%d stdout=%q stderr=%q", args, code, stdout, stderr)
		}
	}
}

// On non-Windows the real admin probe always returns false. Never exercise
// legacy query commands on Windows, where that would trigger an actual UAC.
func TestConsoleEntryUnelevatedAndInvalid(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows entrypoint status tested independently without UAC")
	}
	for _, command := range []string{"status", "components", "jobs"} {
		t.Run(command, func(t *testing.T) {
			code, stdout, stderr := entryOutput(t, command, "--json")
			if code != 1 || stdout != "" || !strings.Contains(stderr, "Автоматического повышения прав нет") {
				t.Errorf("unelevated: exit=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
			code, stdout, stderr = entryOutput(t, command, "--invalid")
			if code != 2 || stdout != "" || !strings.Contains(stderr, "--json") {
				t.Errorf("invalid: exit=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
	}
}

func TestConsoleInvalidArgsBeforeAdminOrAPI(t *testing.T) {
	for _, args := range [][]string{{"status", "--invalid"}, {"components", "--json", "extra"}, {"jobs", "--invalid"}, {"--elevated", "unused"}, {"install"}, {"version", "extra"}} {
		var out, stderr bytes.Buffer
		code := run(args, &out, &stderr,
			func() bool { t.Fatal("admin probe before argument rejection"); return false },
			func(string, io.Writer) error { t.Fatal("API before argument rejection"); return nil })
		if code != 2 || out.Len() != 0 || stderr.Len() == 0 {
			t.Errorf("%v: exit=%d stdout=%q stderr=%q", args, code, &out, &stderr)
		}
	}
}
