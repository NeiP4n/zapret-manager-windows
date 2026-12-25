package web

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Keep Windows path spelling and drive roots on Windows; exercise the
// same planner, quoting, delimiter, comparison and rejection assertions
// with native absolute paths when the test process runs elsewhere.
func consoleFixtureRoot(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		return "C:\\"
	}
	return t.TempDir()
}

func TestConsolePathPlan(t *testing.T) {
	root := consoleFixtureRoot(t)
	program := filepath.Join(root, "Program Files")
	dir := filepath.Join(program, "ZapretManager CLI")
	tools := filepath.Join(root, "Tools")
	sys := filepath.Join("%SystemRoot%", "System32")
	quoted := "\"" + filepath.Join("%ProgramFiles%", "ZapretManager CLI") + string(os.PathSeparator) + "\""
	expand := func(x string) string { return strings.ReplaceAll(x, "%ProgramFiles%", program) }
	for _, tt := range []struct {
		raw, want string
		has       bool
	}{
		{"", dir, false},
		{sys + ";" + tools, sys + ";" + tools + ";" + dir, false},
		{tools + ";", tools + ";" + dir, false},
		{tools + ";" + quoted, tools + ";" + quoted, true},
		{strings.ToLower(dir), strings.ToLower(dir), true},
	} {
		got, has, err := consolePathPlan(tt.raw, dir, expand)
		if err != nil || got != tt.want || has != tt.has {
			t.Fatalf("%q => %q,%t,%v; expected %q,%t", tt.raw, got, has, err, tt.want, tt.has)
		}
	}
	for _, target := range []string{
		filepath.Join("foo", "bar"), filepath.Join(root, "good") + ";" + filepath.Join(root, "other"),
		filepath.Join(root, "bad%path"), filepath.Join(root, "bad\npath"),
	} {
		if _, _, err := consolePathPlan("", target, expand); err == nil {
			t.Fatalf("unsafe target %q accepted", target)
		}
	}
	if _, _, err := consolePathPlan(strings.Repeat("x", 32760), dir, expand); err == nil {
		t.Fatal("oversized PATH accepted")
	}
}

func TestConsolePathRemove(t *testing.T) {
	root := consoleFixtureRoot(t)
	local := filepath.Join(root, "Users", "Example", "AppData", "Local")
	dir := filepath.Join(local, "ZapretManager", "CLI")
	tools, windows := filepath.Join(root, "Tools"), filepath.Join(root, "Windows")
	expand := func(x string) string { return strings.ReplaceAll(x, "%LOCALAPPDATA%", local) }
	quoted := "\"" + filepath.Join("%LOCALAPPDATA%", "ZapretManager", "CLI") + "\""
	raw := tools + ";" + quoted + ";" + windows
	want := tools + ";" + windows
	got, found, err := removeConsolePathEntry(raw, dir, expand)
	if err != nil || !found || got != want {
		t.Fatalf("remove = %q, %t, %v", got, found, err)
	}
	if got, found, err = removeConsolePathEntry(want, dir, expand); err != nil || found || got != want {
		t.Fatalf("absent entry changed PATH: %q, %t, %v", got, found, err)
	}
	if _, _, err = removeConsolePathEntry(raw, filepath.Join("foo", "bar"), expand); err == nil {
		t.Fatal("unsafe target accepted")
	}
}

func TestConsoleDirEnv(t *testing.T) {
	base := t.TempDir()
	local := filepath.Join(base, "Local")
	program := filepath.Join(base, "ProgramData")
	if env, rel := consoleDirEnv(filepath.Join(local, "ZapretManager", "CLI"), local, program); env != "LOCALAPPDATA" || rel != filepath.Join("ZapretManager", "CLI") {
		t.Fatalf("user dir = %q, %q", env, rel)
	}
	if env, rel := consoleDirEnv(filepath.Join(program, "ZapretManager"), local, program); env != "ProgramData" || rel != "ZapretManager" {
		t.Fatalf("program dir = %q, %q", env, rel)
	}
	if env, rel := consoleDirEnv(filepath.Join(base, "Other"), local, program); env != "" || rel != "" {
		t.Fatalf("unknown dir = %q, %q", env, rel)
	}
}

func TestConsoleInstallFlow(t *testing.T) {
	root := consoleFixtureRoot(t)
	dir := filepath.Join(root, "Program Files", "ZapretManager CLI")
	windows := filepath.Join(root, "Windows")
	installed, blocked, writeFails := false, false, false
	installs, writes := 0, 0
	value := machineConsolePath{value: windows, kind: 1, existed: true}
	h := consolePathOps{
		load: func() ([]byte, error) { return []byte("fixture"), nil },
		status: func([]byte) (string, bool, error) {
			if blocked {
				return "", false, errors.New("untrusted directory")
			}
			return dir, installed, nil
		},
		install: func([]byte) (string, error) { installs++; installed = true; return dir, nil },
		read:    func() (machineConsolePath, error) { return value, nil },
		add: func(raw machineConsolePath, next string) error {
			writes++
			if writeFails {
				return errors.New("other writer")
			}
			if raw != value {
				t.Fatal("did not preserve previous snapshot")
			}
			value.value = next
			return nil
		},
		expand: func(s string) string { return s },
	}
	blocked = true
	if _, e := h.installFile(context.Background()); e == nil || installs != 0 || writes != 0 {
		t.Fatal("untrusted directory touched")
	}
	blocked = false
	if _, e := h.appendPath(); e == nil || installs != 0 || writes != 0 {
		t.Fatal("PATH accepted without a verified installed CLI")
	}
	if st, e := h.installFile(context.Background()); e != nil || st["installed"] != true || st["in_path"] != false || installs != 1 || writes != 0 {
		t.Fatalf("file-only install=%v/%v, counts %d/%d", st, e, installs, writes)
	}
	if st, e := h.appendPath(); e != nil || st["installed"] != true || st["in_path"] != true || installs != 1 || writes != 1 {
		t.Fatalf("PATH only=%v/%v, counts %d/%d", st, e, installs, writes)
	}
	if _, e := h.installFile(context.Background()); e != nil {
		t.Fatal(e)
	}
	if _, e := h.appendPath(); e != nil || installs != 1 || writes != 1 {
		t.Fatal("repeat changed state")
	}
	value.value = windows
	writeFails = true
	if _, e := h.appendPath(); e == nil || !installed || value.value != windows {
		t.Fatal("failed registry edit claimed success or modified PATH")
	}
	extra := h
	extra.read = func() (machineConsolePath, error) { return machineConsolePath{}, errors.New("read denied") }
	installed = false
	st, e := extra.installFile(context.Background())
	if e != nil || !installed || st["install_blocked_reason"] != nil || st["path_blocked_reason"] == nil {
		t.Fatalf("registry failure must not block file-only install: %v/%v", st, e)
	}
}

func TestReleaseContainsNoBundledConsole(t *testing.T) {
	if _, err := consolePayloadFS.ReadFile("console_payload/ZapretConsole.exe.gz"); err == nil {
		t.Fatal("desktop embeds CLI executable")
	}
}
