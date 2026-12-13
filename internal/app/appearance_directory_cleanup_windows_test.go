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
	var expectedSnapshot []byte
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
			matches, err := filepath.Glob(P("tmp", "appearance-recovery-*", "snapshot.json"))
			if err != nil || len(matches) != 1 {
				t.Fatalf("snapshot candidates before rollback: %v %v", matches, err)
			}
			expectedSnapshot, err = os.ReadFile(matches[0])
			if err != nil { t.Fatal(err) }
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
	if filepath.Dir(recovery.RecoveryPath) != P("appearance-recovery-failsafe") {
		t.Fatalf("rollback returned an unchecked recovery parent: %s", recovery.RecoveryPath)
	}
	saved, e := os.ReadFile(recovery.RecoveryPath)
	if e != nil || len(expectedSnapshot) == 0 || !bytes.Equal(saved, expectedSnapshot) {
		t.Fatalf("rollback failed to preserve exact recovery snapshot bytes: %v", e)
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
	if filepath.Dir(recovery.RecoveryPath) != P("appearance-recovery-failsafe") {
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
	if filepath.Dir(recovery.RecoveryPath) != P("appearance-recovery-failsafe") {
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
	survivor, err := appearanceCleanupRecovery(dir, known)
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
	survivor, err := appearanceCleanupRecovery(dir, []byte("known"))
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


// The original directory has already been removed when the attacker replaces
// the FIRST escrow parent with a junction. The stale escrow pathname must
// never be returned as RecoveryRequired.RecoveryPath. The complete original
// snapshot must instead be recovered through a separately verified file.
func TestAppearanceY06EscrowParentSwapDuringFinalDelete(t *testing.T) {
	backupReviewFixture(t)
	target := P("state", "escrow-parent-race.json")
	knownOld := []byte("EXACT-RECOVERY-BYTES-ESCROW-RACE")
	if err := os.WriteFile(target, knownOld, 0600); err != nil { t.Fatal(err) }

	outside := t.TempDir()
	keep := filepath.Join(outside, "outside-sentinel.txt")
	if err := os.WriteFile(keep, []byte("external-original"), 0600); err != nil { t.Fatal(err) }
	old := appearanceBeforeHandleOperation
	var originalRecoveryDir, moved string
	var expected []byte
	appearanceBeforeHandleOperation = func(p string) {
		if filepath.Base(p) == "snapshot.json" && strings.HasPrefix(filepath.Base(filepath.Dir(p)), "appearance-recovery-") {
			originalRecoveryDir = filepath.Dir(p)
			return
		}
		store := P("appearance-recovery-preserved")
		if !strings.HasPrefix(p, store+string(os.PathSeparator)) || !strings.HasPrefix(filepath.Base(p), "snapshot-") {
			return
		}
		if _, err := os.Lstat(originalRecoveryDir); !os.IsNotExist(err) {
			t.Fatalf("escrow deletion attempted before removing original directory: %v", err)
		}
		moved = swapAppearanceAncestor(t, store, outside)
	}
	t.Cleanup(func() { appearanceBeforeHandleOperation = old })
	finish := func() error {
		if originalRecoveryDir == "" { return fmt.Errorf("snapshot location was not captured") }
		raw, err := os.ReadFile(filepath.Join(originalRecoveryDir, "snapshot.json"))
		if err != nil { return err }
		expected = bytes.Clone(raw)
		if !bytes.Contains(expected, []byte(base64.StdEncoding.EncodeToString(knownOld))) {
			return fmt.Errorf("snapshot is missing exact original file bytes")
		}
		return nil
	}
	err := ApplyFileChanges([]FileChange{{Path: target, Data: []byte("changed")}}, FileOps{}, finish, nil)
	var recovery *RecoveryRequiredError
	if moved == "" || !errors.As(err, &recovery) || recovery.RecoveryPath == "" {
		t.Fatalf("missing terminal RecoveryRequired after escrow junction race: moved=%q err=%v", moved, err)
	}
	if filepath.Dir(recovery.RecoveryPath) != P("appearance-recovery-failsafe") {
		t.Fatalf("RecoveryPath points through a swapped parent: %s", recovery.RecoveryPath)
	}
	snapshot, readErr := os.ReadFile(recovery.RecoveryPath)
	if readErr != nil || !bytes.Equal(snapshot, expected) {
		t.Fatalf("RecoveryPath does not provide exact snapshot bytes: %v", readErr)
	}
	assertExternalSentinel(t, keep, "external-original")
	if _, err := os.Stat(moved); err != nil {
		t.Fatalf("original escrow directory unexpectedly lost: %v", err)
	}
	if newData, err := os.ReadFile(target); err != nil || !bytes.Equal(newData, []byte("changed")) {
		t.Fatalf("original write corrupted after cleanup failure: %q %v", newData, err)
	}
}

// Inject a source-directory swap BEFORE the first stage attempt. No source
// path via the now-junctioned tmp may be returned. Immutable bytes retained
// by the transaction must create the readable fail-safe RecoveryPath.
func TestAppearanceY06StageFailureBeforeTransferRetainsBytes(t *testing.T) {
	backupReviewFixture(t)
	target := P("state", "pre-stage-snapshot.json")
	knownOld := []byte("EXACT-PRE-STAGE-ORIGINAL-BYTES")
	if err := os.WriteFile(target, knownOld, 0600); err != nil { t.Fatal(err) }

	outside := t.TempDir()
	keep := filepath.Join(outside, "outside-sentinel.txt")
	if err := os.WriteFile(keep, []byte("external-original"), 0600); err != nil { t.Fatal(err) }
	old := appearanceBeforeRecoveryStage
	var moved, originalRecoveryDir string
	var expected []byte
	appearanceBeforeRecoveryStage = func(dir string) {
		originalRecoveryDir = dir
		moved = swapAppearanceAncestor(t, P("tmp"), outside)
	}
	t.Cleanup(func() { appearanceBeforeRecoveryStage = old })
	finish := func() error {
		matches, err := filepath.Glob(P("tmp", "appearance-recovery-*", "snapshot.json"))
		if err != nil || len(matches) != 1 {
			return fmt.Errorf("unexpected recovery snapshot candidates: %v %v", matches, err)
		}
		expected, err = os.ReadFile(matches[0])
		if err != nil { return err }
		if !bytes.Contains(expected, []byte(base64.StdEncoding.EncodeToString(knownOld))) {
			return fmt.Errorf("snapshot is missing exact pre-stage bytes")
		}
		return nil
	}
	err := ApplyFileChanges([]FileChange{{Path: target, Data: []byte("changed")}}, FileOps{}, finish, nil)
	var recovery *RecoveryRequiredError
	if moved == "" || !errors.As(err, &recovery) || recovery.RecoveryPath == "" {
		t.Fatalf("stage failure not reported with a durable snapshot: moved=%q err=%v", moved, err)
	}
	if filepath.Dir(recovery.RecoveryPath) != P("appearance-recovery-failsafe") {
		t.Fatalf("unsafe RecoveryPath after tmp junction swap: %s", recovery.RecoveryPath)
	}
	snapshot, readErr := os.ReadFile(recovery.RecoveryPath)
	if readErr != nil || !bytes.Equal(snapshot, expected) {
		t.Fatalf("RecoveryPath after stage failure lost original bytes: %v", readErr)
	}
	assertExternalSentinel(t, keep, "external-original")
	original := filepath.Join(moved, filepath.Base(originalRecoveryDir), "snapshot.json")
	if onDisk, err := os.ReadFile(original); err != nil || !bytes.Equal(onDisk, expected) {
		t.Fatalf("original snapshot was removed or modified by failed stage: %v", err)
	}
	if newData, err := os.ReadFile(target); err != nil || !bytes.Equal(newData, []byte("changed")) {
		t.Fatalf("original write corrupted after stage failure: %q %v", newData, err)
	}
}


// The rollback has already restored files when the compensation hook fires.
// Swapping tmp at that precise barrier used to bypass cleanup via retain=true
// and report a RecoveryPath through an attacker-controlled junction.
func runAppearanceY06FailedRollbackWithTmpSwap(t *testing.T, failRescue func([]byte) (string, error)) (error, []byte, error, error) {
	t.Helper()
	backupReviewFixture(t)
	target := P("state", "rollback-tmp-junction.json")
	knownOld := []byte("INJECTED-ROLLBACK-EXACT-ORIGINAL-BYTES")
	if err := os.WriteFile(target, knownOld, 0600); err != nil { t.Fatal(err) }
	outside := t.TempDir()
	keep := filepath.Join(outside, "external-sentinel.txt")
	if err := os.WriteFile(keep, []byte("outside-remains-untouched"), 0600); err != nil { t.Fatal(err) }

	cause := errors.New("injected finish failure before rollback")
	undoErr := errors.New("injected mandatory undo failure")
	var expected []byte
	var moved string
	originalPublisher := appearancePublishRollbackRecovery
	if failRescue != nil {
		appearancePublishRollbackRecovery = func(b []byte) (string, error) {
			if len(expected) == 0 || !bytes.Equal(b, expected) {
				t.Fatal("rescue publisher did not receive complete original snapshot bytes")
			}
			return failRescue(b)
		}
	}
	t.Cleanup(func() { appearancePublishRollbackRecovery = originalPublisher })

	err := ApplyFileChangesWithRollback(
		[]FileChange{{Path: target, Data: []byte("changed")}},
		FileOps{},
		func() error { return cause },
		func() error {
			matches, err := filepath.Glob(P("tmp", "appearance-recovery-*", "snapshot.json"))
			if err != nil || len(matches) != 1 {
				t.Fatalf("snapshot candidates before tmp junction swap: %v %v", matches, err)
			}
			expected, err = os.ReadFile(matches[0])
			if err != nil { t.Fatal(err) }
			if !bytes.Contains(expected, []byte(base64.StdEncoding.EncodeToString(knownOld))) {
				t.Fatal("durable pre-mutation snapshot did not contain original target bytes")
			}
			moved = swapAppearanceAncestor(t, P("tmp"), outside)
			return undoErr
		},
		nil,
	)
	if moved == "" { t.Fatal("deterministic tmp swap barrier was not reached") }
	if !errors.Is(err, cause) {
		t.Fatalf("rollback trigger cause was lost: %v", err)
	}
	var rollbackErr error
	var recovery *RecoveryRequiredError
	var unavailable *RecoveryUnavailableError
	switch {
	case errors.As(err, &recovery):
		rollbackErr = recovery.Rollback
	case errors.As(err, &unavailable):
		rollbackErr = unavailable.Rollback
	default:
		t.Fatalf("rollback failure was not classified: %v", err)
	}
	if !errors.Is(rollbackErr, undoErr) {
		t.Fatalf("mandatory undo failure was lost: %v", err)
	}
	assertExternalSentinel(t, keep, "outside-remains-untouched")
	if current, readErr := os.ReadFile(target); readErr != nil || !bytes.Equal(current, knownOld) {
		t.Fatalf("failed undo corrupted already-restored target: %q %v", current, readErr)
	}
	matches, globErr := filepath.Glob(filepath.Join(moved, "appearance-recovery-*", "snapshot.json"))
	if globErr != nil || len(matches) != 1 {
		t.Fatalf("original recovery material was lost after swapping tmp: %v %v", matches, globErr)
	}
	originalSnapshot, readErr := os.ReadFile(matches[0])
	if readErr != nil || !bytes.Equal(originalSnapshot, expected) {
		t.Fatalf("original retained recovery snapshot was modified: %v", readErr)
	}
	return err, expected, cause, undoErr
}

func TestAppearanceY06RollbackTmpJunctionPublishesVerifiedRecovery(t *testing.T) {
	err, expected, _, _ := runAppearanceY06FailedRollbackWithTmpSwap(t, nil)
	var recovery *RecoveryRequiredError
	if !errors.As(err, &recovery) || recovery.RecoveryPath == "" {
		t.Fatalf("rollback failure did not produce checked RecoveryRequired: %v", err)
	}
	var unavailable *RecoveryUnavailableError
	if errors.As(err, &unavailable) {
		t.Fatalf("verified rescue incorrectly classified as unavailable: %v", err)
	}
	if filepath.Dir(recovery.RecoveryPath) != P("appearance-recovery-failsafe") {
		t.Fatalf("returned RecoveryPath through swapped tmp: %s", recovery.RecoveryPath)
	}
	saved, readErr := os.ReadFile(recovery.RecoveryPath)
	if readErr != nil || !bytes.Equal(saved, expected) {
		t.Fatalf("RecoveryRequired does not point to exact original snapshot bytes: %v", readErr)
	}
}

func TestAppearanceY06RollbackTmpJunctionRescueFailureUnavailable(t *testing.T) {
	rescueFailure := errors.New("injected recovery publisher failure")
	err, expected, _, _ := runAppearanceY06FailedRollbackWithTmpSwap(t,
		func(b []byte) (string, error) { return "", rescueFailure })
	if len(expected) == 0 || !errors.Is(err, rescueFailure) {
		t.Fatalf("injected publisher error or original snapshot was lost: %v", err)
	}
	var unavailable *RecoveryUnavailableError
	if !errors.As(err, &unavailable) {
		t.Fatalf("unverified rescue must produce RecoveryUnavailableError: %v", err)
	}
	if !errors.Is(unavailable.Rescue, rescueFailure) {
		t.Fatalf("RecoveryUnavailableError does not contain real rescue cause: %v", unavailable.Rescue)
	}
	var required *RecoveryRequiredError
	if errors.As(err, &required) {
		t.Fatalf("false RecoveryRequired published without verified RecoveryPath: %s", required.RecoveryPath)
	}
}
