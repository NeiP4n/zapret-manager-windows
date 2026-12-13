//go:build windows

package app

import (
	"bytes"
	"encoding/base64"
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
	var moved, externalFile, recoveryDir string
	var expected []byte
	calls := 0
	appearanceBeforeHandleOperation = func(p string) {
		if filepath.Base(p) == "snapshot.json" && strings.HasPrefix(filepath.Base(filepath.Dir(p)), "appearance-recovery-") {
			calls++
			recoveryDir = filepath.Dir(p)
			return
		}
		if recoveryDir == "" || p != recoveryDir {
			return
		}
		// The snapshot has already been moved to an independent store.
		// Replace tmp with a junction before attempting directory removal.
		calls++
		externalDir := filepath.Join(outside, filepath.Base(recoveryDir))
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
	knownOld := []byte("Y06-ORIGINAL-RECOVERY-BYTES")
	if err := os.WriteFile(target, knownOld, 0600); err != nil {
		t.Fatal(err)
	}
	finish := func() error {
		raw, err := os.ReadFile(filepath.Join(recoveryDir, "snapshot.json"))
		if err != nil {
			return err
		}
		expected = bytes.Clone(raw)
		if !bytes.Contains(expected, []byte(base64.StdEncoding.EncodeToString(knownOld))) {
			return fmt.Errorf("snapshot does not contain known original bytes")
		}
		return nil
	}
	err := ApplyFileChanges([]FileChange{{Path: target, Data: []byte("new")}}, FileOps{}, finish, nil)
	var recovery *RecoveryRequiredError
	if calls != 2 || !errors.As(err, &recovery) || recovery.RecoveryPath == "" {
		t.Fatalf("cleanup after successful mutation silently succeeded: calls=%d err=%v", calls, err)
	}
	assertExternalSentinel(t, externalFile, "outside-sentinel")
	if filepath.Dir(recovery.RecoveryPath) != P("appearance-recovery-preserved") {
		t.Fatalf("RecoveryRequired does not name independent escrow file: %s", recovery.RecoveryPath)
	}
	restored, readErr := os.ReadFile(recovery.RecoveryPath)
	if readErr != nil || !bytes.Equal(restored, expected) {
		t.Fatalf("recovery bytes lost or modified: %v", readErr)
	}
	original := filepath.Join(moved, filepath.Base(recoveryDir))
	if fi, e := os.Stat(original); e != nil || !fi.IsDir() {
		t.Fatalf("original recovery directory lost: %v", e)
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
	var expected []byte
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
	knownOld := []byte("KNOWN-RESPONSE-SNAPSHOT-PAYLOAD")
	if err := os.WriteFile(target, knownOld, 0600); err != nil {
		t.Fatal(err)
	}
	finish := func() error {
		raw, err := os.ReadFile(filepath.Join(recoveryDir, "snapshot.json"))
		if err != nil {
			return err
		}
		expected = bytes.Clone(raw)
		if !bytes.Contains(expected, []byte(base64.StdEncoding.EncodeToString(knownOld))) {
			return fmt.Errorf("snapshot missing known pre-mutation bytes")
		}
		return nil
	}
	err := ApplyFileChanges([]FileChange{{Path: target, Data: []byte("committed")}}, FileOps{}, finish, nil)
	var recovery *RecoveryRequiredError
	if !swapped || !errors.As(err, &recovery) || recovery.RecoveryPath == "" {
		t.Fatalf("recovery dir cleanup error not surfaced: swapped=%v err=%v", swapped, err)
	}
	assertExternalSentinel(t, externalFile, "outside-sentinel")
	if filepath.Dir(recovery.RecoveryPath) != P("appearance-recovery-preserved") {
		t.Fatalf("unsafe recovery storage: %s", recovery.RecoveryPath)
	}
	restored, readErr := os.ReadFile(recovery.RecoveryPath)
	if readErr != nil || !bytes.Equal(restored, expected) {
		t.Fatalf("RecoveryRequired does not identify exact readable snapshot: %v", readErr)
	}
	original := filepath.Join(moved, filepath.Base(recoveryDir))
	if fi, e := os.Stat(original); e != nil || !fi.IsDir() {
		t.Fatalf("real recovery directory unexpectedly removed: %v", e)
	}
	if b, e := os.ReadFile(target); e != nil || !bytes.Equal(b, []byte("committed")) {
		t.Fatalf("cleanup error corrupted committed mutation: %q %v", b, e)
	}
}

// An independent known-byte fixture proves that the actual cleanup path
// retains the original snapshot after an ancestor is replaced by a junction.
func TestAppearanceY06KnownSnapshotSurvivesSwappedAncestor(t *testing.T) {
	backupReviewFixture(t)
	dir := P("tmp", "appearance-recovery-known-snapshot")
	if err := appearanceEnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	known := []byte("{\"kind\":\"recovery\",\"data\":\"exact-123\"}\n")
	if err := atomicAppearanceWrite(filepath.Join(dir, "snapshot.json"), known, 0600); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	keep := filepath.Join(outside, "keep.txt")
	if err := os.WriteFile(keep, []byte("external-original"), 0600); err != nil {
		t.Fatal(err)
	}
	old := appearanceBeforeHandleOperation
	var moved string
	appearanceBeforeHandleOperation = func(p string) {
		if p == dir {
			moved = swapAppearanceAncestor(t, P("tmp"), outside)
		}
	}
	t.Cleanup(func() { appearanceBeforeHandleOperation = old })
	survivor, err := appearanceCleanupRecovery(dir)
	if err == nil || survivor == "" || moved == "" {
		t.Fatalf("cleanup did not detect swapped ancestor: %v; survivor=%q", err, survivor)
	}
	got, readErr := os.ReadFile(survivor)
	if readErr != nil || !bytes.Equal(got, known) {
		t.Fatalf("known snapshot bytes lost after swap: %v", readErr)
	}
	assertExternalSentinel(t, keep, "external-original")
	if _, err := os.Stat(filepath.Join(moved, filepath.Base(dir))); err != nil {
		t.Fatalf("original recovery directory lost: %v", err)
	}
}

// Successful cleanup removes both the original recovery directory and the
// temporary escrow file; preservation is required only on failure.
func TestAppearanceY06RecoveryEscrowCleanedOnSuccess(t *testing.T) {
	backupReviewFixture(t)
	dir := P("tmp", "appearance-recovery-success")
	if err := appearanceEnsureDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := atomicAppearanceWrite(filepath.Join(dir, "snapshot.json"), []byte("known"), 0600); err != nil {
		t.Fatal(err)
	}
	survivor, err := appearanceCleanupRecovery(dir)
	if err != nil || survivor != "" {
		t.Fatalf("successful recovery cleanup reported error: survivor=%q err=%v", survivor, err)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("recovery directory survived successful cleanup: %v", err)
	}
	entries, err := os.ReadDir(P("appearance-recovery-preserved"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("successful cleanup leaked escrow files: %v, count=%d", err, len(entries))
	}
}
