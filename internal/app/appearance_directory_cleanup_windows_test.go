//go:build windows

package app

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func swapAppearanceAncestor(t *testing.T, victim, outside string) string {
	t.Helper()
	moved := victim + "-original"
	if err := os.Rename(victim, moved); err != nil {
		t.Fatalf("cannot stage actual ancestor swap: %v", err)
	}
	out, err := exec.Command("cmd.exe", "/c", "mklink", "/J", victim, outside).CombinedOutput()
	if err != nil {
		t.Fatalf("cannot create Windows junction: %v %s", err, out)
	}
	return moved
}
func assertExternalSentinel(t *testing.T, p string, expected string) {
	t.Helper()
	data, err := os.ReadFile(p)
	if err != nil || !bytes.Equal(data, []byte(expected)) {
		t.Fatalf("external target touched: %q %v", data, err)
	}
}

func TestAppearanceY06SafeDirectoryRemovalAfterGuardSwap(t *testing.T) {
	backupReviewFixture(t)
	victim := P("state", "preset-empty")
	if err := os.MkdirAll(victim, 0700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(keep, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	old := appearanceBeforeHandleOperation
	swapped := false
	var moved string
	appearanceBeforeHandleOperation = func(p string) {
		if p != victim {
			return
		}
		swapped = true
		moved = swapAppearanceAncestor(t, victim, outside)
	}
	t.Cleanup(func() { appearanceBeforeHandleOperation = old })
	err := appearanceSecureRemoveDir(victim)
	if !swapped || err == nil {
		t.Fatalf("junction after guard not safely rejected: swapped=%v err=%v", swapped, err)
	}
	assertExternalSentinel(t, keep, "external")
	if fi, e := os.Stat(moved); e != nil || !fi.IsDir() {
		t.Fatalf("original directory removed: %v", e)
	}
}

func TestAppearanceY06EmptyDirectoryRemovalAndRollback(t *testing.T) {
	backupReviewFixture(t)
	empty := P("state", "empty-dir")
	if err := os.MkdirAll(empty, 0700); err != nil {
		t.Fatal(err)
	}
	if err := appearanceSecureRemoveDir(empty); err != nil {
		t.Fatalf("handle-based empty directory remove failed: %v", err)
	}
	if _, err := os.Lstat(empty); !os.IsNotExist(err) {
		t.Fatalf("directory not actually removed: %v", err)
	}
	fail := fmt.Errorf("injected second write failure")
	first := P("state", "rollback-new", "first.json")
	second := P("state", "rollback-new", "second.json")
	err := ApplyFileChanges([]FileChange{
		{Path: first, Data: []byte("first")},
		{Path: second, Data: []byte("second")},
	}, FileOps{Write: func(p string, b []byte, m fs.FileMode) error {
		if p == second {
			return fail
		}
		return atomicAppearanceWrite(p, b, m)
	}}, nil, nil)
	if !errors.Is(err, fail) {
		t.Fatalf("injected failure lost: %v", err)
	}
	if _, e := os.Lstat(filepath.Dir(first)); !os.IsNotExist(e) {
		t.Fatalf("rollback did not clean newly created directory: %v", e)
	}
}

func TestAppearanceY06RollbackDirectorySwapFailsClosed(t *testing.T) {
	backupReviewFixture(t)
	dir := P("state", "rollback-swap")
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(keep, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	old := appearanceBeforeHandleOperation
	swapped := false
	var moved string
	appearanceBeforeHandleOperation = func(p string) {
		if p != dir {
			return
		}
		swapped = true
		moved = swapAppearanceAncestor(t, dir, outside)
	}
	t.Cleanup(func() { appearanceBeforeHandleOperation = old })
	failed := fmt.Errorf("injected after initial write")
	first := filepath.Join(dir, "one.json")
	second := filepath.Join(dir, "two.json")
	err := ApplyFileChanges([]FileChange{
		{Path: first, Data: []byte("one")},
		{Path: second, Data: []byte("two")},
	}, FileOps{Write: func(p string, b []byte, m fs.FileMode) error {
		if p == second {
			return failed
		}
		return atomicAppearanceWrite(p, b, m)
	}}, nil, nil)
	var recovery *RecoveryRequiredError
	if !swapped || !errors.As(err, &recovery) || !errors.Is(err, failed) || recovery.RecoveryPath == "" {
		t.Fatalf("unsafe rollback cleanup was hidden: swapped=%v err=%v", swapped, err)
	}
	assertExternalSentinel(t, keep, "external")
	if fi, e := os.Stat(moved); e != nil || !fi.IsDir() {
		t.Fatalf("rollback removed old directory: %v", e)
	}
	if _, e := os.Stat(filepath.Join(recovery.RecoveryPath, "snapshot.json")); e != nil {
		t.Fatalf("lost recovery snapshot: %v", e)
	}
}

func TestAppearanceY06RecoverySnapshotCleanupSwapFailsClosed(t *testing.T) {
	backupReviewFixture(t)
	outside := t.TempDir()
	old := appearanceBeforeHandleOperation
	var moved, externalFile string
	calls := 0
	appearanceBeforeHandleOperation = func(p string) {
		if filepath.Base(p) != "snapshot.json" || !strings.HasPrefix(filepath.Base(filepath.Dir(p)), "appearance-recovery-") {
			return
		}
		calls++
		if calls != 2 {
			return
		} // first: write snapshot; second: cleanup after changes
		externalDir := filepath.Join(outside, filepath.Base(filepath.Dir(p)))
		if err := os.MkdirAll(externalDir, 0700); err != nil {
			t.Fatal(err)
		}
		externalFile = filepath.Join(externalDir, "snapshot.json")
		if err := os.WriteFile(externalFile, []byte("outside-sentinel"), 0600); err != nil {
			t.Fatal(err)
		}
		moved = swapAppearanceAncestor(t, P("tmp"), outside)
	}
	t.Cleanup(func() { appearanceBeforeHandleOperation = old })
	target := P("state", "after-snapshot.txt")
	err := ApplyFileChanges([]FileChange{{Path: target, Data: []byte("new")}}, FileOps{}, nil, nil)
	var recovery *RecoveryRequiredError
	if calls != 2 || !errors.As(err, &recovery) || recovery.RecoveryPath == "" {
		t.Fatalf("cleanup after successful mutation silently succeeded: calls=%d err=%v", calls, err)
	}
	assertExternalSentinel(t, externalFile, "outside-sentinel")
	original := filepath.Join(moved, filepath.Base(recovery.RecoveryPath), "snapshot.json")
	if _, e := os.Stat(original); e != nil {
		t.Fatalf("real recovery material deleted: %v", e)
	}
	if b, e := os.ReadFile(target); e != nil || !bytes.Equal(b, []byte("new")) {
		t.Fatalf("successful write lost during cleanup failure: %q %v", b, e)
	}
}

func TestAppearanceY06RecoveryDirectoryDeleteAfterGuardSwap(t *testing.T) {
	backupReviewFixture(t)
	outside := t.TempDir()
	old := appearanceBeforeHandleOperation
	var recoveryDir, moved, externalFile string
	swapped := false
	appearanceBeforeHandleOperation = func(p string) {
		if filepath.Base(p) == "snapshot.json" && strings.HasPrefix(filepath.Base(filepath.Dir(p)), "appearance-recovery-") {
			recoveryDir = filepath.Dir(p)
			return
		}
		if recoveryDir == "" || p != recoveryDir {
			return
		}
		swapped = true
		externalDir := filepath.Join(outside, filepath.Base(recoveryDir))
		if err := os.MkdirAll(externalDir, 0700); err != nil {
			t.Fatal(err)
		}
		externalFile = filepath.Join(externalDir, "snapshot-sentinel.txt")
		if err := os.WriteFile(externalFile, []byte("outside-sentinel"), 0600); err != nil {
			t.Fatal(err)
		}
		moved = swapAppearanceAncestor(t, P("tmp"), outside)
	}
	t.Cleanup(func() { appearanceBeforeHandleOperation = old })
	target := P("state", "recovery-dir-cleanup.txt")
	err := ApplyFileChanges([]FileChange{{Path: target, Data: []byte("committed")}}, FileOps{}, nil, nil)
	var recovery *RecoveryRequiredError
	if !swapped || !errors.As(err, &recovery) || recovery.RecoveryPath == "" {
		t.Fatalf("recovery dir cleanup error not surfaced: swapped=%v err=%v", swapped, err)
	}
	assertExternalSentinel(t, externalFile, "outside-sentinel")
	original := filepath.Join(moved, filepath.Base(recovery.RecoveryPath))
	if fi, e := os.Stat(original); e != nil || !fi.IsDir() {
		t.Fatalf("real recovery directory unexpectedly removed: %v", e)
	}
	if b, e := os.ReadFile(target); e != nil || !bytes.Equal(b, []byte("committed")) {
		t.Fatalf("cleanup error corrupted committed mutation: %q %v", b, e)
	}
}
